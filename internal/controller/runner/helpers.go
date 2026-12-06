// Copyright 2025 Emiliano Spinella (eminwux)
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"context"
	"crypto/sha512"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/containerd/containerd/v2/pkg/namespaces"
	"github.com/eminwux/kukeon/internal/cni"
	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/util/fs"
	"github.com/eminwux/kukeon/internal/util/naming"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// purgeCNIForContainer removes all CNI-related resources for a specific container.
// It always attempts cleanup even if the container is already deleted or network namespace is invalid.
func (r *Exec) purgeCNIForContainer(containerID, netnsPath, networkName string) error {
	var purged []string
	var cleanupErrors []error

	// Never run the plugin-chain DEL against the daemon's own netns (issue
	// #1219); the IPAM-file purge below is unaffected and still releases the
	// lease.
	netnsPath = r.sanitizeDELNetns(netnsPath)

	// Always try to call CNI DEL if network name is available; some CNI plugins
	// handle empty/invalid netns gracefully. A skipped or failed DEL leaves the
	// bridge plugin's per-container masquerade nat chains stranded on the host,
	// so runCNIDel surfaces each failure mode above Debug and records its outcome
	// in the purge result rather than reporting a clean purge (issue #1324).
	if networkName != "" {
		marker := r.runCNIDel(containerID, netnsPath, networkName)
		purged = append(purged, marker)
		if marker != "cni-del" {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("CNI DEL for container %q: %s", containerID, marker))
		}
		// Belt-and-suspenders: the plugin-chain DEL above only tears down the
		// bridge plugin's per-container masquerade chain when it runs with a
		// LIVE netns. On the purge path the container task is already gone, so
		// the DEL runs with an empty netns and the bridge plugin early-returns
		// after the IPAM release — never reaching its ipMasq teardown
		// (containernetworking/plugins bridge cmdDel). This sweep reclaims the
		// stranded chain + its POSTROUTING jump directly so a no-netns DEL (or a
		// conflist-lookup miss) can't leak host nat state (issue #1324).
		marker, sweepErr := r.sweepCNIMasqChain(networkName, containerID)
		if marker != "" {
			purged = append(purged, marker)
		}
		if sweepErr != nil {
			cleanupErrors = append(
				cleanupErrors,
				fmt.Errorf("sweep CNI masquerade chain for container %q: %w", containerID, sweepErr),
			)
		}
	}

	// Remove IPAM allocation files
	if networkName != "" {
		ipamDir := filepath.Join(cni.CNINetworksDir, networkName)

		// Try removing file named by container ID
		ipamFile := filepath.Join(ipamDir, containerID)
		if err := os.Remove(ipamFile); err == nil {
			purged = append(purged, "ipam-allocation")
			r.logger.DebugContext(r.ctx, "removed IPAM allocation", "container", containerID, "file", ipamFile)
		} else if !errors.Is(err, os.ErrNotExist) {
			r.logger.DebugContext(r.ctx, "failed to remove IPAM allocation file", "container", containerID, "file", ipamFile, "error", err)
			cleanupErrors = append(cleanupErrors, fmt.Errorf("remove IPAM allocation for container %q: %w", containerID, err))
		}

		// Also scan network directory for files that might contain this container ID
		// CNI may store IPAM allocations in files named by IP address that contain container IDs
		entries, err := os.ReadDir(ipamDir)
		if err == nil {
			for _, entry := range entries {
				if entry.IsDir() {
					continue
				}
				fileName := entry.Name()
				filePath := filepath.Join(ipamDir, fileName)

				// Read file to check if it contains our container ID
				content, readErr := os.ReadFile(filePath)
				if readErr == nil {
					if containsExactContainerID(string(content), containerID) {
						if removeErr := os.Remove(filePath); removeErr == nil {
							purged = append(purged, fmt.Sprintf("ipam-file:%s", fileName))
							r.logger.DebugContext(
								r.ctx,
								"removed IPAM allocation file (found container ID in file)",
								"container",
								containerID,
								"file",
								filePath,
							)
						} else if !errors.Is(removeErr, os.ErrNotExist) {
							r.logger.DebugContext(r.ctx, "failed to remove IPAM allocation file", "container", containerID, "file", filePath, "error", removeErr)
							cleanupErrors = append(cleanupErrors, fmt.Errorf("remove IPAM file %q for container %q: %w", filePath, containerID, removeErr))
						}
					}
				} else if !errors.Is(readErr, os.ErrNotExist) {
					cleanupErrors = append(cleanupErrors, fmt.Errorf("read IPAM file %q while purging container %q: %w", filePath, containerID, readErr))
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("read IPAM directory %q while purging container %q: %w", ipamDir, containerID, err))
		}
	}

	// Remove CNI cache entries
	cacheDirs := []string{
		filepath.Join(r.cniConf.CniCacheDir, "results"),
		"/var/lib/cni/results",
		"/opt/cni/cache/results",
	}

	for _, cacheDir := range cacheDirs {
		if cacheDir == "" {
			continue
		}
		// CNI results files are typically named with container ID
		// Pattern: {containerID} or {containerID}-{networkName}
		patterns := []string{
			containerID,
			fmt.Sprintf("%s-*", containerID),
		}

		for _, pattern := range patterns {
			matches, err := filepath.Glob(filepath.Join(cacheDir, pattern))
			if err != nil {
				cleanupErrors = append(
					cleanupErrors,
					fmt.Errorf("find CNI cache entries for container %q: %w", containerID, err),
				)
				continue
			}
			for _, match := range matches {
				if err = os.Remove(match); err == nil {
					purged = append(purged, fmt.Sprintf("cache-entry:%s", filepath.Base(match)))
					r.logger.DebugContext(r.ctx, "removed CNI cache entry", "container", containerID, "file", match)
				} else if !errors.Is(err, os.ErrNotExist) {
					r.logger.WarnContext(r.ctx, "failed to remove CNI cache entry", "container", containerID, "file", match, "error", err)
					cleanupErrors = append(cleanupErrors, fmt.Errorf("remove CNI cache entry %q for container %q: %w", match, containerID, err))
				}
			}
		}
	}

	if len(purged) > 0 {
		r.logger.InfoContext(r.ctx, "purged CNI resources for container", "container", containerID, "purged", purged)
	}

	return errors.Join(cleanupErrors...)
}

