// Copyright 2026 Emiliano Spinella (eminwux)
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

// Package resolvconf builds the /etc/resolv.conf kukeon renders for kukeond
// and for every cell (issue #1249). The rendering process reads the host's
// resolver files, never a cell: kukeond runs with HostPID, so it reaches
// the host's files through /proc/1/root; the CLI, and a daemon started
// directly on the host, read the same paths without the prefix. The
// ServerConfiguration `dns` block overrides the host's nameservers and
// search domains, and supplies the fallback nameservers written when no
// usable nameserver is found.
package resolvconf

import (
	"bufio"
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// hostRootPrefix is the path through which a HostPID process reaches the
// host's root filesystem.
const hostRootPrefix = "/proc/1/root"

// maxSymlinkHops bounds the symlink walk readHostFile does under
// hostRootPrefix.
const maxSymlinkHops = 8

// HostCandidates returns the host resolver files, in the order they are
// tried: the host's files through /proc/1/root, then the same two paths
// without the prefix.
func HostCandidates() []string {
	return []string{
		hostRootPrefix + "/etc/resolv.conf",
		hostRootPrefix + "/run/systemd/resolve/resolv.conf",
		"/etc/resolv.conf",
		"/run/systemd/resolve/resolv.conf",
	}
}

// DefaultFallbackNameservers returns the nameservers written when no usable
// nameserver is found and the `dns` block sets no fallbackNameservers.
func DefaultFallbackNameservers() []string {
	return []string{"1.1.1.1", "8.8.8.8"}
}

// File is a parsed resolv.conf: the nameserver addresses, the search
// domains and the option tokens, each in file order.
type File struct {
	Nameservers []string
	Search      []string
	Options     []string
}

// Parse reads the nameserver, search, domain and options lines of a
// resolv.conf. As in glibc, the last search or domain line wins. Comments
// and unknown keywords are ignored.
func Parse(data []byte) File {
	var f File
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		fields := strings.Fields(line)
		switch fields[0] {
		case "nameserver":
			if len(fields) > 1 {
				f.Nameservers = append(f.Nameservers, fields[1])
			}
		case "search":
			f.Search = append([]string(nil), fields[1:]...)
		case "domain":
			f.Search = nil
			if len(fields) > 1 {
				f.Search = []string{fields[1]}
			}
		case "options":
			f.Options = append(f.Options, fields[1:]...)
		}
	}
	return f
}

// Usable reports whether a nameserver can serve a bridge-network cell: an
// IPv4 address that is neither loopback (127.0.0.0/8) nor unspecified.
// IPv6 addresses are not usable because cells have no IPv6 route.
func Usable(addr string) bool {
	if strings.Contains(addr, ":") {
		return false
	}
	ip := net.ParseIP(addr)
	if ip == nil || ip.To4() == nil {
		return false
	}
	return !ip.IsLoopback() && !ip.IsUnspecified()
}

// usableOnly returns the usable entries of addrs.
func usableOnly(addrs []string) []string {
	var out []string
	for _, a := range addrs {
		if Usable(a) {
			out = append(out, a)
		}
	}
	return out
}

// Result is a resolver file to render, plus what produced it.
type Result struct {
	// Raw, when non-nil, is written verbatim: the host file kukeond inherits
	// when the `dns` block overrides nothing.
	Raw []byte
	// Nameservers, Search and Options are rendered when Raw is nil.
	Nameservers []string
	Search      []string
	Options     []string
	// Fallback is set when no usable nameserver was found and Nameservers
	// holds the fallback list. Callers log one WARN for it.
	Fallback bool
	// Sources are the host files that were read, in order. A WARN for a
	// fallback names them.
	Sources []string
}

// Reader reads the host's resolver files. The zero value reads
// HostCandidates from the real filesystem.
type Reader struct {
	// ReadFile reads one candidate. Nil means readHostFile.
	ReadFile func(path string) ([]byte, error)
	// Candidates overrides HostCandidates.
	Candidates []string
}

// hostFile is one candidate that could be read.
type hostFile struct {
	path   string
	raw    []byte
	parsed File
}

// read returns every candidate that exists, in order.
func (r Reader) read() []hostFile {
	readFn := r.ReadFile
	if readFn == nil {
		readFn = readHostFile
	}
	candidates := r.Candidates
	if candidates == nil {
		candidates = HostCandidates()
	}
	var out []hostFile
	for _, p := range candidates {
		raw, err := readFn(p)
		if err != nil {
			continue
		}
		out = append(out, hostFile{path: p, raw: raw, parsed: Parse(raw)})
	}
	return out
}

// sources lists the paths of files.
func sources(files []hostFile) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, f.path)
	}
	return out
}

// fallbackFor returns the configured fallback nameservers, or the default.
func fallbackFor(cfg *v1beta1.ServerDNSSpec) []string {
	if cfg != nil && len(cfg.FallbackNameservers) > 0 {
		return append([]string(nil), cfg.FallbackNameservers...)
	}
	return DefaultFallbackNameservers()
}

