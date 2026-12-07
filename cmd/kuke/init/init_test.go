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

package init_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/cmd/kuke"
	initpkg "github.com/eminwux/kukeon/cmd/kuke/init"
	kukshared "github.com/eminwux/kukeon/cmd/kuke/shared"
	"github.com/eminwux/kukeon/cmd/types"
	"github.com/eminwux/kukeon/internal/consts"
	"github.com/eminwux/kukeon/internal/controller"
	"github.com/eminwux/kukeon/internal/ctr"
	"github.com/eminwux/kukeon/internal/errdefs"
	"github.com/eminwux/kukeon/internal/sysuser"
	"github.com/eminwux/kukeon/internal/util/buildinfo"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var (
	_ = initpkg.NewInitCmd // ensure init package is linked in
	_ unsafe.Pointer       // mark unsafe as used
)

// Link names to access unexported symbols from cmd/kuke/init.
//
//go:linkname setFlags github.com/eminwux/kukeon/cmd/kuke/init.setFlags
func setFlags(cmd *cobra.Command) error

//go:linkname printHeader github.com/eminwux/kukeon/cmd/kuke/init.printHeader
func printHeader(cmd *cobra.Command, report controller.BootstrapReport)

//go:linkname printOverview github.com/eminwux/kukeon/cmd/kuke/init.printOverview
func printOverview(cmd *cobra.Command, report controller.BootstrapReport)

//go:linkname printRealmActions github.com/eminwux/kukeon/cmd/kuke/init.printRealmActions
func printRealmActions(cmd *cobra.Command, section controller.RealmSection)

//go:linkname printSpaceActions github.com/eminwux/kukeon/cmd/kuke/init.printSpaceActions
func printSpaceActions(cmd *cobra.Command, section controller.SpaceSection)

//go:linkname printStackActions github.com/eminwux/kukeon/cmd/kuke/init.printStackActions
func printStackActions(cmd *cobra.Command, section controller.StackSection)

//go:linkname printCellActions github.com/eminwux/kukeon/cmd/kuke/init.printCellActions
func printCellActions(cmd *cobra.Command, section controller.CellSection, image string)

//go:linkname printCNIActions github.com/eminwux/kukeon/cmd/kuke/init.printCNIActions
func printCNIActions(cmd *cobra.Command, report controller.BootstrapReport)

//go:linkname printDirAction github.com/eminwux/kukeon/cmd/kuke/init.printDirAction
func printDirAction(cmd *cobra.Command, label string, path string, created bool, existsPost bool)

//go:linkname printCgroupAction github.com/eminwux/kukeon/cmd/kuke/init.printCgroupAction
func printCgroupAction(cmd *cobra.Command, label string, existedPre bool, existsPost bool, created bool)

//go:linkname printContainerAction github.com/eminwux/kukeon/cmd/kuke/init.printContainerAction
func printContainerAction(cmd *cobra.Command, label string, existedPre bool, existsPost bool, created bool)

//go:linkname skipLiveCellState github.com/eminwux/kukeon/cmd/kuke/init.skipLiveCellState
func skipLiveCellState(path string, info os.FileInfo) bool

//go:linkname initSweepSkip github.com/eminwux/kukeon/cmd/kuke/init.initSweepSkip
func initSweepSkip(runPath string) func(path string, info os.FileInfo) bool

//go:linkname sweepRunPath github.com/eminwux/kukeon/cmd/kuke/init.sweepRunPath
func sweepRunPath(runPath string, uid, gid int) error

//go:linkname printStartAction github.com/eminwux/kukeon/cmd/kuke/init.printStartAction
func printStartAction(cmd *cobra.Command, label string, startedPre bool, startedPost bool, started bool)

//go:linkname runInit github.com/eminwux/kukeon/cmd/kuke/init.runInit
func runInit(cmd *cobra.Command, args []string) error

//go:linkname resolveKukeondImage github.com/eminwux/kukeon/cmd/kuke/init.resolveKukeondImage
func resolveKukeondImage() string

//go:linkname applyServerConfiguration github.com/eminwux/kukeon/cmd/kuke/init.applyServerConfiguration
func applyServerConfiguration(cmd *cobra.Command, spec v1beta1.ServerConfigurationSpec)

// ResolveKukeondImage exposes the unexported helper for tests.
func ResolveKukeondImage() string {
	return resolveKukeondImage()
}

// ApplyServerConfiguration exposes the unexported helper for tests.
func ApplyServerConfiguration(cmd *cobra.Command, spec v1beta1.ServerConfigurationSpec) {
	applyServerConfiguration(cmd, spec)
}

// Exported helpers

func SetFlags(cmd *cobra.Command) error {
	return setFlags(cmd)
}

func PrintHeader(cmd *cobra.Command, report controller.BootstrapReport) {
	printHeader(cmd, report)
}

func PrintOverview(cmd *cobra.Command, report controller.BootstrapReport) {
	printOverview(cmd, report)
}

func PrintRealmActions(cmd *cobra.Command, section controller.RealmSection) {
	printRealmActions(cmd, section)
}

func PrintSpaceActions(cmd *cobra.Command, section controller.SpaceSection) {
	printSpaceActions(cmd, section)
}

func PrintStackActions(cmd *cobra.Command, section controller.StackSection) {
	printStackActions(cmd, section)
}

func PrintCellActions(cmd *cobra.Command, section controller.CellSection, image string) {
	printCellActions(cmd, section, image)
}

func PrintCNIActions(cmd *cobra.Command, report controller.BootstrapReport) {
	printCNIActions(cmd, report)
}

func PrintDirAction(cmd *cobra.Command, label, path string, created, existsPost bool) {
	printDirAction(cmd, label, path, created, existsPost)
}

func PrintCgroupAction(cmd *cobra.Command, label string, existedPre, existsPost, created bool) {
	printCgroupAction(cmd, label, existedPre, existsPost, created)
}

func PrintContainerAction(cmd *cobra.Command, label string, existedPre, existsPost, created bool) {
	printContainerAction(cmd, label, existedPre, existsPost, created)
}

func PrintStartAction(cmd *cobra.Command, label string, startedPre, startedPost, started bool) {
	printStartAction(cmd, label, startedPre, startedPost, started)
}

func RunInit(cmd *cobra.Command) error {
	return runInit(cmd, nil)
}