// runCNIDel runs the plugin-chain CNI DEL for a single container and returns a
// purge-result marker describing the outcome. The bridge plugin's per-container
// masquerade nat chains are only torn down by this DEL, so a skipped or failed
// DEL leaks host nat state on every networked-cell purge — every non-success
// path is therefore logged at Warn (above the prior Debug) and reflected in the
// returned marker rather than reported as a clean purge (issue #1324).
func (r *Exec) runCNIDel(containerID, netnsPath, networkName string) string {
	cniConfigPath, err := r.findCNIConfigPath(networkName)
	if err != nil {
		r.logger.WarnContext(
			r.ctx,
			"skipping CNI DEL: network config list not found; per-container masquerade nat rules may leak",
			"container", containerID, "network", networkName, "error", err,
		)
		return "cni-del-skipped:config-not-found"
	}

	cniMgr, err := cni.NewManager(
		r.cniConf.CniBinDir,
		r.cniConf.CniConfigDir,
		r.cniConf.CniCacheDir,
	)
	if err != nil {
		r.logger.WarnContext(
			r.ctx,
			"skipping CNI DEL: failed to build CNI manager; per-container masquerade nat rules may leak",
			"container", containerID, "network", networkName, "error", err,
		)
		return "cni-del-skipped:manager-error"
	}

	if err = cniMgr.LoadNetworkConfigList(cniConfigPath); err != nil {
		r.logger.WarnContext(
			r.ctx,
			"skipping CNI DEL: failed to load network config list; per-container masquerade nat rules may leak",
			"container", containerID, "network", networkName, "config", cniConfigPath, "error", err,
		)
		return "cni-del-skipped:load-error"
	}

	// Attempt CNI DEL even when netnsPath is empty. libcni's DelNetworkList is
	// netns-optional: it reconstructs teardown (including the bridge plugin's
	// ipMasq iptables chains/rules) from the cached CNI result, which the
	// cache-removal block in purgeCNIForContainer only clears *after* this DEL
	// has run. A stopped cell has no containerd task and thus no netns path, so
	// gating DEL on netnsPath != "" permanently leaked the per-cell CNI-*
	// masquerade chains on every delete-while-stopped (issue #1174).
	if err = cniMgr.DelContainerFromNetwork(r.ctx, containerID, netnsPath); err != nil {
		r.logger.WarnContext(
			r.ctx,
			"CNI DEL failed; per-container masquerade nat rules may leak",
			"container", containerID, "network", networkName, "error", err,
		)
		return "cni-del-failed"
	}
	r.logger.DebugContext(r.ctx, "called CNI DEL for container", "container", containerID)
	return "cni-del"
}

// cniIptablesRun shells out to the iptables binary for the best-effort
// masquerade-chain sweep below. It is a package var so tests can capture the
// invocations without touching the host firewall; production never reassigns
// it (mirrors the reassign-in-tests pattern cni.CNINetworksDir uses). The
// project deliberately shells out to iptables here (as internal/netpolicy does)
// rather than importing containernetworking/plugins, to avoid pulling a new
// dependency closure (plugins + coreos/go-iptables) for three commands.
// -w waits for the xtables lock instead of failing with exit 4 on
// iptables-legacy hosts; iptables-nft accepts and ignores it.
//
//nolint:gochecknoglobals // test seam for the production iptables shell-out; reassigned only by tests, never by production code
var cniIptablesRun = runIptables

// runIptables is cniIptablesRun's production implementation.
func runIptables(ctx context.Context, args ...string) ([]byte, error) {
	// #nosec G204 -- args are the sweep's fixed flags and a chain name derived
	// from a hash; never user-supplied.
	out, err := exec.CommandContext(ctx, "iptables", append([]string{"-w"}, args...)...).CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("iptables %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

// cniMasqChainName reproduces the bridge plugin's per-container masquerade chain
// name: "CNI-" + the first 24 hex chars of sha512(networkName+containerID),
// total 28 chars. This is utils.FormatChainName from
// github.com/containernetworking/plugins (pkg/utils), pinned here so the purge
// sweep can target the exact chain the bridge plugin created without importing
// the plugins module. Verified byte-for-byte against live-created chains in the
// #1324 dev-init repro (see TestCNIMasqChainName golden values).
func cniMasqChainName(networkName, containerID string) string {
	const maxChainLength = 28
	sum := sha512.Sum512([]byte(networkName + containerID))
	return fmt.Sprintf("CNI-%x", sum)[:maxChainLength]
}

// sweepCNIMasqChain removes the bridge plugin's per-container masquerade chain
// (CNI-<hash>) and every POSTROUTING rule jumping to it. It is the backstop for
// the no-live-netns DEL case (see purgeCNIForContainer): the bridge plugin's own
// DEL only tears these rules down with a live netns, so on the purge path they
// would otherwise leak permanently (issue #1324). Returns a purge-result marker
// when it removed anything, or "" when the chain was already gone (the common
// case once a live-netns DEL has run). Any iptables failure that leaves the
// chain or a jump to it in place is returned, so an empty-netns DEL that
// "succeeded" cannot mask a stranded chain as a clean purge. A host without an
// iptables binary has nothing to sweep: the bridge plugin needs the same binary
// to create the chain.
func (r *Exec) sweepCNIMasqChain(networkName, containerID string) (string, error) {
	chain := cniMasqChainName(networkName, containerID)
	swept := false
	var sweepErrors []error

	// 1. Delete every POSTROUTING jump to the chain, by line number in
	//    descending order so earlier deletes don't renumber later ones. Matching
	//    by target chain is robust to the rule's source IP and comment text.
	lines, err := r.postroutingJumpLines(chain)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", nil
		}
		return "", fmt.Errorf("list nat POSTROUTING rules for chain %s: %w", chain, err)
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if _, err = cniIptablesRun(r.ctx, "-t", "nat", "-D", "POSTROUTING", strconv.Itoa(lines[i])); err != nil {
			r.logger.WarnContext(r.ctx, "ipMasq sweep: failed to delete POSTROUTING jump",
				"chain", chain, "line", lines[i], "error", err)
			sweepErrors = append(
				sweepErrors,
				fmt.Errorf("delete POSTROUTING jump to %s (line %d): %w", chain, lines[i], err),
			)
		} else {
			swept = true
		}
	}

	// 2. Flush then delete the chain, but only when it still exists: a prior
	//    live-netns DEL normally reclaimed it already, and probing first keeps
	//    an expected not-exist error apart from a real failure.
	exists, err := r.natChainExists(chain)
	if err != nil {
		sweepErrors = append(sweepErrors, fmt.Errorf("check nat chain %s: %w", chain, err))
	} else if exists {
		if _, err = cniIptablesRun(r.ctx, "-t", "nat", "-F", chain); err != nil {
			sweepErrors = append(sweepErrors, fmt.Errorf("flush nat chain %s: %w", chain, err))
		}
		if _, err = cniIptablesRun(r.ctx, "-t", "nat", "-X", chain); err != nil {
			r.logger.WarnContext(r.ctx, "ipMasq sweep: failed to delete masquerade chain",
				"chain", chain, "error", err)
			sweepErrors = append(sweepErrors, fmt.Errorf("delete nat chain %s: %w", chain, err))
		} else {
			swept = true
		}
	}

	var marker string
	if swept {
		r.logger.InfoContext(r.ctx, "swept residual CNI masquerade chain",
			"chain", chain, "container", containerID, "network", networkName)
		marker = "cni-masq-swept:" + chain
	}
	return marker, errors.Join(sweepErrors...)
}

