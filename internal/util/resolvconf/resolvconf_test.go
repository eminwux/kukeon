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

package resolvconf_test

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/eminwux/kukeon/internal/util/resolvconf"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

const (
	etcPath     = "/proc/1/root/etc/resolv.conf"
	systemdPath = "/proc/1/root/run/systemd/resolve/resolv.conf"
)

// fakeReader serves files from a map; a missing key is os.ErrNotExist. It
// records every path read.
func fakeReader(files map[string]string, read *[]string) resolvconf.Reader {
	return resolvconf.Reader{
		ReadFile: func(p string) ([]byte, error) {
			if read != nil {
				*read = append(*read, p)
			}
			s, ok := files[p]
			if !ok {
				return nil, os.ErrNotExist
			}
			return []byte(s), nil
		},
	}
}

func eq(t *testing.T, what string, got, want []string) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

func TestParse(t *testing.T) {
	f := resolvconf.Parse([]byte(`# comment
; other comment
nameserver 192.168.1.1
nameserver ::1
domain old.lan
search lan corp.lan
options edns0
options trust-ad
sortlist 10.0.0.0
`))
	eq(t, "nameservers", f.Nameservers, []string{"192.168.1.1", "::1"})
	eq(t, "search", f.Search, []string{"lan", "corp.lan"})
	eq(t, "options", f.Options, []string{"edns0", "trust-ad"})
}

func TestUsable(t *testing.T) {
	for addr, want := range map[string]bool{
		"192.168.1.1":     true,
		"10.0.0.2":        true,
		"8.8.8.8":         true,
		"128.0.0.1":       true,
		"127.0.0.53":      false,
		"127.255.255.254": false,
		"0.0.0.0":         false,
		"::1":             false,
		"2001:db8::1":     false,
		"::ffff:10.0.0.1": false,
		"10.0.0.256":      false,
		"192.168.1.1/24":  false,
		"localhost":       false,
		"":                false,
	} {
		if got := resolvconf.Usable(addr); got != want {
			t.Errorf("Usable(%q) = %v, want %v", addr, got, want)
		}
	}
}

func TestHostNameserverAndSearchKept(t *testing.T) {
	r := fakeReader(map[string]string{etcPath: "nameserver 192.168.1.1\nsearch lan\n"}, nil)

	cell := r.ForCell(nil)
	eq(t, "cell nameservers", cell.Nameservers, []string{"192.168.1.1"})
	eq(t, "cell search", cell.Search, []string{"lan"})
	if cell.Fallback {
		t.Error("cell: unexpected fallback")
	}

	host := r.ForHostNetwork(nil)
	if string(resolvconf.Render(host)) != "nameserver 192.168.1.1\nsearch lan\n" {
		t.Errorf("kukeond file = %q, want the host file verbatim", resolvconf.Render(host))
	}
}

func TestSystemdResolvedHost(t *testing.T) {
	r := fakeReader(map[string]string{
		etcPath:     "nameserver 127.0.0.53\noptions edns0 trust-ad\nsearch home\n",
		systemdPath: "nameserver 10.0.0.2\nsearch corp.lan\n",
	}, nil)

	cell := r.ForCell(nil)
	eq(t, "cell nameservers", cell.Nameservers, []string{"10.0.0.2"})
	// The search line comes from the same file as the nameservers.
	eq(t, "cell search", cell.Search, []string{"corp.lan"})

	host := r.ForHostNetwork(nil)
	want := "nameserver 127.0.0.53\noptions edns0 trust-ad\nsearch home\n"
	if got := string(resolvconf.Render(host)); got != want {
		t.Errorf("kukeond file = %q, want %q", got, want)
	}
}

func TestOnlyLoopbackAndIPv6FallsBack(t *testing.T) {
	r := fakeReader(map[string]string{
		etcPath:     "nameserver 127.0.0.53\nnameserver ::1\n",
		systemdPath: "nameserver fe80::1\nnameserver 2001:db8::53\n",
	}, nil)
	cell := r.ForCell(nil)
	if !cell.Fallback {
		t.Fatal("expected fallback")
	}
	eq(t, "cell nameservers", cell.Nameservers, []string{"1.1.1.1", "8.8.8.8"})
	eq(t, "sources", cell.Sources, []string{etcPath, systemdPath})
}

func TestNoFileAtAllFallsBack(t *testing.T) {
	r := fakeReader(map[string]string{}, nil)
	cell := r.ForCell(nil)
	if !cell.Fallback || len(cell.Sources) != 0 {
		t.Fatalf("cell = %+v, want fallback with no sources", cell)
	}
	host := r.ForHostNetwork(nil)
	if !host.Fallback {
		t.Fatal("kukeond: expected fallback")
	}
	eq(t, "kukeond nameservers", host.Nameservers, []string{"1.1.1.1", "8.8.8.8"})
}

func TestHostFileWithoutNameserverFallsBackForKukeond(t *testing.T) {
	r := fakeReader(map[string]string{etcPath: "search lan\noptions ndots:2\n"}, nil)
	host := r.ForHostNetwork(nil)
	if !host.Fallback || host.Raw != nil {
		t.Fatalf("kukeond = %+v, want a rendered fallback", host)
	}
	got := string(resolvconf.Render(host))
	for _, line := range []string{"nameserver 1.1.1.1\n", "nameserver 8.8.8.8\n", "search lan\n", "options ndots:2\n"} {
		if !strings.Contains(got, line) {
			t.Errorf("kukeond file %q lacks %q", got, line)
		}
	}
}

