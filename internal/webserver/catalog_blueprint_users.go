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

package webserver

import (
	"context"
	"fmt"
	"net/http"

	"github.com/eminwux/kukeon/pkg/api/kukeonv1"
	v1beta1 "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
)

// configBlueprintView is a stored CellConfig with only its Blueprint
// reference: what the Blueprints page needs to tell which Configs use a
// Blueprint (issue #1733). The Config list is metadata-only, so the page
// cannot read the reference from it; values and slot fills stay out.
type configBlueprintView struct {
	APIVersion v1beta1.Version            `json:"apiVersion"`
	Kind       v1beta1.Kind               `json:"kind"`
	Metadata   v1beta1.CellConfigMetadata `json:"metadata"`
	Spec       configBlueprintSpec        `json:"spec"`
}

type configBlueprintSpec struct {
	Blueprint v1beta1.CellConfigBlueprintRef `json:"blueprint"`
}

func registerConfigBlueprintRoutes(mux *http.ServeMux, dial Dial) {
	mux.HandleFunc("GET /api/catalog/config-blueprints", resourceRoute(dial, listConfigBlueprints))
}

// listConfigBlueprints reads every stored Config's Blueprint reference. A
// Config deleted between the list and its read is left out.
func listConfigBlueprints(ctx context.Context, c kukeonv1.Client, _ *http.Request) (any, error) {
	listed, err := c.ListConfigs(ctx, "", "", "")
	if err != nil {
		return nil, err
	}
	out := make([]configBlueprintView, 0, len(listed))
	for _, config := range listed {
		got, getErr := c.GetConfig(ctx, v1beta1.CellConfigDoc{Metadata: config.Metadata})
		if getErr != nil {
			return nil, fmt.Errorf("read config %s: %w", config.Metadata.Name, getErr)
		}
		if !got.MetadataExists {
			continue
		}
		out = append(out, configBlueprintView{
			APIVersion: v1beta1.APIVersionV1Beta1, Kind: v1beta1.KindCellConfig,
			Metadata: config.Metadata, Spec: configBlueprintSpec{Blueprint: got.Config.Spec.Blueprint},
		})
	}
	return out, nil
}