// postroutingJumpLines returns the iptables line numbers of every nat
// POSTROUTING rule whose target is chain, parsed from
// `iptables -t nat -L POSTROUTING --line-numbers -n`.
func (r *Exec) postroutingJumpLines(chain string) ([]int, error) {
	out, err := cniIptablesRun(r.ctx, "-t", "nat", "-L", "POSTROUTING", "--line-numbers", "-n")
	if err != nil {
		return nil, err
	}
	var lines []int
	for _, raw := range strings.Split(string(out), "\n") {
		// Rule rows are "<num> <target> <prot> <opt> <source> <dest> ...";
		// header rows ("num target ...", "Chain POSTROUTING ...") have a
		// non-numeric first field and are skipped by the Atoi guard.
		fields := strings.Fields(raw)
		if len(fields) < 2 || fields[1] != chain {
			continue
		}
		n, perr := strconv.Atoi(fields[0])
		if perr != nil {
			continue
		}
		lines = append(lines, n)
	}
	return lines, nil
}

// natChainExists reports whether chain is declared in the nat table, parsed
// from `iptables -t nat -S` ("-N <chain>" rows). Listing the whole table
// succeeds whether or not the chain exists, so an error here is a real failure.
func (r *Exec) natChainExists(chain string) (bool, error) {
	out, err := cniIptablesRun(r.ctx, "-t", "nat", "-S")
	if err != nil {
		return false, err
	}
	for _, raw := range strings.Split(string(out), "\n") {
		fields := strings.Fields(raw)
		if len(fields) == 2 && fields[0] == "-N" && fields[1] == chain {
			return true, nil
		}
	}
	return false, nil
}

// containsExactContainerID checks if the content contains the exact container ID,
// preventing false matches when container IDs share common prefixes.
// It first checks for an exact match (after trimming whitespace), then falls back
// to token-boundary matching for cases where the container ID appears in structured content.
func containsExactContainerID(content, containerID string) bool {
	if containerID == "" {
		return false
	}

	// First, check for exact match after trimming whitespace (most common case for CNI host-local IPAM)
	trimmed := strings.TrimSpace(content)
	if trimmed == containerID {
		return true
	}

	// If not exact match, use regexp to match container ID as a complete token
	// This handles cases where container ID appears in structured content (JSON, etc.)
	// We match container ID surrounded by whitespace, quotes, commas, or start/end of string
	// QuoteMeta escapes special regexp characters in containerID
	escapedID := regexp.QuoteMeta(containerID)
	// Pattern: start of string or non-word character (whitespace, quote, comma, etc.), then exact container ID, then end of string or non-word character
	// Note: We use [^\w] instead of \W to avoid issues with Unicode word boundaries
	pattern := `(^|[^\w])` + escapedID + `([^\w]|$)`
	matched, err := regexp.MatchString(pattern, content)
	if err != nil {
		// If regexp fails, fall back to exact substring match as last resort
		// (though this should never happen with valid container IDs)
		return strings.Contains(content, containerID)
	}

	return matched
}

// teardownSpaceCNI preserves config and allocation state on failure so callers
// can report the error and retry without losing the bridge identity.
func (r *Exec) teardownSpaceCNI(networkName, configPath string) error {
	if networkName == "" {
		return nil
	}
	mgr, err := cni.NewManager(r.cniConf.CniBinDir, r.cniConf.CniConfigDir, r.cniConf.CniCacheDir)
	if err != nil {
		return fmt.Errorf("create CNI manager for teardown: %w", err)
	}
	return mgr.TeardownNetwork(r.ctx, r.bridgeRunner, networkName, configPath)
}

// teardownRealmCNI also visits spaces whose conflist was removed by an older
// teardown attempt. Do not remove realm metadata until every bridge is gone.
// Each space's egress chain goes with its bridge: once the realm metadata is
// removed nothing could reconcile the chain away.
func (r *Exec) teardownRealmCNI(realmName string) error {
	if realmName == "" {
		return nil
	}
	realmDir := fs.RealmMetadataDir(r.opts.RunPath, realmName)
	entries, err := os.ReadDir(realmDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read realm metadata dir: %w", err)
	}
	var failures []error
	for _, entry := range entries {
		if !fs.IsChildScope(entry) {
			continue
		}
		spaceName := entry.Name()
		confPath, pathErr := fs.SpaceNetworkConfigPath(r.opts.RunPath, realmName, spaceName)
		if pathErr != nil {
			failures = append(failures, pathErr)
			continue
		}
		networkName, nameErr := naming.BuildSpaceNetworkName(realmName, spaceName)
		if nameErr != nil {
			failures = append(failures, nameErr)
			continue
		}
		r.removeSpaceEgressPolicyByName(realmName, spaceName)
		if teardownErr := r.teardownSpaceCNI(networkName, confPath); teardownErr != nil {
			failures = append(failures, teardownErr)
		}
	}
	return errors.Join(failures...)
}