func TestSetFlags(t *testing.T) {
	t.Cleanup(viper.Reset)

	testCases := []struct {
		name       string
		args       []string
		wantRealm  string
		wantSpace  string
		wantSuffix string
		wantCgroup string
	}{
		{
			name:       "defaults",
			args:       nil,
			wantRealm:  "default",
			wantSpace:  "default",
			wantSuffix: "kukeon.io",
			wantCgroup: "/kukeon",
		},
		{
			name: "overrides",
			args: []string{
				"--realm=dev",
				"--space=blue",
				"--containerd-namespace-suffix=dev.kukeon.io",
				"--cgroup-root=/kukeon-dev",
			},
			wantRealm:  "dev",
			wantSpace:  "blue",
			wantSuffix: "dev.kukeon.io",
			wantCgroup: "/kukeon-dev",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(viper.Reset)
			cmd := &cobra.Command{Use: "init"}
			if err := SetFlags(cmd); err != nil {
				t.Fatalf("setFlags failed: %v", err)
			}
			if err := cmd.Flags().Parse(tc.args); err != nil {
				t.Fatalf("parse flags: %v", err)
			}

			if got := viper.GetString(config.KUKE_INIT_REALM.ViperKey); got != tc.wantRealm {
				t.Errorf("realm mismatch: got %q want %q", got, tc.wantRealm)
			}
			if got := viper.GetString(config.KUKE_INIT_SPACE.ViperKey); got != tc.wantSpace {
				t.Errorf("space mismatch: got %q want %q", got, tc.wantSpace)
			}
			if got := viper.GetString(config.KUKEON_ROOT_NAMESPACE_SUFFIX.ViperKey); got != tc.wantSuffix {
				t.Errorf("namespace suffix mismatch: got %q want %q", got, tc.wantSuffix)
			}
			if got := viper.GetString(config.KUKEON_ROOT_CGROUP_ROOT.ViperKey); got != tc.wantCgroup {
				t.Errorf("cgroup root mismatch: got %q want %q", got, tc.wantCgroup)
			}
		})
	}
}

func TestPrintHeader(t *testing.T) {
	testCases := []struct {
		name     string
		report   controller.BootstrapReport
		expected []string
	}{
		{
			name: "initialized-default",
			report: controller.BootstrapReport{
				DefaultRealm: controller.RealmSection{RealmCreated: true},
			},
			expected: []string{"Initialized Kukeon runtime"},
		},
		{
			name: "initialized-system",
			report: controller.BootstrapReport{
				SystemCell: controller.CellSection{CellCreated: true},
			},
			expected: []string{"Initialized Kukeon runtime"},
		},
		{
			name:     "already",
			report:   controller.BootstrapReport{},
			expected: []string{"Kukeon runtime already initialized"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cmd, buf := newOutputCommand()
			PrintHeader(cmd, tc.report)
			got := buf.String()
			for _, want := range tc.expected {
				if !strings.Contains(got, want) {
					t.Fatalf("output %q missing %q", got, want)
				}
			}
		})
	}
}

func TestPrintOverview(t *testing.T) {
	cmd, buf := newOutputCommand()
	report := controller.BootstrapReport{
		DefaultRealm: controller.RealmSection{
			RealmName:                "realm-a",
			RealmContainerdNamespace: "namespace-a",
		},
		SystemRealm: controller.RealmSection{
			RealmName:                "kuke-system",
			RealmContainerdNamespace: "kuke-system.kukeon.io",
		},
		RunPath:      "/tmp/run",
		KukeondImage: "ghcr.io/eminwux/kukeon:v1.2.3",
	}
	PrintOverview(cmd, report)
	got := buf.String()

	want := []string{
		"Realm: realm-a (namespace: namespace-a)",
		"System realm: kuke-system (namespace: kuke-system.kukeon.io)",
		"Run path: /tmp/run",
		"Kukeond image: ghcr.io/eminwux/kukeon:v1.2.3",
	}
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Fatalf("output %q missing %q", got, w)
		}
	}
}

func TestPrintRealmActions(t *testing.T) {
	testCases := []struct {
		name     string
		section  controller.RealmSection
		expected []string
	}{
		{
			name: "created",
			section: controller.RealmSection{
				RealmName:                          "default",
				RealmContainerdNamespace:           "default.kukeon.io",
				RealmCreated:                       true,
				RealmContainerdNamespaceCreated:    true,
				RealmCgroupCreated:                 true,
				RealmCgroupExistsPost:              true,
				RealmContainerdNamespaceExistsPost: true,
			},
			expected: []string{
				"- realm \"default\": created",
				"- containerd namespace \"default.kukeon.io\": created",
				"- realm cgroup: created",
			},
		},
		{
			name: "already-existed",
			section: controller.RealmSection{
				RealmName:                          "default",
				RealmContainerdNamespace:           "default.kukeon.io",
				RealmCgroupExistsPre:               true,
				RealmCgroupExistsPost:              true,
				RealmContainerdNamespaceExistsPre:  true,
				RealmContainerdNamespaceExistsPost: true,
				RealmMetadataExistsPre:             true,
				RealmMetadataExistsPost:            true,
			},
			expected: []string{
				"- realm \"default\": already existed",
				"- containerd namespace \"default.kukeon.io\": already existed",
				"- realm cgroup: already existed",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cmd, buf := newOutputCommand()
			PrintRealmActions(cmd, tc.section)
			got := buf.String()
			for _, want := range tc.expected {
				if !strings.Contains(got, want) {
					t.Fatalf("output %q missing %q", got, want)
				}
			}
		})
	}
}

func TestPrintSpaceActions(t *testing.T) {
	testCases := []struct {
		name     string
		section  controller.SpaceSection
		expected []string
	}{
		{
			name: "created",
			section: controller.SpaceSection{
				SpaceName:              "default",
				SpaceCNINetworkName:    "net1",
				SpaceCreated:           true,
				SpaceCNINetworkCreated: true,
				SpaceCgroupCreated:     true,
			},
			expected: []string{
				"- space \"default\": created",
				"- network \"net1\": created",
				"- space cgroup: created",
			},
		},
		{
			name: "exists",
			section: controller.SpaceSection{
				SpaceName:                 "default",
				SpaceCNINetworkName:       "net2",
				SpaceMetadataExistsPre:    true,
				SpaceMetadataExistsPost:   true,
				SpaceCNINetworkExistsPre:  true,
				SpaceCNINetworkExistsPost: true,
				SpaceCgroupExistsPre:      true,
				SpaceCgroupExistsPost:     true,
			},
			expected: []string{
				"- space \"default\": already existed",
				"- network \"net2\": already existed",
				"- space cgroup: already existed",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cmd, buf := newOutputCommand()
			PrintSpaceActions(cmd, tc.section)
			got := buf.String()
			for _, want := range tc.expected {
				if !strings.Contains(got, want) {
					t.Fatalf("output %q missing %q", got, want)
				}
			}
		})
	}
}

func TestPrintStackActions(t *testing.T) {
	testCases := []struct {
		name     string
		section  controller.StackSection
		expected []string
	}{
		{
			name: "created",
			section: controller.StackSection{
				StackName:             "default",
				StackCreated:          true,
				StackCgroupCreated:    true,
				StackCgroupExistsPost: true,
			},
			expected: []string{
				"- stack \"default\": created",
				"- stack cgroup: created",
			},
		},
		{
			name: "already",
			section: controller.StackSection{
				StackName:               "default",
				StackMetadataExistsPre:  true,
				StackMetadataExistsPost: true,
				StackCgroupExistsPre:    true,
				StackCgroupExistsPost:   true,
			},
			expected: []string{
				"- stack \"default\": already existed",
				"- stack cgroup: already existed",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cmd, buf := newOutputCommand()
			PrintStackActions(cmd, tc.section)
			got := buf.String()
			for _, want := range tc.expected {
				if !strings.Contains(got, want) {
					t.Fatalf("output %q missing %q", got, want)
				}
			}
		})
	}
}

