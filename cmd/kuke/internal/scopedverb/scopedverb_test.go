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

package scopedverb_test

import (
	"testing"

	"github.com/eminwux/kukeon/cmd/config"
	"github.com/eminwux/kukeon/cmd/kuke/internal/scopedverb"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func TestParseCascadeFlag(t *testing.T) {
	tests := []struct {
		name      string
		setupFlag func(*cobra.Command)
		wantValue bool
	}{
		{
			name: "cascade flag set to true",
			setupFlag: func(cmd *cobra.Command) {
				cmd.Flags().Bool("cascade", false, "Cascade flag")
				cmd.Flags().Set("cascade", "true")
			},
			wantValue: true,
		},
		{
			name: "cascade flag set to false",
			setupFlag: func(cmd *cobra.Command) {
				cmd.Flags().Bool("cascade", false, "Cascade flag")
				cmd.Flags().Set("cascade", "false")
			},
			wantValue: false,
		},
		{
			name: "cascade flag not set",
			setupFlag: func(cmd *cobra.Command) {
				cmd.Flags().Bool("cascade", false, "Cascade flag")
			},
			wantValue: false,
		},
		{
			name: "cascade flag with default true",
			setupFlag: func(cmd *cobra.Command) {
				cmd.Flags().Bool("cascade", true, "Cascade flag")
			},
			wantValue: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := &cobra.Command{Use: "test"}
			if tt.setupFlag != nil {
				tt.setupFlag(cmd)
			}

			got := scopedverb.ParseCascadeFlag(cmd)
			if got != tt.wantValue {
				t.Errorf("expected cascade flag %v, got %v", tt.wantValue, got)
			}
		})
	}
}

func TestParseForceFlag(t *testing.T) {
	tests := []struct {
		name      string
		setupFlag func(*cobra.Command)
		wantValue bool
	}{
		{
			name: "force flag set to true",
			setupFlag: func(cmd *cobra.Command) {
				cmd.Flags().Bool("force", false, "Force flag")
				cmd.Flags().Set("force", "true")
			},
			wantValue: true,
		},
		{
			name: "force flag set to false",
			setupFlag: func(cmd *cobra.Command) {
				cmd.Flags().Bool("force", false, "Force flag")
				cmd.Flags().Set("force", "false")
			},
			wantValue: false,
		},
		{
			name: "force flag not set",
			setupFlag: func(cmd *cobra.Command) {
				cmd.Flags().Bool("force", false, "Force flag")
			},
			wantValue: false,
		},
		{
			name: "force flag with default true",
			setupFlag: func(cmd *cobra.Command) {
				cmd.Flags().Bool("force", true, "Force flag")
			},
			wantValue: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := &cobra.Command{Use: "test"}
			if tt.setupFlag != nil {
				tt.setupFlag(cmd)
			}

			got := scopedverb.ParseForceFlag(cmd)
			if got != tt.wantValue {
				t.Errorf("expected force flag %v, got %v", tt.wantValue, got)
			}
		})
	}
}

func TestCascadeFromViper(t *testing.T) {
	t.Cleanup(viper.Reset)

	tests := []struct {
		name       string
		viperValue interface{}
		wantValue  bool
	}{
		{
			name:       "viper value set to true",
			viperValue: true,
			wantValue:  true,
		},
		{
			name:       "viper value set to false",
			viperValue: false,
			wantValue:  false,
		},
		{
			name:       "viper value not set",
			viperValue: nil,
			wantValue:  false,
		},
		{
			name:       "viper value set to string true",
			viperValue: "true",
			wantValue:  true, // GetBool returns true for string "true"
		},
	}

	verbs := []struct {
		name string
		verb scopedverb.Verb
		key  string
	}{
		{name: "delete", verb: scopedverb.Delete, key: config.KUKE_DELETE_CASCADE.ViperKey},
		{name: "purge", verb: scopedverb.Purge, key: config.KUKE_PURGE_CASCADE.ViperKey},
	}
	for _, v := range verbs {
		for _, tt := range tests {
			t.Run(v.name+"/"+tt.name, func(t *testing.T) {
				viper.Reset()
				if tt.viperValue != nil {
					viper.Set(v.key, tt.viperValue)
				}

				got := v.verb.CascadeFromViper()
				if got != tt.wantValue {
					t.Errorf("expected cascade from viper %v, got %v", tt.wantValue, got)
				}
			})
		}
	}
}

func TestForceFromViper(t *testing.T) {
	t.Cleanup(viper.Reset)

	tests := []struct {
		name       string
		viperValue interface{}
		wantValue  bool
	}{
		{
			name:       "viper value set to true",
			viperValue: true,
			wantValue:  true,
		},
		{
			name:       "viper value set to false",
			viperValue: false,
			wantValue:  false,
		},
		{
			name:       "viper value not set",
			viperValue: nil,
			wantValue:  false,
		},
		{
			name:       "viper value set to string true",
			viperValue: "true",
			wantValue:  true, // GetBool returns true for string "true"
		},
	}

	verbs := []struct {
		name string
		verb scopedverb.Verb
		key  string
	}{
		{name: "delete", verb: scopedverb.Delete, key: config.KUKE_DELETE_FORCE.ViperKey},
		{name: "purge", verb: scopedverb.Purge, key: config.KUKE_PURGE_FORCE.ViperKey},
	}
	for _, v := range verbs {
		for _, tt := range tests {
			t.Run(v.name+"/"+tt.name, func(t *testing.T) {
				viper.Reset()
				if tt.viperValue != nil {
					viper.Set(v.key, tt.viperValue)
				}

				got := v.verb.ForceFromViper()
				if got != tt.wantValue {
					t.Errorf("expected force from viper %v, got %v", tt.wantValue, got)
				}
			})
		}
	}
}
