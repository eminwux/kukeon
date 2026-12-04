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

package config

import (
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/spf13/viper"
)

// serverDNSViperKey holds the `dns` block of the loaded ServerConfiguration
// (issue #1249). It has no flag or env var: the block is a set of lists, so
// the YAML is its only source.
const serverDNSViperKey = "kukeond.dns"

// SetServerDNS records the `dns` block of the loaded ServerConfiguration so
// the paths that build a controller.Options read it back with ServerDNS.
// Called by `kukeond` and by kuke's server-configuration loader.
func SetServerDNS(dns *v1beta1.ServerDNSSpec) {
	viper.Set(serverDNSViperKey, dns)
}

// ServerDNS returns the `dns` block SetServerDNS recorded, or nil.
func ServerDNS() *v1beta1.ServerDNSSpec {
	dns, _ := viper.Get(serverDNSViperKey).(*v1beta1.ServerDNSSpec)
	return dns
}