// ForCell returns the resolver file of a bridge-network cell under cfg:
// usable nameservers only, the search domains, and no options. Without a
// nameservers override, they come from the first host file that has at
// least one usable nameserver; on a systemd-resolved host, /etc/resolv.conf
// lists only the 127.0.0.53 stub, so the systemd file supplies the real
// upstream. The search line comes from the same file. When no usable
// nameserver is found, the fallback nameservers are used and Fallback is
// set.
func (r Reader) ForCell(cfg *v1beta1.ServerDNSSpec) Result {
	files := r.read()
	res := Result{Sources: sources(files)}

	// The file the search line comes from: the first one with a usable
	// nameserver, or else the first one that exists.
	var picked *hostFile
	for i := range files {
		if len(usableOnly(files[i].parsed.Nameservers)) > 0 {
			picked = &files[i]
			break
		}
	}
	if picked == nil && len(files) > 0 {
		picked = &files[0]
	}

	if cfg != nil && len(cfg.Nameservers) > 0 {
		res.Nameservers = usableOnly(cfg.Nameservers)
	} else if picked != nil {
		res.Nameservers = usableOnly(picked.parsed.Nameservers)
	}
	if cfg != nil && len(cfg.Search) > 0 {
		res.Search = append([]string(nil), cfg.Search...)
	} else if picked != nil {
		res.Search = picked.parsed.Search
	}
	if len(res.Nameservers) == 0 {
		res.Nameservers = fallbackFor(cfg)
		res.Fallback = true
	}
	return res
}

// ForHostNetwork returns the resolver file of a host-network cell, which is
// kukeond's: it shares the host's network namespace, so a loopback stub
// such as systemd-resolved's 127.0.0.53 is reachable. With no override the
// first host file that exists is used verbatim. With an override, the
// override's values replace the host's and the host's options are kept.
// When no nameserver line results, the fallback nameservers are written and
// Fallback is set.
func (r Reader) ForHostNetwork(cfg *v1beta1.ServerDNSSpec) Result {
	files := r.read()
	res := Result{Sources: sources(files)}
	var host File
	if len(files) > 0 {
		host = files[0].parsed
	}

	overrideNS := cfg != nil && len(cfg.Nameservers) > 0
	overrideSearch := cfg != nil && len(cfg.Search) > 0
	if !overrideNS && !overrideSearch && len(host.Nameservers) > 0 {
		res.Raw = append([]byte(nil), files[0].raw...)
		res.Nameservers = host.Nameservers
		res.Search = host.Search
		res.Options = host.Options
		return res
	}

	res.Nameservers = host.Nameservers
	if overrideNS {
		res.Nameservers = append([]string(nil), cfg.Nameservers...)
	}
	res.Search = host.Search
	if overrideSearch {
		res.Search = append([]string(nil), cfg.Search...)
	}
	res.Options = host.Options
	if len(res.Nameservers) == 0 {
		res.Nameservers = fallbackFor(cfg)
		res.Fallback = true
	}
	return res
}

// ForCell is Reader{}.ForCell: the usable nameservers, search domains and
// fallback state of a bridge-network cell's resolver file under kukeond's
// `dns` configuration, read from the host's files. The DNS proxy of #1682
// forwards to the Nameservers it returns.
func ForCell(cfg *v1beta1.ServerDNSSpec) Result {
	return Reader{}.ForCell(cfg)
}

// ForHostNetwork is Reader{}.ForHostNetwork.
func ForHostNetwork(cfg *v1beta1.ServerDNSSpec) Result {
	return Reader{}.ForHostNetwork(cfg)
}

// renderHeader opens every file kukeon renders.
const renderHeader = "# Generated by kukeon from the host's resolver and the dns block of the\n" +
	"# server configuration. kukeon rewrites this file on every cell create and start.\n"

// Render returns the file content of res.
func Render(res Result) []byte {
	if res.Raw != nil {
		return append([]byte(nil), res.Raw...)
	}
	var b strings.Builder
	b.WriteString(renderHeader)
	for _, ns := range res.Nameservers {
		b.WriteString("nameserver ")
		b.WriteString(ns)
		b.WriteByte('\n')
	}
	if len(res.Search) > 0 {
		b.WriteString("search ")
		b.WriteString(strings.Join(res.Search, " "))
		b.WriteByte('\n')
	}
	if len(res.Options) > 0 {
		b.WriteString("options ")
		b.WriteString(strings.Join(res.Options, " "))
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// readHostFile reads path. Under /proc/1/root it follows symlinks itself,
// re-rooting each absolute target under the prefix: the kernel resolves an
// absolute symlink against the reading process's root, so a host
// /etc/resolv.conf -> /run/systemd/resolve/stub-resolv.conf would otherwise
// resolve inside kukeond's own filesystem.
func readHostFile(path string) ([]byte, error) {
	return readHostFileUnder(hostRootPrefix, path)
}

// readHostFileUnder is readHostFile with root in place of /proc/1/root, so
// tests can walk a temporary directory.
func readHostFileUnder(root, path string) ([]byte, error) {
	if !strings.HasPrefix(path, root+"/") {
		return os.ReadFile(path)
	}
	rel := strings.TrimPrefix(path, root)
	for range maxSymlinkHops {
		full := root + rel
		fi, err := os.Lstat(full)
		if err != nil {
			return nil, err
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			return os.ReadFile(full)
		}
		target, err := os.Readlink(full)
		if err != nil {
			return nil, err
		}
		if filepath.IsAbs(target) {
			rel = filepath.Clean(target)
		} else {
			rel = filepath.Clean(filepath.Join(filepath.Dir(rel), target))
		}
	}
	return nil, &os.PathError{Op: "open", Path: path, Err: syscall.ELOOP}
}