func TestPrintCellActions(t *testing.T) {
	testCases := []struct {
		name     string
		section  controller.CellSection
		image    string
		expected []string
	}{
		{
			name: "created",
			section: controller.CellSection{
				CellName:                    "kukeond",
				CellCreated:                 true,
				CellCgroupCreated:           true,
				CellRootContainerCreated:    true,
				CellStarted:                 true,
				CellCgroupExistsPost:        true,
				CellRootContainerExistsPost: true,
				CellStartedPost:             true,
			},
			image: "ghcr.io/eminwux/kukeon:v1.0.0",
			expected: []string{
				"- cell \"kukeond\": created (image ghcr.io/eminwux/kukeon:v1.0.0)",
				"- cell cgroup: created",
				"- cell root container: created",
				"- cell containers: started",
			},
		},
		{
			name: "already",
			section: controller.CellSection{
				CellName:                    "kukeond",
				CellMetadataExistsPre:       true,
				CellMetadataExistsPost:      true,
				CellCgroupExistsPre:         true,
				CellCgroupExistsPost:        true,
				CellRootContainerExistsPre:  true,
				CellRootContainerExistsPost: true,
				CellStartedPre:              true,
				CellStartedPost:             true,
			},
			expected: []string{
				"- cell \"kukeond\": already existed",
				"- cell cgroup: already existed",
				"- cell root container: already existed",
				"- cell containers: already running",
			},
		},
		{
			name:     "not-provisioned",
			section:  controller.CellSection{},
			expected: []string{"- cell: not provisioned"},
		},
		{
			// Ref-string drift renders "prior → desired" — the existing
			// #868 path. The transition is informative because the two
			// strings differ.
			name: "recreated-image-ref-drift",
			section: controller.CellSection{
				CellName:                     "kukeond",
				CellMetadataExistsPre:        true,
				CellMetadataExistsPost:       true,
				CellCgroupExistsPre:          true,
				CellCgroupExistsPost:         true,
				CellRootContainerExistsPre:   true,
				CellRootContainerExistsPost:  true,
				CellRootContainerCreated:     true,
				CellStartedPre:               true,
				CellStartedPost:              true,
				CellRecreatedDueToImageDrift: true,
				CellPriorImage:               "ghcr.io/eminwux/kukeon:v0.9.0",
			},
			image: "ghcr.io/eminwux/kukeon:v1.0.0",
			expected: []string{
				"- cell \"kukeond\": recreated (image drift: ghcr.io/eminwux/kukeon:v0.9.0 → ghcr.io/eminwux/kukeon:v1.0.0)",
				"- cell root container: created",
			},
		},
		{
			// Digest drift on the same ref: prior image string equals
			// desired so "prior → desired" would render the same string
			// twice — useless to the operator. The dedicated "image
			// digest drift on <ref>" message is the readable form for
			// the #915 defect-2 path.
			name: "recreated-image-digest-drift",
			section: controller.CellSection{
				CellName:                     "kukeond",
				CellMetadataExistsPre:        true,
				CellMetadataExistsPost:       true,
				CellCgroupExistsPre:          true,
				CellCgroupExistsPost:         true,
				CellRootContainerExistsPre:   true,
				CellRootContainerExistsPost:  true,
				CellRootContainerCreated:     true,
				CellStartedPre:               true,
				CellStartedPost:              true,
				CellRecreatedDueToImageDrift: true,
				CellPriorImage:               "docker.io/library/kukeon-local:dev",
			},
			image: "docker.io/library/kukeon-local:dev",
			expected: []string{
				"- cell \"kukeond\": recreated (image digest drift on docker.io/library/kukeon-local:dev)",
				"- cell root container: created",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cmd, buf := newOutputCommand()
			PrintCellActions(cmd, tc.section, tc.image)
			got := buf.String()
			for _, want := range tc.expected {
				if !strings.Contains(got, want) {
					t.Fatalf("output %q missing %q", got, want)
				}
			}
		})
	}
}

func TestPrintCNIActions(t *testing.T) {
	report := controller.BootstrapReport{
		CniConfigDir:          "/tmp/cni/config",
		CniCacheDir:           "/tmp/cni/cache",
		CniBinDir:             "/tmp/cni/bin",
		CniConfigDirCreated:   true,
		CniCacheDirCreated:    false,
		CniCacheDirExistsPost: true,
		CniBinDirExistsPost:   true,
	}

	cmd, buf := newOutputCommand()
	PrintCNIActions(cmd, report)
	got := buf.String()

	expect := []string{
		"- CNI config dir \"/tmp/cni/config\": created",
		"- CNI cache dir \"/tmp/cni/cache\": already existed",
		"- CNI bin dir \"/tmp/cni/bin\": already existed",
	}

	for _, e := range expect {
		if !strings.Contains(got, e) {
			t.Fatalf("output %q missing %q", got, e)
		}
	}
}

func TestPrintDirAction(t *testing.T) {
	testCases := []struct {
		name       string
		label      string
		path       string
		created    bool
		existsPost bool
		want       string
	}{
		{
			name:    "created",
			label:   "item",
			path:    "/tmp/item",
			created: true,
			want:    "- item \"/tmp/item\": created",
		},
		{
			name:       "existing",
			label:      "item",
			path:       "/tmp/item",
			existsPost: true,
			want:       "- item \"/tmp/item\": already existed",
		},
		{
			name:  "missing",
			label: "item",
			path:  "/tmp/item",
			want:  "- item \"/tmp/item\": not created",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cmd, buf := newOutputCommand()
			PrintDirAction(cmd, tc.label, tc.path, tc.created, tc.existsPost)
			got := buf.String()
			if !strings.Contains(got, tc.want) {
				t.Fatalf("output %q missing %q", got, tc.want)
			}
		})
	}
}

func TestPrintCgroupAction(t *testing.T) {
	testCases := []struct {
		name       string
		label      string
		existedPre bool
		existsPost bool
		created    bool
		want       string
	}{
		{
			name:    "created",
			label:   "realm",
			created: true,
			want:    "- realm cgroup: created",
		},
		{
			name:       "exists",
			label:      "realm",
			existsPost: true,
			want:       "- realm cgroup: already existed",
		},
		{
			name:       "missing-with-history",
			label:      "realm",
			existedPre: true,
			want:       "- realm cgroup: missing (was previously present)",
		},
		{
			name:  "missing",
			label: "realm",
			want:  "- realm cgroup: missing",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cmd, buf := newOutputCommand()
			PrintCgroupAction(cmd, tc.label, tc.existedPre, tc.existsPost, tc.created)
			got := buf.String()
			if !strings.Contains(got, tc.want) {
				t.Fatalf("output %q missing %q", got, tc.want)
			}
		})
	}
}