// purgeCNIForNetwork removes all CNI-related resources for an entire network.
func (r *Exec) purgeCNIForNetwork(networkName string) error {
	if networkName == "" {
		return nil
	}

	var purged []string

	// Remove entire network directory from /var/lib/cni/networks/
	networkDir := filepath.Join(cni.CNINetworksDir, networkName)
	if err := os.RemoveAll(networkDir); err == nil {
		purged = append(purged, "network-directory")
		r.logger.DebugContext(r.ctx, "removed CNI network directory", "network", networkName, "dir", networkDir)
	} else if !errors.Is(err, os.ErrNotExist) {
		r.logger.WarnContext(r.ctx, "failed to remove CNI network directory", "network", networkName, "error", err)
	}

	// Remove the libcni cache entries recorded for this network. The file name
	// is "<network>-<container id>-<ifname>" and both network and container ID
	// may contain '-', so the name cannot be matched exactly; the networkName
	// field inside the file can.
	cacheDirs := []string{
		filepath.Join(r.cniConf.CniCacheDir, "results"),
		"/var/lib/cni/results",
		"/opt/cni/cache/results",
	}

	for _, cacheDir := range cacheDirs {
		if cacheDir == "" {
			continue
		}
		entries, err := os.ReadDir(cacheDir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			r.logger.WarnContext(r.ctx, "failed to read cache directory", "dir", cacheDir, "error", err)
			continue
		}

		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			filePath := filepath.Join(cacheDir, entry.Name())
			if r.cniCacheFileNetwork(filePath) == networkName {
				if err = os.Remove(filePath); err == nil {
					purged = append(purged, fmt.Sprintf("cache-entry:%s", entry.Name()))
					r.logger.DebugContext(
						r.ctx,
						"removed CNI cache entry for network",
						"network",
						networkName,
						"file",
						filePath,
					)
				} else if !errors.Is(err, os.ErrNotExist) {
					r.logger.WarnContext(r.ctx, "failed to remove CNI cache entry", "network", networkName, "file", filePath, "error", err)
				}
			}
		}
	}

	if len(purged) > 0 {
		r.logger.InfoContext(r.ctx, "purged CNI resources for network", "network", networkName, "purged", purged)
	}

	return nil
}

// cniCacheFileNetwork returns the networkName recorded in a libcni cache file
// (libcni's cachedInfo JSON), or "" when the file cannot be read or decoded.
// Unreadable files are left alone by the caller and logged at debug.
func (r *Exec) cniCacheFileNetwork(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		r.logger.DebugContext(r.ctx, "skipping unreadable CNI cache entry", "file", path, "error", err)
		return ""
	}
	var cached struct {
		NetworkName string `json:"networkName"`
	}
	if err = json.Unmarshal(data, &cached); err != nil {
		r.logger.DebugContext(r.ctx, "skipping unparsable CNI cache entry", "file", path, "error", err)
		return ""
	}
	return cached.NetworkName
}

// purgeRealmCNINetworks purges the IPAM/cache state of every leftover space
// network the realm owns, including networks whose space metadata is already
// gone. A lease folder under cni.CNINetworksDir belongs to the realm only when
// its name parses (naming.ParseSpaceNetworkName) to exactly this realm, so a
// sibling realm whose name shares a prefix ("team" vs "team-a") keeps its
// leases.
func (r *Exec) purgeRealmCNINetworks(realmName string) {
	if realmName == "" {
		return
	}
	cniNetworksDir := cni.CNINetworksDir
	entries, err := os.ReadDir(cniNetworksDir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			r.logger.WarnContext(r.ctx, "failed to read CNI networks directory", "dir", cniNetworksDir, "error", err)
		}
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		networkName := entry.Name()
		owner, _, ok := naming.ParseSpaceNetworkName(networkName)
		if !ok || owner != realmName {
			continue
		}
		r.logger.DebugContext(r.ctx, "purging CNI network for realm", "realm", realmName, "network", networkName)
		_ = r.purgeCNIForNetwork(networkName)
	}
}

// findOrphanedContainers lists all containers in containerd namespace matching a pattern,
// and returns container IDs that are not tracked in metadata.
func (r *Exec) findOrphanedContainers(namespace, pattern string) ([]string, error) {
	if err := r.ensureClientConnected(); err != nil {
		return nil, fmt.Errorf("%w: %w", errdefs.ErrConnectContainerd, err)
	}

	// List all containers
	r.logger.DebugContext(r.ctx, "listing containers from containerd", "namespace", namespace, "pattern", pattern)
	containers, err := r.ctrClient.ListContainers(namespace)
	if err != nil {
		r.logger.ErrorContext(r.ctx, "failed to list containers", "error", err)
		return nil, fmt.Errorf("failed to list containers: %w", err)
	}
	r.logger.DebugContext(r.ctx, "listed containers from containerd", "count", len(containers))

	var orphaned []string
	for _, container := range containers {
		containerID := container.ID()
		// Check if container ID matches the pattern
		if pattern != "" && !strings.Contains(containerID, pattern) {
			continue
		}
		orphaned = append(orphaned, containerID)
	}
	r.logger.DebugContext(
		r.ctx,
		"filtered orphaned containers",
		"total_listed",
		len(containers),
		"matching_pattern",
		len(orphaned),
		"pattern",
		pattern,
	)

	return orphaned, nil
}

// findCNIConfigPath attempts to find the CNI config path for a network.
// It tries to resolve by network name or by searching known locations.
func (r *Exec) findCNIConfigPath(networkName string) (string, error) {
	// Try to find config in standard location
	configPath := filepath.Join(r.cniConf.CniConfigDir, networkName+".conflist")
	if _, err := os.Stat(configPath); err == nil {
		return configPath, nil
	}

	// Fall back to the per-space run-path conflist. Space conflists are written
	// as <RunPath>/<metadata>/<realm>/<space>/_network.conflist (see
	// fs.SpaceNetworkConfigPath), NOT as <networkName>.conflist under
	// CniConfigDir — so the standard-location lookup above always misses for
	// space networks, silently skipping the CNI DEL and leaking the bridge
	// plugin's per-container masquerade nat chains on purge (issue #1324). The
	// network name is BuildSpaceNetworkName(realm, space) = "<realm>_<space>",
	// which parses back to exactly one realm and space.
	if realmName, spaceName, ok := naming.ParseSpaceNetworkName(networkName); ok {
		confPath, err := fs.SpaceNetworkConfigPath(r.opts.RunPath, realmName, spaceName)
		if err == nil {
			if _, statErr := os.Stat(confPath); statErr == nil {
				return confPath, nil
			}
		}
	}

	return "", fmt.Errorf("CNI config not found for network %q", networkName)
}

// getContainerNetnsPath attempts to get the network namespace path for a container.
func (r *Exec) getContainerNetnsPath(namespace, containerID string) (string, error) {
	if err := r.ensureClientConnected(); err != nil {
		return "", fmt.Errorf("%w: %w", errdefs.ErrConnectContainerd, err)
	}

	container, err := r.ctrClient.GetContainer(namespace, containerID)
	if err != nil {
		return "", err
	}

	task, err := container.Task(r.ctx, nil)
	if err != nil {
		return "", err
	}

	pid := task.Pid()
	if pid > 0 {
		return fmt.Sprintf("/proc/%d/ns/net", pid), nil
	}

	return "", errors.New("container task has no PID")
}

