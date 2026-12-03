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

const (
	// ParamCleanSkills is the blueprint parameter `kuke team` declares on every
	// model harness (issue #1876). The role installer reads it from the cell
	// environment: true deletes every kuke-* skill in the login folder before
	// installing the role's own; false keeps other roles' kuke-* skills. A cell
	// may set it with --param even though no harness mode declares it.
	ParamCleanSkills = "CLEAN_SKILLS"
	// CleanSkillsOn and CleanSkillsOff are the two values ParamCleanSkills
	// accepts.
	CleanSkillsOn  = "true"
	CleanSkillsOff = "false"
	// CleanSkillsDefault is the value kukeond derives when nothing sets
	// ParamCleanSkills, or sets it empty.
	CleanSkillsDefault = CleanSkillsOn
	// CleanSkillsHostDefault is the value kukeond derives for a cell on a
	// host login identity (issue #1877): the login folder is shared with the
	// user and other roles, so their kuke-* skills stay.
	CleanSkillsHostDefault = CleanSkillsOff
)

// ValidCleanSkills reports whether value is one ParamCleanSkills accepts. An
// empty value is not valid here; callers treat it as unset.
func ValidCleanSkills(value string) bool {
	return value == CleanSkillsOn || value == CleanSkillsOff
}