func TestPrintContainerAction(t *testing.T) {
	testCases := []struct {
		name       string
		label      string
		existedPre bool
		existsPost bool
		created    bool
		want       string
	}{
		{
			name:    "created",
			label:   "cell root container",
			created: true,
			want:    "- cell root container: created",
		},
		{
			name:       "exists",
			label:      "cell root container",
			existsPost: true,
			want:       "- cell root container: already existed",
		},
		{
			name:       "missing-with-history",
			label:      "cell root container",
			existedPre: true,
			want:       "- cell root container: missing (was previously present)",
		},
		{
			name:  "missing",
			label: "cell root container",
			want:  "- cell root container: missing",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cmd, buf := newOutputCommand()
			PrintContainerAction(cmd, tc.label, tc.existedPre, tc.existsPost, tc.created)
			got := buf.String()
			if !strings.Contains(got, tc.want) {
				t.Fatalf("output %q missing %q", got, tc.want)
			}
			if strings.Contains(got, "cgroup") {
				t.Fatalf("output %q must not contain \"cgroup\"", got)
			}
		})
	}
}

func TestPrintStartAction(t *testing.T) {
	testCases := []struct {
		name        string
		label       string
		startedPre  bool
		startedPost bool
		started     bool
		want        string
	}{
		{
			name:    "started",
			label:   "cell containers",
			started: true,
			want:    "- cell containers: started",
		},
		{
			name:        "already-running",
			label:       "cell containers",
			startedPost: true,
			want:        "- cell containers: already running",
		},
		{
			name:       "stopped-with-history",
			label:      "cell containers",
			startedPre: true,
			want:       "- cell containers: stopped (was previously running)",
		},
		{
			name:  "not-running",
			label: "cell containers",
			want:  "- cell containers: not running",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cmd, buf := newOutputCommand()
			PrintStartAction(cmd, tc.label, tc.startedPre, tc.startedPost, tc.started)
			got := buf.String()
			if !strings.Contains(got, tc.want) {
				t.Fatalf("output %q missing %q", got, tc.want)
			}
			if strings.Contains(got, "cgroup") {
				t.Fatalf("output %q must not contain \"cgroup\"", got)
			}
		})
	}
}

func TestRunInitErrors(t *testing.T) {
	testCases := []struct {
		name        string
		setup       func(*testing.T, *cobra.Command)
		wantErr     error
		expectError bool
	}{
		{
			name: "missing logger",
			setup: func(_ *testing.T, cmd *cobra.Command) {
				cmd.SetContext(context.Background())
			},
			wantErr:     errdefs.ErrLoggerNotFound,
			expectError: true,
		},
		{
			name: "unreachable containerd socket",
			setup: func(t *testing.T, cmd *cobra.Command) {
				t.Cleanup(viper.Reset)
				// The fail-fast root check sits before the containerd
				// preflight; mock euid=0 so this case still reaches the
				// containerd path it was written to exercise.
				restore := kukshared.SetGeteuidForTesting(func() int { return 0 })
				t.Cleanup(restore)
				tmp := t.TempDir()
				viper.Set(config.KUKEON_ROOT_RUN_PATH.ViperKey, tmp)
				viper.Set(config.KUKEON_ROOT_CONTAINERD_SOCKET.ViperKey, filepath.Join(tmp, "missing.sock"))
				// Point at a non-existent ServerConfiguration so Load
				// returns an empty doc and applyServerConfiguration does
				// not override the bogus socket above with whatever lives
				// in /etc/kukeon/kukeond.yaml on the test host. Issue #284
				// collapsed KUKE_INIT_SERVER_CONFIGURATION into
				// KUKEOND_CONFIGURATION — one source of truth.
				viper.Set(
					config.KUKEOND_CONFIGURATION.ViperKey,
					filepath.Join(tmp, "missing.yaml"),
				)
				// Re-seed package-init defaults that an earlier
				// t.Cleanup(viper.Reset) in this package will have
				// wiped — consts.ConfigureRuntime rejects empty values.
				viper.Set(config.KUKEON_ROOT_NAMESPACE_SUFFIX.ViperKey, config.KUKEON_ROOT_NAMESPACE_SUFFIX.Default)
				viper.Set(config.KUKEON_ROOT_CGROUP_ROOT.ViperKey, config.KUKEON_ROOT_CGROUP_ROOT.Default)
				logger := slog.New(slog.NewTextHandler(io.Discard, nil))
				ctx := context.WithValue(context.Background(), types.CtxLogger, logger)
				cmd.SetContext(ctx)
				cmd.SetOut(&bytes.Buffer{})
				cmd.SetErr(&bytes.Buffer{})
			},
			wantErr:     errdefs.ErrConnectContainerd,
			expectError: true,
		},
		{
			name: "non-root user is rejected",
			setup: func(t *testing.T, cmd *cobra.Command) {
				restore := kukshared.SetGeteuidForTesting(func() int { return 1000 })
				t.Cleanup(restore)
				logger := slog.New(slog.NewTextHandler(io.Discard, nil))
				ctx := context.WithValue(context.Background(), types.CtxLogger, logger)
				cmd.SetContext(ctx)
				cmd.SetOut(&bytes.Buffer{})
				cmd.SetErr(&bytes.Buffer{})
			},
			wantErr:     errdefs.ErrMustRunAsRoot,
			expectError: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := &cobra.Command{Use: "init"}
			cmd.SetOut(&bytes.Buffer{})
			cmd.SetErr(&bytes.Buffer{})
			tc.setup(t, cmd)

			err := RunInit(cmd)
			if tc.expectError && err == nil {
				t.Fatalf("expected error, got nil")
			}
			if !tc.expectError && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("expected error %v, got %v", tc.wantErr, err)
			}
		})
	}
}