// findContainersByPrefix lists the containers in a containerd namespace whose
// ID starts with prefix. Callers pass naming.BuildSpaceContainerdIDPrefix or
// BuildStackContainerdIDPrefix, which end in the '_' separator no name may
// contain, so the match is exactly the scope's own containers.
func (r *Exec) findContainersByPrefix(namespace, prefix string) ([]string, error) {
	if prefix == "" {
		// An empty prefix would match every container in the realm.
		return nil, errdefs.ErrSpaceNameRequired
	}
	containers, err := r.findOrphanedContainers(namespace, "")
	if err != nil {
		r.logger.ErrorContext(r.ctx, "failed to list containers for prefix", "prefix", prefix, "error", err)
		return nil, err
	}
	var matched []string
	for _, containerID := range containers {
		if strings.HasPrefix(containerID, prefix) {
			matched = append(matched, containerID)
		}
	}
	r.logger.DebugContext(
		r.ctx,
		"filtered containers by prefix",
		"total_found",
		len(containers),
		"matched",
		len(matched),
		"prefix",
		prefix,
	)
	return matched, nil
}

// getSpaceNetworkName gets the network name for a space.
func (r *Exec) getSpaceNetworkName(space intmodel.Space) (string, error) {
	realmName := strings.TrimSpace(space.Spec.RealmName)
	if realmName == "" && space.Metadata.Labels != nil {
		if realmLabel, ok := space.Metadata.Labels[consts.KukeonRealmLabelKey]; ok &&
			strings.TrimSpace(realmLabel) != "" {
			realmName = strings.TrimSpace(realmLabel)
		}
	}
	return naming.BuildSpaceNetworkName(realmName, space.Metadata.Name)
}

// buildRootCNINetworkName derives the CNI network name for a cell's space
// deterministically from the realm and space names, without consulting space
// metadata. Teardown paths (stop/kill/delete) use this for the post-delete
// IPAM-file purge safety net (purgeCNIForContainer) so the purge runs even when
// space metadata is gone or corrupt — the network name is a pure function of
// (realm, space) per naming.BuildSpaceNetworkName, so a metadata-consulting
// GetSpace round-trip is unnecessary here and its failure must not silently
// skip the purge (issue #685). Returns "" only when realm/space are empty,
// which the teardown callers already guard against.
func (r *Exec) buildRootCNINetworkName(realmName, spaceName string) string {
	networkName, err := naming.BuildSpaceNetworkName(realmName, spaceName)
	if err != nil {
		return ""
	}
	return networkName
}

// detachRootContainerFromNetwork detaches a root container from the CNI network.
// It resolves the root task's network namespace and calls CNI DEL to detach it.
// This should be called before killing or stopping the container so a live netns
// is used when one exists.
//
// The CNI DEL is issued unconditionally — with an empty netns when the root task
// is already dead or absent (OOM, crash, host reboot left the container record
// but no task). Previously the whole DEL was nested behind a live-task / PID>0
// guard, so the dead-task path was a silent no-op and the clean plugin-chain
// release never ran; only the post-delete IP-file purge safety net did (#715,
// the clean-DEL residual of the file-purge fix #708). host-local IPAM DEL keys
// off the container ID and tolerates a missing netns, and chained plugins are
// required by the CNI spec to complete DEL without error when their resources
// are already gone — so a best-effort empty-netns DEL still releases the
// reservation rather than leaking it.
func (r *Exec) detachRootContainerFromNetwork(
	rootContainerID, cniConfigPath, namespace, cellID, cellName, spaceID, realmID string,
) {
	netnsPath := r.sanitizeDELNetns(r.rootContainerNetnsPath(namespace, rootContainerID))

	cniMgr, mgrErr := cni.NewManager(
		r.cniConf.CniBinDir,
		r.cniConf.CniConfigDir,
		r.cniConf.CniCacheDir,
	)
	if mgrErr != nil {
		return
	}
	if loadErr := cniMgr.LoadNetworkConfigList(cniConfigPath); loadErr != nil {
		return
	}

	fields := appendCellLogFields([]any{"id", rootContainerID}, cellID, cellName)
	fields = append(fields, "space", spaceID, "realm", realmID, "netns", netnsPath)
	if delErr := cniMgr.DelContainerFromNetwork(r.ctx, rootContainerID, netnsPath); delErr != nil {
		// Log warning but continue - will try comprehensive cleanup after deletion
		fields = append(fields, "err", fmt.Sprintf("%v", delErr))
		r.logger.WarnContext(
			r.ctx,
			"failed to detach root container from network, will try comprehensive cleanup after deletion",
			fields...,
		)
		return
	}
	r.logger.InfoContext(r.ctx, "detached root container from network", fields...)
}

// rootContainerNetnsPath resolves the network-namespace path of a cell's root
// task, or "" when the container record is absent, its task is already dead, or
// the PID is unset. The "" cases are the dead/absent-task path detachRootContainerFromNetwork
// still issues a best-effort CNI DEL on (#715).
func (r *Exec) rootContainerNetnsPath(namespace, rootContainerID string) string {
	rootContainer, err := r.ctrClient.GetContainer(namespace, rootContainerID)
	if err != nil {
		return ""
	}
	nsCtx := namespaces.WithNamespace(r.ctx, namespace)
	rootTask, taskErr := rootContainer.Task(nsCtx, nil)
	if taskErr != nil {
		return ""
	}
	if rootPID := rootTask.Pid(); rootPID > 0 {
		return fmt.Sprintf("/proc/%d/ns/net", rootPID)
	}
	return ""
}

// sanitizeDELNetns drops a CNI DEL target netns that resolves to the daemon's
// own network namespace, returning "" so libcni issues its netns-optional DEL
// (which still releases the host-local IPAM lease and any chained-plugin
// resources from the cached ADD result) instead of running the plugin chain
// against the runner's own netns.
//
// A HostNetwork root container (kukeond, and any future host-scope cell) shares
// the daemon host's netns, so its live-task netns path resolves to the runner's
// own. Running the conflist's DEL there makes the bridge plugin delete the
// interface hard-coded as IfName ("eth0") in that netns and the loopback plugin
// set "lo" DOWN — on a bare host that is latent, but in nested mode (the agent's
// `make dev-init` inside a kukeon-dev-root cell) the "host netns" is the parent
// cell's, whose uplink veth is literally named eth0, so `kuke daemon reset`
// severs the parent cell's network (issue #1219). This is defense in depth
// behind the call-site HostNetwork skip: it also guards every other teardown
// path (purge/delete/recreate) and any future caller that resolves a self netns.
func (r *Exec) sanitizeDELNetns(netnsPath string) string {
	if delNetnsIsRunnerOwn(netnsPath) {
		r.logger.WarnContext(
			r.ctx,
			"refusing CNI DEL against the daemon's own netns; issuing a netns-less DEL instead",
			"netns", netnsPath,
		)
		return ""
	}
	return netnsPath
}

