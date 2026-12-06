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

package netpolicy_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/errdefs"
	intmodel "github.com/eminwux/kukeon/internal/modelhub"
	"github.com/eminwux/kukeon/internal/netpolicy"
)

// fakeRunner records every iptables invocation and returns canned responses
// keyed by the first few args. Unknown calls succeed silently.
type fakeRunner struct {
	calls [][]string
	// respond maps a space-joined prefix of args to (stdout, err).
	respond map[string]fakeResp
}

type fakeResp struct {
	out []byte
	err error
}

func (f *fakeRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string(nil), args...))
	key := strings.Join(args, " ")
	if f.respond != nil {
		if r, ok := f.respond[key]; ok {
			return r.out, r.err
		}
	}
	return nil, nil
}

func newEnforcer(runner *fakeRunner) *netpolicy.IptablesEnforcer {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return netpolicy.NewIptablesEnforcerWithRunner(logger, runner)
}

func TestEnforcer_ApplyNilIsNoop(t *testing.T) {
	runner := &fakeRunner{}
	e := newEnforcer(runner)
	if err := e.Apply(context.Background(), nil); err != nil {
		t.Fatalf("nil Apply: %v", err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("nil Apply must not invoke iptables; got %v", runner.calls)
	}
}

func TestEnforcer_ApplyEmitsExpectedSequence(t *testing.T) {
	runner := &fakeRunner{
		respond: map[string]fakeResp{
			// Make -C and -L succeed where we want to skip the creation step.
			"-C FORWARD -j KUKEON-EGRESS": {err: errAbsentRule()},
			"-L KUKEON-EGRESS -n":         {err: errAbsentChain()},
		},
	}
	e := newEnforcer(runner)

	p, err := netpolicy.FromInternal("main", "blog", "br0", &intmodel.EgressPolicy{
		Default: intmodel.EgressDefaultDeny,
		Allow: []intmodel.EgressAllowRule{
			{CIDR: "10.0.0.0/8", Ports: []int{5432}},
		},
	})
	if err != nil {
		t.Fatalf("FromInternal: %v", err)
	}
	// Make the per-space chain appear absent so -N gets called.
	runner.respond["-L "+p.ChainName()+" -n"] = fakeResp{err: errAbsentChain()}

	if err = e.Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if !wasCalled(runner, []string{"-N", "KUKEON-EGRESS"}) {
		t.Errorf("expected -N KUKEON-EGRESS; calls = %v", runner.calls)
	}
	if !wasCalled(runner, []string{"-I", "FORWARD", "1", "-j", "KUKEON-EGRESS"}) {
		t.Errorf("expected FORWARD jump to KUKEON-EGRESS; calls = %v", runner.calls)
	}
	if !wasCalled(runner, []string{"-N", p.ChainName()}) {
		t.Errorf("expected -N %s; calls = %v", p.ChainName(), runner.calls)
	}
	if !wasCalled(runner, []string{"-F", p.ChainName()}) {
		t.Errorf("expected -F %s (flush); calls = %v", p.ChainName(), runner.calls)
	}

	// Must include a DROP rule with the policy comment tag.
	foundDrop := false
	for _, c := range runner.calls {
		joined := strings.Join(c, " ")
		if strings.HasPrefix(joined, "-A "+p.ChainName()) && strings.Contains(joined, "-j DROP") {
			foundDrop = true
			break
		}
	}
	if !foundDrop {
		t.Errorf("expected terminal DROP rule; calls = %v", runner.calls)
	}
}

func TestEnforcer_ApplyIsIdempotentWhenMasterExists(t *testing.T) {
	runner := &fakeRunner{
		respond: map[string]fakeResp{
			// Simulate master chain + FORWARD jump already present.
			"-L KUKEON-EGRESS -n":         {}, // nil err means "exists"
			"-C FORWARD -j KUKEON-EGRESS": {},
		},
	}
	e := newEnforcer(runner)

	p, _ := netpolicy.FromInternal("main", "blog", "br0", &intmodel.EgressPolicy{
		Default: intmodel.EgressDefaultDeny,
	})
	runner.respond["-L "+p.ChainName()+" -n"] = fakeResp{} // per-space chain exists too
	// Dispatch rule absent so we get one -A.
	dispatchCheckKey := "-C KUKEON-EGRESS -i br0 -m comment --comment kukeon:main:blog:dispatch -j " + p.ChainName()
	runner.respond[dispatchCheckKey] = fakeResp{err: errAbsentRule()}

	if err := e.Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	// -N KUKEON-EGRESS must NOT be invoked since -L succeeded.
	if wasCalled(runner, []string{"-N", "KUKEON-EGRESS"}) {
		t.Errorf("must not re-create existing master chain")
	}
	// -I FORWARD jump also must not be re-inserted.
	if wasCalled(runner, []string{"-I", "FORWARD", "1", "-j", "KUKEON-EGRESS"}) {
		t.Errorf("must not re-insert FORWARD jump when -C succeeds")
	}
	// Dispatch append should have occurred.
	if !wasCalled(runner, []string{
		"-A", "KUKEON-EGRESS", "-i", "br0", "-m", "comment",
		"--comment", "kukeon:main:blog:dispatch", "-j", p.ChainName(),
	}) {
		t.Errorf("expected dispatch -A; calls = %v", runner.calls)
	}
}

func TestEnforcer_RemoveFlushesAndDeletes(t *testing.T) {
	runner := &fakeRunner{
		respond: map[string]fakeResp{
			// No dispatch rules — master list empty.
			"-S KUKEON-EGRESS": {out: []byte("-N KUKEON-EGRESS\n")},
		},
	}
	e := newEnforcer(runner)
	if err := e.Remove(context.Background(), "main", "blog"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	chain := chainFor("main", "blog")
	if !wasCalled(runner, []string{"-F", chain}) {
		t.Errorf("expected -F %s; calls = %v", chain, runner.calls)
	}
	if !wasCalled(runner, []string{"-X", chain}) {
		t.Errorf("expected -X %s; calls = %v", chain, runner.calls)
	}
}

func TestEnforcer_RemoveDeletesDispatchRules(t *testing.T) {
	// Build a Policy so we can get the chain name the enforcer will use.
	p, _ := netpolicy.FromInternal("main", "blog", "br0", &intmodel.EgressPolicy{
		Default: intmodel.EgressDefaultDeny,
	})
	chain := p.ChainName()

	// iptables -S output containing one matching rule.
	listOut := "-N KUKEON-EGRESS\n" +
		"-A KUKEON-EGRESS -i br0 -m comment --comment \"kukeon:main:blog:dispatch\" -j " + chain + "\n"
	runner := &fakeRunner{
		respond: map[string]fakeResp{
			"-S KUKEON-EGRESS": {out: []byte(listOut)},
		},
	}
	e := newEnforcer(runner)
	if err := e.Remove(context.Background(), "main", "blog"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	// Must emit a -D with the args from the -A line.
	foundDelete := false
	for _, c := range runner.calls {
		joined := strings.Join(c, " ")
		if strings.HasPrefix(joined, "-D KUKEON-EGRESS") && strings.Contains(joined, "-j "+chain) {
			foundDelete = true
			break
		}
	}
	if !foundDelete {
		t.Errorf("expected -D dispatch rule; calls = %v", runner.calls)
	}
}

// errAbsentChain and errAbsentRule are what iptables (legacy and nft) prints
// for a chain or rule that does not exist.
func errAbsentChain() error { return errors.New("iptables: No chain/target/match by that name") }

func errAbsentRule() error {
	return errors.New("iptables: Bad rule (does a matching rule exist in that chain?)")
}

// errIncompatibleChain is iptables-nft 1.8.9's answer to a listing of a chain
// that does not exist, when the filter table holds rules it cannot parse.
func errIncompatibleChain(chain string) error {
	return errors.New("iptables v1.8.9 (nf_tables): chain `" + chain +
		"' in table `filter' is incompatible, use 'nft' tool")
}

// TestEnforcer_ApplyCreatesChainListedAsIncompatible pins that a listing
// iptables-nft 1.8.9 answers with "incompatible" is an absent chain: Apply
// creates it instead of failing, as on a host whose newer iptables wrote rules
// the kukeond image's iptables cannot parse.
func TestEnforcer_ApplyCreatesChainListedAsIncompatible(t *testing.T) {
	p, _ := netpolicy.FromInternal("main", "blog", "br0", &intmodel.EgressPolicy{Default: intmodel.EgressDefaultDeny})
	runner := &fakeRunner{respond: map[string]fakeResp{
		"-L " + p.ChainName() + " -n": {err: errIncompatibleChain(p.ChainName())},
	}}
	if err := newEnforcer(runner).Apply(context.Background(), p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !wasCalled(runner, []string{"-N", p.ChainName()}) {
		t.Errorf("expected -N %s; calls = %v", p.ChainName(), runner.calls)
	}
}

// failingRunner fails every call the way iptables-legacy does while another
// process holds the xtables lock.
type failingRunner struct{ calls [][]string }

func (f *failingRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string(nil), args...))
	return nil, errors.New("iptables: Another app is currently holding the xtables lock. exit status 4")
}

// TestEnforcer_RemoveSurfacesIptablesFailure pins that Remove returns a real
// iptables failure instead of reporting success as if the chain were absent
// (issue #1979).
func TestEnforcer_RemoveSurfacesIptablesFailure(t *testing.T) {
	runner := &failingRunner{}
	e := netpolicy.NewIptablesEnforcerWithRunner(slog.New(slog.NewTextHandler(io.Discard, nil)), runner)
	err := e.Remove(context.Background(), "main", "blog")
	if !errors.Is(err, errdefs.ErrEgressRemove) {
		t.Fatalf("Remove = %v, want ErrEgressRemove", err)
	}
}

// TestEnforcer_RemoveToleratesAbsentChain pins that a chain that is already
// gone (iptables' own "No chain" answer) still removes cleanly.
func TestEnforcer_RemoveToleratesAbsentChain(t *testing.T) {
	chain := chainFor("main", "blog")
	runner := &fakeRunner{respond: map[string]fakeResp{
		"-S KUKEON-EGRESS": {err: errAbsentChain()},
		"-F " + chain:      {err: errAbsentChain()},
		"-X " + chain:      {err: errAbsentChain()},
	}}
	if err := newEnforcer(runner).Remove(context.Background(), "main", "blog"); err != nil {
		t.Fatalf("Remove of an absent chain: %v", err)
	}
}

// TestEnforcer_ApplyDoesNotDuplicateOnCheckFailure pins that a -C check that
// fails for any reason other than a missing rule is returned, not taken as
// "missing" and followed by an append or insert of a duplicate rule.
func TestEnforcer_ApplyDoesNotDuplicateOnCheckFailure(t *testing.T) {
	runner := &failingRunner{}
	e := netpolicy.NewIptablesEnforcerWithRunner(slog.New(slog.NewTextHandler(io.Discard, nil)), runner)
	p, _ := netpolicy.FromInternal("main", "blog", "br0", &intmodel.EgressPolicy{Default: intmodel.EgressDefaultDeny})
	if err := e.Apply(context.Background(), p); !errors.Is(err, errdefs.ErrEgressApply) {
		t.Fatalf("Apply = %v, want ErrEgressApply", err)
	}
	for _, call := range runner.calls {
		if call[0] == "-N" || call[0] == "-I" || call[0] == "-A" {
			t.Errorf("Apply wrote %v after a failed check; calls = %v", call, runner.calls)
		}
	}
}

// TestIptablesEnforcerPassesWait pins that the enforcer calls iptables with
// -w, so it waits for the xtables lock instead of failing on iptables-legacy.
func TestIptablesEnforcerPassesWait(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "args")
	script := "#!/bin/sh\necho \"$@\" >> " + logPath + "\n"
	if err := os.WriteFile(filepath.Join(dir, "iptables"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	e := netpolicy.NewIptablesEnforcer(slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := e.Remove(context.Background(), "main", "blog"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if !strings.HasPrefix(line, "-w ") {
			t.Errorf("iptables called without -w: %q", line)
		}
	}
}

// fakeIptables puts an iptables on PATH that prints message on stderr and
// exits with code, for a listing (-L, -S) only or for every call, so the real
// runner returns an *exec.ExitError with that exit status.
func fakeIptables(t *testing.T, message string, code int, listingsOnly bool) {
	t.Helper()
	dir := t.TempDir()
	msgPath := filepath.Join(dir, "message")
	if err := os.WriteFile(msgPath, []byte(message+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fail := "cat " + msgPath + " >&2; exit " + strconv.Itoa(code)
	script := "#!/bin/sh\n" + fail + "\n"
	if listingsOnly {
		// $1 is -w.
		script = "#!/bin/sh\ncase \"$2\" in -L|-S) " + fail + ";; esac\nexit 0\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "iptables"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// TestEnforcer_AbsentNeedsExitStatusOne pins the exit-status half of the
// "absent" check through the real runner: iptables' "No chain" or
// "incompatible" answer is absent only with exit status 1. With any other
// status (4: the xtables lock, a resource problem) it is a failure to return.
func TestEnforcer_AbsentNeedsExitStatusOne(t *testing.T) {
	p, _ := netpolicy.FromInternal("main", "blog", "br0", &intmodel.EgressPolicy{Default: intmodel.EgressDefaultDeny})
	for _, tc := range []struct {
		name         string
		message      string
		code         int
		listingsOnly bool
		run          func(e *netpolicy.IptablesEnforcer) error
		want         error
	}{
		{
			name: "remove, no chain, exit 1", message: errAbsentChain().Error(), code: 1,
			run: func(e *netpolicy.IptablesEnforcer) error { return e.Remove(context.Background(), "main", "blog") },
		},
		{
			name: "remove, no chain, exit 4", message: errAbsentChain().Error(), code: 4,
			run:  func(e *netpolicy.IptablesEnforcer) error { return e.Remove(context.Background(), "main", "blog") },
			want: errdefs.ErrEgressRemove,
		},
		{
			name: "apply, incompatible listing, exit 1", message: errIncompatibleChain(p.ChainName()).Error(),
			code: 1, listingsOnly: true,
			run: func(e *netpolicy.IptablesEnforcer) error { return e.Apply(context.Background(), p) },
		},
		{
			name: "apply, incompatible listing, exit 4", message: errIncompatibleChain(p.ChainName()).Error(),
			code: 4, listingsOnly: true,
			run:  func(e *netpolicy.IptablesEnforcer) error { return e.Apply(context.Background(), p) },
			want: errdefs.ErrEgressApply,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeIptables(t, tc.message, tc.code, tc.listingsOnly)
			err := tc.run(netpolicy.NewIptablesEnforcer(slog.New(slog.NewTextHandler(io.Discard, nil))))
			if tc.want == nil && err != nil {
				t.Fatalf("got %v, want the absent answer tolerated", err)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestNoopEnforcerMatchesInterface(t *testing.T) {
	var _ netpolicy.Enforcer = netpolicy.NoopEnforcer{}
	var _ netpolicy.Enforcer = (*netpolicy.IptablesEnforcer)(nil)
}

// chainFor mirrors netpolicy.chainName for test-side lookups. The function
// is unexported in the package; we reuse FromInternal to reach ChainName.
func chainFor(realm, space string) string {
	p, _ := netpolicy.FromInternal(realm, space, "br", &intmodel.EgressPolicy{
		Default: intmodel.EgressDefaultDeny,
	})
	return p.ChainName()
}

func wasCalled(f *fakeRunner, want []string) bool {
	for _, got := range f.calls {
		if sliceEq(got, want) {
			return true
		}
	}
	return false
}

func sliceEq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