// TestApplyServerConfigurationEnvOverridesConfig is the init-side mirror of
// the kukeond test of the same name (cmd/kukeond/kukeond_test.go). It locks
// the precedence rule --flag > env > ServerConfiguration > default for the
// init-specific knobs (KUKE_INIT_KUKEOND_IMAGE) and the admin-common knobs
// (KUKEON_RUN_PATH, KUKEON_LOG_LEVEL) so a future change to
// applyServerConfiguration in init.go — or to the shared
// ApplyServerConfigurationCommonFields helper it now delegates to (issue
// #284) — cannot regress the env branch while the kukeond sibling test
// stays green.
//
// Issue #399 regression guard: the env bindings are wired exclusively via
// the production code path — kuke.LoadConfig() for the shared KUKEON_*
// keys and NewInitCmd() (which calls init's bindEnvVars()) for the
// KUKE_INIT_* keys. Removing either call from production drops the
// env binding for the corresponding key, this test fails, and the
// silent-env-drop bug is caught before it ships.
func TestApplyServerConfigurationEnvOverridesConfig(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.Reset()

	// Set env before kuke.LoadConfig so the BindEnv'd lookup returns the
	// env value and loadConfig's empty-default seeding (viper.Set of
	// DefaultRunPath when KUKEON_RUN_PATH reads empty) does not stamp
	// the runtime default on top of the env binding.
	t.Setenv(config.KUKE_INIT_KUKEOND_IMAGE.EnvVar(), "ghcr.io/eminwux/kukeon:from-env")
	t.Setenv(config.KUKEON_ROOT_RUN_PATH.EnvVar(), "/opt/kukeon-from-env")

	if err := kuke.LoadConfig(); err != nil {
		t.Fatalf("kuke.LoadConfig: %v", err)
	}
	cmd := initpkg.NewInitCmd()
	if cmd == nil {
		t.Fatal("NewInitCmd() returned nil")
	}

	spec := v1beta1.ServerConfigurationSpec{
		KukeondImage: "ghcr.io/eminwux/kukeon:from-config",
		RunPath:      "/opt/kukeon-from-config",
		LogLevel:     "warn",
	}
	// Mirror the production order: runInit calls the shared loader (which
	// applies the admin-common fields via ApplyServerConfigurationCommonFields),
	// then init's own applyServerConfiguration handles the init-specific
	// kukeondImage. We invoke both directly here so the test isolates the
	// precedence rule from the YAML I/O path.
	kukshared.ApplyServerConfigurationCommonFields(cmd, spec)
	ApplyServerConfiguration(cmd, spec)

	if got := viper.GetString(config.KUKE_INIT_KUKEOND_IMAGE.ViperKey); got != "ghcr.io/eminwux/kukeon:from-env" {
		t.Errorf("KukeondImage env override lost: got %q, want %q", got, "ghcr.io/eminwux/kukeon:from-env")
	}
	if got := viper.GetString(config.KUKEON_ROOT_RUN_PATH.ViperKey); got != "/opt/kukeon-from-env" {
		t.Errorf("RunPath env override lost: got %q, want %q", got, "/opt/kukeon-from-env")
	}
	// Field with no env var set still picks up the ServerConfiguration value —
	// the env check is per-field, not all-or-nothing.
	if got := viper.GetString(config.KUKEON_ROOT_LOG_LEVEL.ViperKey); got != "warn" {
		t.Errorf("LogLevel: got %q, want %q", got, "warn")
	}
}

func TestResolveKukeondImage(t *testing.T) {
	origVersion := buildinfo.Version()
	origRepo := config.KukeondImageRepo
	t.Cleanup(func() {
		buildinfo.SetVersion(origVersion)
		config.KukeondImageRepo = origRepo
		viper.Reset()
	})

	testCases := []struct {
		name     string
		version  string
		repo     string
		override string
		want     string
	}{
		{
			name:    "release-tag",
			version: "v1.2.3",
			repo:    "ghcr.io/eminwux/kukeon",
			want:    "ghcr.io/eminwux/kukeon:v1.2.3",
		},
		{
			name:    "edge-version-uses-sha-tag",
			version: "v1.2.3-4-gabcdef0",
			repo:    "ghcr.io/eminwux/kukeon",
			want:    "ghcr.io/eminwux/kukeon:sha-abcdef0",
		},
		{
			name:    "dirty-edge-version-keeps-raw-tag",
			version: "v1.2.3-4-gabcdef0-dirty",
			repo:    "ghcr.io/eminwux/kukeon",
			want:    "ghcr.io/eminwux/kukeon:v1.2.3-4-gabcdef0-dirty",
		},
		{
			name:    "dev-version-falls-back-to-latest",
			version: "0.1.0",
			repo:    "ghcr.io/eminwux/kukeon",
			want:    "ghcr.io/eminwux/kukeon:latest",
		},
		{
			name:    "fork-repo-injected-via-ldflags",
			version: "v2.0.0",
			repo:    "ghcr.io/forked-org/kukeon",
			want:    "ghcr.io/forked-org/kukeon:v2.0.0",
		},
		{
			name:     "flag-override-wins",
			version:  "v1.2.3",
			repo:     "ghcr.io/eminwux/kukeon",
			override: "my.registry/custom/kukeond:dev",
			want:     "my.registry/custom/kukeond:dev",
		},
		{
			name: "empty-repo-falls-back-to-default",
			// empty string in repo should revert to compiled-in default
			version: "v1.0.0",
			repo:    "",
			want:    "ghcr.io/eminwux/kukeon:v1.0.0",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			viper.Reset()
			buildinfo.SetVersion(tc.version)
			config.KukeondImageRepo = tc.repo
			if tc.override != "" {
				viper.Set(config.KUKE_INIT_KUKEOND_IMAGE.ViperKey, tc.override)
			}
			if got := ResolveKukeondImage(); got != tc.want {
				t.Fatalf("ResolveKukeondImage() = %q, want %q", got, tc.want)
			}
		})
	}
}

func newOutputCommand() (*cobra.Command, *bytes.Buffer) {
	cmd := &cobra.Command{Use: "test"}
	buf := &bytes.Buffer{}
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	return cmd, buf
}