// delNetnsIsRunnerOwn reports whether netnsPath refers to the same network
// namespace as the daemon's own (/proc/self/ns/net), compared by (device,
// inode) — the canonical way to test two /proc/<pid>/ns/net handles for
// namespace identity. Returns false on an empty path or any stat error: an
// unstattable path cannot be confirmed equal to self, and preserving the
// resolved netns keeps the pre-existing DEL behavior for every non-self path.
func delNetnsIsRunnerOwn(netnsPath string) bool {
	if netnsPath == "" {
		return false
	}
	var target, self syscall.Stat_t
	if err := syscall.Stat(netnsPath, &target); err != nil {
		return false
	}
	if err := syscall.Stat("/proc/self/ns/net", &self); err != nil {
		return false
	}
	return target.Dev == self.Dev && target.Ino == self.Ino
}

// rootContainerHostNetwork reports whether the cell's root container runs on the
// host netns. It mirrors the ADD-side rootContainerWantsCNI guard for the DEL
// side: the stop/kill teardown paths skip CNI detach for a host-network root so
// the DEL never targets the daemon's own netns (issue #1219).
func rootContainerHostNetwork(cell intmodel.Cell) bool {
	for i := range cell.Spec.Containers {
		if cell.Spec.Containers[i].ID == cell.Spec.RootContainerID {
			return cell.Spec.Containers[i].HostNetwork
		}
	}
	return false
}

func appendCellLogFields(fields []any, cellID, cellName string) []any {
	fields = append(fields, "cell", cellID)
	if cellName != "" && cellName != cellID {
		fields = append(fields, "cellName", cellName)
	}
	return fields
}

func buildRootContainerLabels(cell intmodel.Cell) map[string]string {
	labels := make(map[string]string)
	if cell.Metadata.Labels != nil {
		for k, v := range cell.Metadata.Labels {
			labels[k] = v
		}
	}
	labels["kukeon.io/cell"] = cell.Spec.ID
	if cell.Metadata.Name != "" {
		labels["kukeon.io/cell-name"] = cell.Metadata.Name
	}
	labels["kukeon.io/space"] = cell.Spec.SpaceName
	labels["kukeon.io/realm"] = cell.Spec.RealmName
	labels["kukeon.io/stack"] = cell.Spec.StackName
	return labels
}

func wrapConversionErr(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", errdefs.ErrConversionFailed, err)
}

// isValidationError checks if an error is a validation error that should cause
// operations to fail fast rather than being logged and ignored.
func isValidationError(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, errdefs.ErrCellNameRequired) ||
		errors.Is(err, errdefs.ErrCellIDRequired) ||
		errors.Is(err, errdefs.ErrRealmNameRequired) ||
		errors.Is(err, errdefs.ErrSpaceNameRequired) ||
		errors.Is(err, errdefs.ErrStackNameRequired) ||
		errors.Is(err, errdefs.ErrContainerNameRequired)
}

// containerSpaceNetworkName derives the space network name of a containerd ID
// built by naming.BuildContainerdID / BuildRootContainerdID in realmName's
// namespace. Returns "" when the ID carries no space segment.
func containerSpaceNetworkName(realmName, containerID string) string {
	spaceName := naming.SpaceFromContainerdID(containerID)
	if spaceName == "" {
		return ""
	}
	networkName, err := naming.BuildSpaceNetworkName(realmName, spaceName)
	if err != nil {
		return ""
	}
	return networkName
}

// getRootContainerContainerdID extracts the containerd ID of the root container from a cell spec.
// It finds the container in cell.Spec.Containers where container.ID == cell.Spec.RootContainerID
// and returns its ContainerdID field.
func (r *Exec) getRootContainerContainerdID(cell intmodel.Cell) (string, error) {
	cellName := cell.Metadata.Name
	if cell.Spec.RootContainerID == "" {
		return "", fmt.Errorf("cell %q has no RootContainerID set", cellName)
	}

	var rootContainerSpec *intmodel.ContainerSpec
	for i := range cell.Spec.Containers {
		if cell.Spec.Containers[i].ID == cell.Spec.RootContainerID {
			rootContainerSpec = &cell.Spec.Containers[i]
			break
		}
	}

	if rootContainerSpec == nil {
		return "", fmt.Errorf("root container %q not found in cell %q containers", cell.Spec.RootContainerID, cellName)
	}

	rootContainerID := rootContainerSpec.ContainerdID
	if rootContainerID == "" {
		return "", fmt.Errorf("root container %q has empty ContainerdID", cell.Spec.RootContainerID)
	}

	return rootContainerID, nil
}

// processOrphanedContainers processes a list of orphaned containers by stopping,
// deleting them, and purging their CNI resources.
//
// Stop/Delete failures are logged at WARN with the container ID and underlying
// error so an operator can tell which container survived the drain. The drain
// is best-effort by design — we keep going past per-container failures so a
// single stuck container does not strand the rest — but the log line is the
// only signal the caller has to surface the residual containers in the
// "namespace not empty" precondition error from DeleteNamespace.
func (r *Exec) processOrphanedContainers(ctx context.Context, realmName, namespace string, containers []string) {
	if len(containers) == 0 {
		return
	}

	r.logger.InfoContext(ctx, "processing orphaned containers for deletion", "count", len(containers))
	for i, containerID := range containers {
		r.logger.DebugContext(ctx, "processing container", "index", i+1, "total", len(containers), "id", containerID)
		// Force-stop: realm/space teardown is destructive by intent. Default
		// SIGTERM with a 10s grace period leaves SIGKILL on the table for any
		// stuck task, and a still-running task pins its snapshot mount —
		// blocking CleanupNamespaceResources and the subsequent
		// DeleteNamespace with "namespace not empty".
		r.logger.DebugContext(ctx, "stopping container", "id", containerID)
		if _, stopErr := r.ctrClient.StopContainer(namespace, containerID, ctr.StopContainerOptions{Force: true}); stopErr != nil {
			r.logger.WarnContext(
				ctx,
				"failed to stop orphaned container; continuing drain",
				"id",
				containerID,
				"error",
				stopErr,
			)
		}
		r.logger.DebugContext(ctx, "deleting container", "id", containerID)
		if delErr := r.ctrClient.DeleteContainer(namespace, containerID, ctr.ContainerDeleteOptions{
			SnapshotCleanup: true,
		}); delErr != nil {
			r.logger.WarnContext(
				ctx,
				"failed to delete orphaned container; continuing drain",
				"id",
				containerID,
				"error",
				delErr,
			)
		}

		// Get netns and purge CNI
		r.logger.DebugContext(ctx, "getting container netns path", "id", containerID)
		netnsPath, _ := r.getContainerNetnsPath(namespace, containerID)
		// Containerd IDs are <space>_<stack>_<cell>_<container> inside the
		// realm's namespace, so the space network is (realm, first segment).
		if networkName := containerSpaceNetworkName(realmName, containerID); networkName != "" {
			r.logger.DebugContext(ctx, "purging CNI resources for container", "id", containerID, "network", networkName)
			_ = r.purgeCNIForContainer(containerID, netnsPath, networkName)
		}
		r.logger.DebugContext(ctx, "completed processing container", "id", containerID)
	}
	r.logger.InfoContext(ctx, "completed processing all orphaned containers", "count", len(containers))
}