func TestCustomFallback(t *testing.T) {
	r := fakeReader(map[string]string{etcPath: "nameserver 127.0.0.53\n"}, nil)
	cell := r.ForCell(&v1beta1.ServerDNSSpec{FallbackNameservers: []string{"10.9.9.9"}})
	if !cell.Fallback {
		t.Fatal("expected fallback")
	}
	eq(t, "cell nameservers", cell.Nameservers, []string{"10.9.9.9"})
}

func TestNameserversOverride(t *testing.T) {
	var read []string
	r := fakeReader(map[string]string{
		etcPath: "nameserver 192.168.1.1\nsearch lan\noptions edns0\n",
	}, &read)
	cfg := &v1beta1.ServerDNSSpec{Nameservers: []string{"10.0.0.2"}}

	cell := r.ForCell(cfg)
	eq(t, "cell nameservers", cell.Nameservers, []string{"10.0.0.2"})
	eq(t, "cell search", cell.Search, []string{"lan"})
	eq(t, "cell options", cell.Options, nil)

	host := r.ForHostNetwork(cfg)
	if host.Raw != nil {
		t.Fatal("kukeond: override must not be the verbatim host file")
	}
	eq(t, "kukeond nameservers", host.Nameservers, []string{"10.0.0.2"})
	eq(t, "kukeond search", host.Search, []string{"lan"})
	eq(t, "kukeond options", host.Options, []string{"edns0"})
	got := string(resolvconf.Render(host))
	if strings.Contains(got, "192.168.1.1") {
		t.Errorf("kukeond file %q carries the host's nameserver", got)
	}
}

func TestSearchOverrideOnly(t *testing.T) {
	r := fakeReader(map[string]string{etcPath: "nameserver 192.168.1.1\nsearch lan\n"}, nil)
	cfg := &v1beta1.ServerDNSSpec{Search: []string{"corp.lan"}}

	cell := r.ForCell(cfg)
	eq(t, "cell nameservers", cell.Nameservers, []string{"192.168.1.1"})
	eq(t, "cell search", cell.Search, []string{"corp.lan"})

	host := r.ForHostNetwork(cfg)
	eq(t, "kukeond nameservers", host.Nameservers, []string{"192.168.1.1"})
	eq(t, "kukeond search", host.Search, []string{"corp.lan"})
}

func TestOptionsDroppedForCellsKeptForKukeond(t *testing.T) {
	r := fakeReader(map[string]string{etcPath: "nameserver 192.168.1.1\noptions edns0 trust-ad\n"}, nil)

	cellFile := string(resolvconf.Render(r.ForCell(nil)))
	if strings.Contains(cellFile, "options") {
		t.Errorf("cell file %q carries options", cellFile)
	}
	hostFile := string(resolvconf.Render(r.ForHostNetwork(nil)))
	if !strings.Contains(hostFile, "options edns0 trust-ad") {
		t.Errorf("kukeond file %q lacks the host's options", hostFile)
	}
}

func TestCellFileHasNoLoopbackOrIPv6(t *testing.T) {
	r := fakeReader(map[string]string{
		etcPath: "nameserver 127.0.0.53\nnameserver 192.168.1.1\nnameserver 2001:db8::1\n",
	}, nil)
	got := string(resolvconf.Render(r.ForCell(nil)))
	for _, bad := range []string{"127.0.0.53", "2001:db8::1"} {
		if strings.Contains(got, bad) {
			t.Errorf("cell file %q carries %s", got, bad)
		}
	}
	if !strings.Contains(got, "nameserver 192.168.1.1\n") {
		t.Errorf("cell file %q lacks the usable nameserver", got)
	}
}

func TestCandidateOrder(t *testing.T) {
	want := []string{
		"/proc/1/root/etc/resolv.conf",
		"/proc/1/root/run/systemd/resolve/resolv.conf",
		"/etc/resolv.conf",
		"/run/systemd/resolve/resolv.conf",
	}
	eq(t, "candidates", resolvconf.HostCandidates(), want)

	// Without the /proc/1/root files (CLI on the host), the unprefixed paths
	// are read.
	r := fakeReader(map[string]string{"/etc/resolv.conf": "nameserver 192.168.1.1\n"}, nil)
	eq(t, "cell nameservers", r.ForCell(nil).Nameservers, []string{"192.168.1.1"})
}

func TestRenderedFileParsesBack(t *testing.T) {
	res := resolvconf.Result{
		Nameservers: []string{"10.0.0.2", "10.0.0.3"},
		Search:      []string{"corp.lan", "lan"},
		Options:     []string{"ndots:2"},
	}
	f := resolvconf.Parse(resolvconf.Render(res))
	eq(t, "nameservers", f.Nameservers, res.Nameservers)
	eq(t, "search", f.Search, res.Search)
	eq(t, "options", f.Options, res.Options)
}

func TestReadsRealFilesWithZeroReader(t *testing.T) {
	dir := t.TempDir()
	p := dir + "/resolv.conf"
	if err := os.WriteFile(p, []byte("nameserver 10.1.2.3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := resolvconf.Reader{Candidates: []string{dir + "/missing", p}}
	res := r.ForCell(nil)
	eq(t, "nameservers", res.Nameservers, []string{"10.1.2.3"})
	eq(t, "sources", res.Sources, []string{p})
}