// TestSkipLiveCellState_PreservesLiveSocketUnderInitSweep builds a RunPath
// resembling the real `/opt/kukeon` layout — a per-container kuketty tty
// directory holding a live attach socket at 0o660, a rendered container.json,
// an unrelated container.json outside any container directory, and a swept
// cell metadata file — then drives the
// init ownership sweep through skipLiveCellState (the predicate
// applyKukeonOwnership wires into sysuser.ChownTreeAndChmodSkip). It asserts
// the live socket and the rendered metadata file keep their modes while the
// daemon metadata file is swept to the file mode, the regression guard for
// issue #1207. uid/gid stay the current process so the test runs unprivileged
// in CI (the production sweep targets root:kukeon).
func TestSkipLiveCellState_PreservesLiveSocketUnderInitSweep(t *testing.T) {
	runPath := t.TempDir()
	// data/<realm>/<space>/<stack>/<cell>/<container>/{tty/terminals/main/,container.json}
	containerDir := filepath.Join(
		runPath, consts.KukeonMetadataSubdir,
		"default.kukeon.io", "kukeon", "kukeon", "kukeond", "kukeond",
	)
	ttyDir := filepath.Join(containerDir, consts.KukeonContainerTTYDir)
	if err := os.MkdirAll(ttyDir, 0o2750); err != nil {
		t.Fatalf("mkdir tty dir: %v", err)
	}
	terminalDir := filepath.Join(ttyDir, consts.KukeonContainerTerminalsDir, consts.KukeonContainerMainTerminal)
	if err := os.MkdirAll(terminalDir, 0o2750); err != nil {
		t.Fatalf("mkdir terminal dir: %v", err)
	}
	socket := filepath.Join(terminalDir, consts.KukeonContainerSocketFile)
	if err := os.WriteFile(socket, []byte("x"), 0o660); err != nil {
		t.Fatalf("write socket: %v", err)
	}
	// os.WriteFile honors the umask; chmod explicitly so the live socket is a
	// genuine 0o660 (group-writable) before the sweep, matching how the daemon
	// binds it.
	if err := os.Chmod(socket, 0o660); err != nil {
		t.Fatalf("chmod socket: %v", err)
	}
	renderedMeta := filepath.Join(containerDir, ctr.AttachableMetadataFile)
	if err := os.WriteFile(renderedMeta, []byte("{}"), 0o600); err != nil {
		t.Fatalf("write rendered metadata: %v", err)
	}
	// A file named container.json with no tty/ sibling is not kuketty's input
	// and must be swept (issue #1721).
	cellDir := filepath.Dir(containerDir)
	unrelated := filepath.Join(filepath.Dir(cellDir), ctr.AttachableMetadataFile)
	if err := os.WriteFile(unrelated, []byte("{}"), 0o600); err != nil {
		t.Fatalf("write unrelated container.json: %v", err)
	}
	// A daemon metadata file the sweep SHOULD touch (cell metadata.json).
	cellMeta := filepath.Join(cellDir, consts.KukeonMetadataFile)
	if err := os.WriteFile(cellMeta, []byte("{}"), 0o600); err != nil {
		t.Fatalf("write cell metadata: %v", err)
	}

	const (
		dirMode  = os.ModeSetgid | os.FileMode(0o750)
		fileMode = os.FileMode(0o640)
	)
	uid, gid := os.Getuid(), os.Getgid()
	if err := sysuser.ChownTreeAndChmodSkip(
		runPath, uid, gid, dirMode, fileMode, skipLiveCellState,
	); err != nil {
		t.Fatalf("sweep: %v", err)
	}

	// Live socket: untouched (still group-writable, attach stays reachable).
	if info, err := os.Stat(socket); err != nil {
		t.Fatalf("stat socket: %v", err)
	} else if got := info.Mode().Perm(); got != 0o660 {
		t.Errorf("live socket mode: got %#o want 0o660 (untouched by sweep)", got)
	}
	// Rendered per-container metadata: untouched.
	if info, err := os.Stat(renderedMeta); err != nil {
		t.Fatalf("stat rendered metadata: %v", err)
	} else if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("rendered metadata mode: got %#o want 0o600 (untouched by sweep)", got)
	}
	// tty directory itself: pruned, keeps its provisioned mode.
	if info, err := os.Stat(ttyDir); err != nil {
		t.Fatalf("stat tty dir: %v", err)
	} else if got := info.Mode().Perm(); got != 0o750 {
		t.Errorf("tty dir mode: got %#o want 0o750 (untouched by sweep)", got)
	}
	// Unrelated container.json: swept to the file mode.
	if info, err := os.Stat(unrelated); err != nil {
		t.Fatalf("stat unrelated container.json: %v", err)
	} else if got := info.Mode().Perm(); got != 0o640 {
		t.Errorf("unrelated container.json mode: got %#o want 0o640 (swept)", got)
	}
	// Daemon cell metadata: swept to the file mode.
	if info, err := os.Stat(cellMeta); err != nil {
		t.Fatalf("stat cell metadata: %v", err)
	} else if got := info.Mode().Perm(); got != 0o640 {
		t.Errorf("cell metadata mode: got %#o want 0o640 (swept)", got)
	}
}

// TestInitSweepSkip_PreservesVolumeStorage builds a RunPath holding volume
// storage at every scope depth — a volumes/ dir at 0o755, a volume dir at
// setgid 0o770, and workload files at 0o600/0o644 inside it — then drives the
// init ownership sweep through initSweepSkip (the predicate
// applyKukeonOwnership wires into sysuser.ChownTreeAndChmodSkip). It asserts
// volume storage keeps its modes, contents, and owner while scope metadata is
// still swept, the regression guard for issue #1415. When run as root the
// volume dir and files are first handed to a non-root uid, mirroring
// volumePostCreateChown + a workload writing under its own uid, and the owner
// is asserted to survive; unprivileged runs check modes and contents only.
func TestInitSweepSkip_PreservesVolumeStorage(t *testing.T) {
	runPath := t.TempDir()
	dataRoot := filepath.Join(runPath, consts.KukeonMetadataSubdir)
	stackDir := filepath.Join(dataRoot, "default", "default", "default")
	scopes := []string{
		filepath.Join(dataRoot, "default"),
		filepath.Join(dataRoot, "default", "default"),
		stackDir,
	}

	const workloadUID = 1000
	asRoot := os.Geteuid() == 0

	type entry struct {
		path    string
		mode    os.FileMode
		content string
	}
	var preserved []entry
	for _, scope := range scopes {
		volumesDir := filepath.Join(scope, consts.KukeonVolumesSubdir)
		volumeDir := filepath.Join(volumesDir, "agents-claude")
		nestedDir := filepath.Join(volumeDir, "projects")
		if err := os.MkdirAll(nestedDir, 0o755); err != nil {
			t.Fatalf("mkdir volume tree: %v", err)
		}
		preserved = append(preserved,
			entry{path: volumesDir, mode: 0o755},
			entry{path: volumeDir, mode: os.ModeSetgid | 0o770},
			entry{path: nestedDir, mode: 0o700},
			entry{path: filepath.Join(volumeDir, ".credentials.json"), mode: 0o600, content: "secret"},
			entry{path: filepath.Join(volumeDir, "history.jsonl"), mode: 0o644, content: "{}\n"},
		)
	}
	for _, e := range preserved {
		if e.content == "" {
			if err := os.Chmod(e.path, e.mode); err != nil {
				t.Fatalf("chmod %s: %v", e.path, err)
			}
		} else {
			if err := os.WriteFile(e.path, []byte(e.content), e.mode); err != nil {
				t.Fatalf("write %s: %v", e.path, err)
			}
			if err := os.Chmod(e.path, e.mode); err != nil {
				t.Fatalf("chmod %s: %v", e.path, err)
			}
		}
		if asRoot && filepath.Base(e.path) != consts.KukeonVolumesSubdir {
			if err := os.Lchown(e.path, workloadUID, -1); err != nil {
				t.Fatalf("chown %s: %v", e.path, err)
			}
		}
	}
	// A daemon metadata file the sweep SHOULD touch (stack metadata.json).
	stackMeta := filepath.Join(stackDir, consts.KukeonMetadataFile)
	if err := os.WriteFile(stackMeta, []byte("{}"), 0o600); err != nil {
		t.Fatalf("write stack metadata: %v", err)
	}

	const (
		dirMode  = os.ModeSetgid | os.FileMode(0o750)
		fileMode = os.FileMode(0o640)
	)
	uid, gid := os.Getuid(), os.Getgid()
	if err := sysuser.ChownTreeAndChmodSkip(
		runPath, uid, gid, dirMode, fileMode, initSweepSkip(runPath),
	); err != nil {
		t.Fatalf("sweep: %v", err)
	}

	for _, e := range preserved {
		info, err := os.Lstat(e.path)
		if err != nil {
			t.Fatalf("stat %s: %v", e.path, err)
		}
		got := info.Mode() & (os.ModePerm | os.ModeSetgid)
		want := e.mode & (os.ModePerm | os.ModeSetgid)
		if got != want {
			t.Errorf("%s mode: got %#o want %#o (untouched by sweep)", e.path, got, want)
		}
		if e.content != "" {
			data, readErr := os.ReadFile(e.path)
			if readErr != nil {
				t.Fatalf("read %s: %v", e.path, readErr)
			}
			if string(data) != e.content {
				t.Errorf("%s content: got %q want %q", e.path, data, e.content)
			}
		}
		if asRoot && filepath.Base(e.path) != consts.KukeonVolumesSubdir {
			if owner := ownerUID(t, info); owner != workloadUID {
				t.Errorf("%s owner: got uid %d want %d (untouched by sweep)", e.path, owner, workloadUID)
			}
		}
	}
	// Scope metadata outside volumes/: still swept to the file mode.
	if info, err := os.Stat(stackMeta); err != nil {
		t.Fatalf("stat stack metadata: %v", err)
	} else if got := info.Mode().Perm(); got != 0o640 {
		t.Errorf("stack metadata mode: got %#o want 0o640 (swept)", got)
	}
}