// populateCellContainerStatuses queries containerd for the status of all containers
// in a cell and populates cell.Status.Containers array.
//
// Stage carry-forward (phase C1, #690): per-create-stage done records are
// merged with the previously-persisted Stages snapshot before the overwrite,
// so a stop -> start cycle preserves the run-once "done" set the
// (phase C2, #737) render gate consumes — a restarted container's supervisor
// document starts empty and would otherwise wipe the records on every start
// (see mergeStageStatuses for the Index + Hash gate). The merge is anchored
// on the live cell.Spec, so an edited create stage's prior done drops on the
// next populate.
//
// Supervisor status (issue #1711): for an Attachable container the
// tty/supervisor.json document kuketty writes is read on every pass, in any
// state, and fills Repos, Stages and Supervisor; Reason and Message are then
// derived from it (deriveContainerReason).
func (r *Exec) populateCellContainerStatuses(cell *intmodel.Cell) error {
	if len(cell.Spec.Containers) == 0 {
		cell.Status.Containers = []intmodel.ContainerStatus{}
		return nil
	}

	// Snapshot prior Stages keyed by container ID so the post-pull merge can
	// re-thread done records across a stop -> start. The unconditional
	// cell.Status.Containers overwrite at the end of this function would
	// otherwise drop them whenever the live pull returns nil (container not
	// Ready, or pull failed) and strand phase C2's render gate.
	priorStages := make(map[string][]intmodel.StageStatus, len(cell.Status.Containers))
	// Snapshot prior CreatedAt by container ID so the AGE column on
	// `kuke get container` survives the unconditional overwrite below.
	// Issue #605.
	priorCreatedAt := make(map[string]time.Time, len(cell.Status.Containers))
	// Snapshot prior StartTime/FinishTime by container ID, same observe-and-
	// preserve contract as CreatedAt: containerd's task status carries no start
	// time, and a Stopped task's ExitTime is lost once its record is reaped, so
	// both timestamps must survive the unconditional overwrite below rather than
	// reset to the zero value on every pull. Issue #1137.
	priorStartTime := make(map[string]time.Time, len(cell.Status.Containers))
	priorFinishTime := make(map[string]time.Time, len(cell.Status.Containers))
	// Snapshot prior ExitCode under the same contract as FinishTime: once a
	// Stopped task's record is reaped, the ErrTaskNotFound -> Stopped branch
	// reports a zero ExitCode/ExitTime, so a preserved FinishTime would otherwise
	// pair with a reset ExitCode/ExitSignal (a SIGKILLed container showing
	// FinishTime=T with exit code 0 / no signal — a self-contradictory status).
	// Preserving ExitCode in lockstep keeps the exit triple consistent. Issue #1137.
	priorExitCode := make(map[string]int, len(cell.Status.Containers))
	// Snapshot prior RestartCount/RestartTime under the same observe-and-preserve
	// contract as the timestamps above. The reconciler's restart-on-exit pass
	// (maybeRestartExitedContainers) is the *sole writer* of these counters
	// (#1234); populate never increments — it only carries the persisted values
	// across the unconditional overwrite below so the count stays monotonic and
	// survives every reconciliation pass. Issue #1234 (epic #1151).
	priorRestartCount := make(map[string]int, len(cell.Status.Containers))
	priorRestartTime := make(map[string]time.Time, len(cell.Status.Containers))
	// Snapshot prior Repos and Supervisor: when this pass reads no valid
	// supervisor document (missing, unsupported, invalid) and the task record
	// is gone, the last reported values stay rather than being wiped.
	// Issue #1711.
	priorRepos := make(map[string][]intmodel.RepoStatus, len(cell.Status.Containers))
	priorSupervisor := make(map[string]*v1beta1.SupervisorStatus, len(cell.Status.Containers))
	// Snapshot prior Reason/Message: a container whose task was deleted
	// (Stopped: wind-down, teardown, reboot) keeps the reason it ended with.
	type reasonPair struct{ reason, message string }
	priorReason := make(map[string]reasonPair, len(cell.Status.Containers))
	for _, prev := range cell.Status.Containers {
		priorRepos[prev.ID] = prev.Repos
		priorSupervisor[prev.ID] = prev.Supervisor
		priorReason[prev.ID] = reasonPair{reason: prev.Reason, message: prev.Message}
		priorStages[prev.ID] = prev.Stages
		priorCreatedAt[prev.ID] = prev.CreatedAt
		priorStartTime[prev.ID] = prev.StartTime
		priorFinishTime[prev.ID] = prev.FinishTime
		priorExitCode[prev.ID] = prev.ExitCode
		priorRestartCount[prev.ID] = prev.RestartCount
		priorRestartTime[prev.ID] = prev.RestartTime
	}

	statuses := make([]intmodel.ContainerStatus, 0, len(cell.Spec.Containers))
	now := r.nowUTC()

	for _, containerSpec := range cell.Spec.Containers {
		// Get container observation (state + exit code) from containerd.
		// ExitCode flows into ContainerStatus so the RestartPolicy gate in
		// refresh.go can distinguish clean exits (0) from failures on
		// `on-failure` policy. The state-only failure mode is preserved —
		// any error here zeros both fields and we log + continue, same as
		// the pre-#1003 behavior.
		obs, target, err := r.observeContainer(*cell, containerSpec.ID)
		if err != nil {
			r.logger.DebugContext(r.ctx, "failed to get container observation",
				"container", containerSpec.ID,
				"error", err)
			obs = ContainerObservation{State: intmodel.ContainerStateUnknown}
		}

		// CreatedAt: stamp on the first observation, preserve thereafter.
		// Mirrors the realm/space/stack/cell lifecycle-stamp pattern in
		// metadata.go's stamp*Lifecycle helpers. Issue #605.
		createdAt := priorCreatedAt[containerSpec.ID]
		if createdAt.IsZero() {
			createdAt = now
		}

		// StartTime: containerd's task status exposes no start time, so stamp
		// it the first time the container is observed Ready (Running) and
		// preserve thereafter — the same observe-and-preserve contract as
		// CreatedAt (#605). A container that has never been Ready keeps a zero
		// StartTime. Issue #1137.
		startTime := priorStartTime[containerSpec.ID]
		if startTime.IsZero() && obs.State == intmodel.ContainerStateReady {
			startTime = now
		}

		// FinishTime / ExitCode move in lockstep: the wall-clock time containerd
		// recorded the task's death (obs.ExitTime, non-zero only once Stopped) and
		// the matching exit code. Both are cleared when the container is Ready
		// again (a running task has not finished and has no meaningful exit code);
		// both are refreshed only on a genuine exit observation (non-zero ExitTime,
		// i.e. the TaskStatus-success Stopped branch); otherwise both are preserved
		// across transient NotCreated/Unknown/reaped-task observations. Preserving
		// ExitCode here — not re-reading the obs value below — is what keeps a
		// reaped SIGKILL from showing FinishTime=T with exit code 0. Issue #1137.
		finishTime := priorFinishTime[containerSpec.ID]
		exitCode := priorExitCode[containerSpec.ID]
		switch {
		case obs.State == intmodel.ContainerStateReady:
			finishTime = time.Time{}
			exitCode = 0
		case !obs.ExitTime.IsZero():
			finishTime = obs.ExitTime
			exitCode = obs.ExitCode
		}

		// RestartCount/RestartTime: pure preserve. The reconciler's
		// restart-on-exit pass (maybeRestartExitedContainers, #1233) is the sole
		// writer — it bumps the count by one and stamps the time after a
		// successful relaunch. populate never increments; it only carries the
		// persisted values across this unconditional overwrite so the count is
		// monotonic and survives reconciliation. A container that never restarted
		// preserves a zero from a zero. Issue #1234 (epic #1151).
		status := intmodel.ContainerStatus{
			Name:         containerSpec.ID,
			ID:           containerSpec.ID,
			CreatedAt:    createdAt,
			State:        obs.State,
			RestartCount: priorRestartCount[containerSpec.ID],
			RestartTime:  priorRestartTime[containerSpec.ID],
			StartTime:    startTime,
			FinishTime:   finishTime,
			ExitCode:     exitCode,
			ExitSignal:   exitSignalName(exitCode),
		}
		// ImagePull: live only, never carried over from the prior status and
		// dropped by writeCellMetadata (issue #1845).
		if target.containerdID != "" {
			if pull, ok := r.ctrClient.ImagePullStatus(target.namespace, target.containerdID); ok {
				status.ImagePull = imagePullStatus(pull)
			}
		}
		// Read the supervisor document kuketty keeps in the tty directory
		// (issue #1711), in any state: it carries the repo and create-stage
		// outcomes, the supervisor's phase and its exit, including after a
		// setup failure. Without a valid document the last reported values
		// stay only while the task record is gone (see taskRecordGone): a
		// live task without one is a run whose kuketty wrote none, and the
		// previous run's record must not be credited to it.
		var liveStages []intmodel.StageStatus
		var docResult supervisorDocResult
		if containerSpec.Attachable {
			// kuketty's tty directory is under the container's CellName, which
			// is not the cell's name for a container created before issue
			// #1851 in a cell that sets another spec.id.
			docResult = readSupervisorDoc(fs.ContainerTTYDir(
				r.opts.RunPath,
				cell.Spec.RealmName, cell.Spec.SpaceName, cell.Spec.StackName,
				containerCellName(*cell, &containerSpec),
				containerSpec.ID,
			))
			switch {
			case docResult.State == supervisorDocValid:
				liveStages = applySupervisorDoc(&status, docResult.Doc)
			case taskRecordGone(obs.State):
				status.Repos = priorRepos[containerSpec.ID]
				status.Supervisor = priorSupervisor[containerSpec.ID].DeepCopy()
			}
			if docResult.State != supervisorDocValid && docResult.State != supervisorDocMissing {
				r.logger.WarnContext(r.ctx, "ignoring supervisor status document",
					"container", containerSpec.ID,
					"state", docResult.State.String(),
					"reason", docResult.Detail)
			}
		}
		// Merge live + prior stages against the current spec so done
		// records survive stop/start and edited stages drop their prior
		// done. See mergeStageStatuses for the Index + Hash contract.
		status.Stages = mergeStageStatuses(containerSpec, priorStages[containerSpec.ID], liveStages)
		// Reasons (issue #1711): derived when the task ended on its own
		// (Error/Failed); kept from the previous pass once the task record
		// is deleted (Stopped keeps its exit code too, see above), so a
		// failure stays inspectable after wind-down or a reboot; cleared
		// otherwise. A container stopped while running had no reason to
		// keep.
		if status.State == intmodel.ContainerStateStopped {
			prior := priorReason[containerSpec.ID]
			status.Reason, status.Message = prior.reason, prior.message
		} else {
			status.Reason, status.Message = deriveContainerReason(status, containerSpec.Attachable, docResult)
		}
		statuses = append(statuses, status)
	}

	cell.Status.Containers = statuses
	return nil
}

// imagePullStatus maps the ctr-layer pull progress onto the wire type.
func imagePullStatus(p ctr.PullProgress) *v1beta1.ImagePullStatus {
	state := v1beta1.ImagePullPulling
	if p.Unpacking {
		state = v1beta1.ImagePullUnpacking
	}
	return &v1beta1.ImagePullStatus{
		Ref:            p.Ref,
		State:          state,
		BytesDone:      p.BytesDone,
		BytesTotal:     p.BytesTotal,
		LayersDone:     p.LayersDone,
		LayersTotal:    p.LayersTotal,
		BytesPerSecond: p.BytesPerSecond,
		StartedAt:      p.StartedAt,
		LastProgress:   p.LastProgress,
	}
}

// PopulateAndPersistCellContainerStatuses populates container statuses from containerd
// and persists them by updating cell metadata. This should be used when the cell status
// changes need to be persisted to disk.
func (r *Exec) PopulateAndPersistCellContainerStatuses(cell *intmodel.Cell) error {
	if err := r.populateCellContainerStatuses(cell); err != nil {
		return err
	}
	return r.UpdateCellMetadata(*cell)
}