// TestInitSweepSkip_SweepsNonScopeVolumesDir pins the structural match: a
// directory named "volumes" outside a realm/space/stack scope position (here a
// RunPath sibling of the metadata tree, and one nested inside a cell) is not
// volume storage and is still swept.
func TestInitSweepSkip_SweepsNonScopeVolumesDir(t *testing.T) {
	runPath := t.TempDir()
	outside := filepath.Join(runPath, consts.KukeonVolumesSubdir)
	inCell := filepath.Join(
		runPath, consts.KukeonMetadataSubdir,
		"default", "default", "default", "cell", consts.KukeonVolumesSubdir,
	)
	for _, dir := range []string{outside, inCell} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatalf("chmod %s: %v", dir, err)
		}
	}

	dirMode := os.ModeSetgid | os.FileMode(0o750)
	if err := sysuser.ChownTreeAndChmodSkip(
		runPath, os.Getuid(), os.Getgid(), dirMode, 0o640, initSweepSkip(runPath),
	); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	for _, dir := range []string{outside, inCell} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("stat %s: %v", dir, err)
		}
		if got := info.Mode().Perm(); got != 0o750 {
			t.Errorf("%s mode: got %#o want 0o750 (swept)", dir, got)
		}
	}
}

// TestInitSweepSkip_PreservesRootOnlyResourceDirs is the regression guard for
// issue #1416: the per-scope secrets/ (realm..cell) and volume-meta/
// (realm..stack) dirs ship root-only 0o700 with 0o600 files, and the init
// sweep must not widen them to kukeon-group-readable 2750/0640. Scope
// metadata next to them is still swept, and a secrets/ dir outside a scope
// position (a RunPath sibling of the metadata tree) is still swept.
func TestInitSweepSkip_PreservesRootOnlyResourceDirs(t *testing.T) {
	runPath := t.TempDir()
	dataRoot := filepath.Join(runPath, consts.KukeonMetadataSubdir)
	realm := filepath.Join(dataRoot, "default")
	space := filepath.Join(realm, "default")
	stack := filepath.Join(space, "default")
	cell := filepath.Join(stack, "cell")

	var dirs []string
	for _, scope := range []string{realm, space, stack, cell} {
		dirs = append(dirs, filepath.Join(scope, consts.KukeonSecretsSubdir))
	}
	for _, scope := range []string{realm, space, stack} {
		dirs = append(dirs, filepath.Join(scope, consts.KukeonVolumeMetaSubdir))
	}

	type entry struct {
		path string
		mode os.FileMode
	}
	var preserved []entry
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatalf("chmod %s: %v", dir, err)
		}
		file := filepath.Join(dir, "item")
		if err := os.WriteFile(file, []byte("root-only"), 0o600); err != nil {
			t.Fatalf("write %s: %v", file, err)
		}
		preserved = append(preserved, entry{path: dir, mode: 0o700}, entry{path: file, mode: 0o600})
	}

	cellMeta := filepath.Join(cell, consts.KukeonMetadataFile)
	if err := os.WriteFile(cellMeta, []byte("{}"), 0o600); err != nil {
		t.Fatalf("write cell metadata: %v", err)
	}
	outside := filepath.Join(runPath, consts.KukeonSecretsSubdir)
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", outside, err)
	}
	// A container named secrets: its dir sits beside the cell's _secrets/
	// and is swept like any other container dir (issue #1720: the prefix
	// keeps the two apart).
	containerDir := filepath.Join(cell, "secrets")
	if err := os.MkdirAll(containerDir, 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", containerDir, err)
	}

	dirMode := os.ModeSetgid | os.FileMode(0o750)
	if err := sysuser.ChownTreeAndChmodSkip(
		runPath, os.Getuid(), os.Getgid(), dirMode, 0o640, initSweepSkip(runPath),
	); err != nil {
		t.Fatalf("sweep: %v", err)
	}

	for _, e := range preserved {
		info, err := os.Lstat(e.path)
		if err != nil {
			t.Fatalf("stat %s: %v", e.path, err)
		}
		if got := info.Mode() & (os.ModePerm | os.ModeSetgid); got != e.mode {
			t.Errorf("%s mode: got %#o want %#o (untouched by sweep)", e.path, got, e.mode)
		}
	}
	if info, err := os.Stat(cellMeta); err != nil {
		t.Fatalf("stat cell metadata: %v", err)
	} else if got := info.Mode().Perm(); got != 0o640 {
		t.Errorf("cell metadata mode: got %#o want 0o640 (swept)", got)
	}
	if info, err := os.Stat(outside); err != nil {
		t.Fatalf("stat %s: %v", outside, err)
	} else if got := info.Mode().Perm(); got != 0o750 {
		t.Errorf("%s mode: got %#o want 0o750 (swept, not a scope position)", outside, got)
	}
	if info, err := os.Stat(containerDir); err != nil {
		t.Fatalf("stat %s: %v", containerDir, err)
	} else if got := info.Mode().Perm(); got != 0o750 {
		t.Errorf("%s mode: got %#o want 0o750 (swept, a container dir)", containerDir, got)
	}
}

// TestSweepRunPath_CellEtcFilesStayReadable is the regression guard for issue
// #1976: each cell's rendered _etc-hostname, _etc-hosts and _etc-resolv.conf
// are bind-mounted as the cell's /etc files, so the init sweep must leave them
// 0644, readable by the cell's non-root users. One cell's files are as the
// runner renders them, the other's as a sweep from before the fix left them
// (0640), and both end 0644. The cell's metadata beside them is still swept,
// and the same names deeper in the tree (inside a container dir) are swept
// like any other file.
func TestSweepRunPath_CellEtcFilesStayReadable(t *testing.T) {
	runPath := t.TempDir()
	stack := filepath.Join(runPath, consts.KukeonMetadataSubdir, "default", "default", "default")
	names := []string{
		consts.KukeonCellEtcHostnameFile,
		consts.KukeonCellEtcHostsFile,
		consts.KukeonCellEtcResolvConfFile,
	}

	var etcFiles []string
	for cell, mode := range map[string]os.FileMode{"fresh": 0o644, "swept": 0o640} {
		dir := filepath.Join(stack, cell)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		for _, name := range names {
			file := filepath.Join(dir, name)
			if err := os.WriteFile(file, []byte("rendered\n"), mode); err != nil {
				t.Fatalf("write %s: %v", file, err)
			}
			if err := os.Chmod(file, mode); err != nil {
				t.Fatalf("chmod %s: %v", file, err)
			}
			etcFiles = append(etcFiles, file)
		}
	}
	cellMeta := filepath.Join(stack, "fresh", consts.KukeonMetadataFile)
	if err := os.WriteFile(cellMeta, []byte("{}"), 0o644); err != nil {
		t.Fatalf("write cell metadata: %v", err)
	}
	containerDir := filepath.Join(stack, "fresh", "shell")
	if err := os.MkdirAll(containerDir, 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", containerDir, err)
	}
	deeper := filepath.Join(containerDir, consts.KukeonCellEtcHostsFile)
	if err := os.WriteFile(deeper, []byte("not the cell's\n"), 0o644); err != nil {
		t.Fatalf("write %s: %v", deeper, err)
	}

	if err := sweepRunPath(runPath, os.Getuid(), os.Getgid()); err != nil {
		t.Fatalf("sweep: %v", err)
	}

	for _, file := range etcFiles {
		info, err := os.Lstat(file)
		if err != nil {
			t.Fatalf("stat %s: %v", file, err)
		}
		if got := info.Mode().Perm(); got != 0o644 {
			t.Errorf("%s mode: got %#o want 0o644 (readable in the cell)", file, got)
		}
	}
	for _, file := range []string{cellMeta, deeper} {
		info, err := os.Lstat(file)
		if err != nil {
			t.Fatalf("stat %s: %v", file, err)
		}
		if got := info.Mode().Perm(); got != 0o640 {
			t.Errorf("%s mode: got %#o want 0o640 (swept)", file, got)
		}
	}
}

func ownerUID(t *testing.T, info os.FileInfo) int {
	t.Helper()
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("no syscall.Stat_t for %s", info.Name())
	}
	return int(st.Uid)
}

// TestRunInit_MissingIptablesFailsBeforeWritingState pins the iptables
// preflight: on a host without iptables, init returns ErrIptablesNotFound
// naming the package to install, and leaves the run path empty — no
// instance marker, no realm metadata, nothing a retry would trip over.
func TestRunInit_MissingIptablesFailsBeforeWritingState(t *testing.T) {
	t.Cleanup(viper.Reset)
	restoreEuid := kukshared.SetGeteuidForTesting(func() int { return 0 })
	t.Cleanup(restoreEuid)
	var looked []string
	restoreLookPath := initpkg.SetLookPathForTesting(func(file string) (string, error) {
		looked = append(looked, file)
		return "", errors.New("executable file not found in $PATH")
	})
	t.Cleanup(restoreLookPath)

	// A real socket file so the containerd preflight passes.
	sockDir := t.TempDir()
	listener, err := net.Listen("unix", filepath.Join(sockDir, "c.sock"))
	if err != nil {
		t.Fatalf("listen on fake containerd socket: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	runPath := t.TempDir()
	tmp := t.TempDir()
	viper.Set(config.KUKEON_ROOT_RUN_PATH.ViperKey, runPath)
	viper.Set(config.KUKEON_ROOT_CONTAINERD_SOCKET.ViperKey, filepath.Join(sockDir, "c.sock"))
	viper.Set(config.KUKEOND_CONFIGURATION.ViperKey, filepath.Join(tmp, "missing.yaml"))
	viper.Set(config.KUKEON_ROOT_NAMESPACE_SUFFIX.ViperKey, config.KUKEON_ROOT_NAMESPACE_SUFFIX.Default)
	viper.Set(config.KUKEON_ROOT_CGROUP_ROOT.ViperKey, config.KUKEON_ROOT_CGROUP_ROOT.Default)

	cmd := &cobra.Command{Use: "init"}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cmd.SetContext(context.WithValue(context.Background(), types.CtxLogger, logger))
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})

	err = RunInit(cmd)
	if !errors.Is(err, errdefs.ErrIptablesNotFound) {
		t.Fatalf("RunInit error = %v, want ErrIptablesNotFound", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "install the iptables package") ||
		!strings.Contains(msg, "iptables-nft") {
		t.Errorf("error %q does not say how to install iptables", msg)
	}
	if len(looked) != 1 || looked[0] != "iptables" {
		t.Errorf("looked up %v, want [iptables]", looked)
	}
	entries, err := os.ReadDir(runPath)
	if err != nil {
		t.Fatalf("read run path: %v", err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("run path has %v after the iptables preflight failed, want it empty", names)
	}
}

// TestInitSweepSkip_LeavesHostVolumeFolder: the init sweep walks the run path
// only, and a host login identity (issue #1877) keeps nothing there but its
// manifest, which the sweep prunes with _volume-meta/. The host folder keeps
// its owner and mode.
func TestInitSweepSkip_LeavesHostVolumeFolder(t *testing.T) {
	runPath := t.TempDir()
	meta := filepath.Join(runPath, consts.KukeonMetadataSubdir, "default", consts.KukeonVolumeMetaSubdir)
	if err := os.MkdirAll(meta, 0o700); err != nil {
		t.Fatal(err)
	}
	hostDir := filepath.Join(t.TempDir(), ".claude")
	if err := os.Mkdir(hostDir, 0o700); err != nil {
		t.Fatal(err)
	}
	login := filepath.Join(hostDir, ".credentials.json")
	if err := os.WriteFile(login, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(meta, "host-claude.json")
	manifest := `{"reclaimPolicy":"Retain","connector":"claude","method":"manual","hostPath":"` + hostDir + `","hostUID":1000}`
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := sysuser.ChownTreeAndChmodSkip(
		runPath, os.Getuid(), os.Getgid(), os.ModeSetgid|0o750, 0o640, initSweepSkip(runPath),
	); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	for path, want := range map[string]os.FileMode{hostDir: 0o700, login: 0o600, manifestPath: 0o600} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		if got := info.Mode() & (os.ModePerm | os.ModeSetgid); got != want {
			t.Errorf("%s mode = %#o, want %#o (untouched)", path, got, want)
		}
	}
}
