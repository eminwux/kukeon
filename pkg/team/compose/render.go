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

package compose

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"

	"github.com/eminwux/kukeon/internal/cellblueprint"
	model "github.com/eminwux/kukeon/pkg/api/model/kuketeams"
	api "github.com/eminwux/kukeon/pkg/api/model/v1beta1"
	"github.com/eminwux/kukeon/pkg/api/version"
	"github.com/eminwux/kukeon/pkg/team/component"
	"github.com/eminwux/kukeon/pkg/team/compose/renderers"
	"github.com/eminwux/kukeon/pkg/team/config"
	"github.com/eminwux/kukeon/pkg/team/connector"
	"github.com/eminwux/kukeon/pkg/team/harness"
	"gopkg.in/yaml.v3"
)

const (
	// home is the harness user's home directory, and the root of the
	// sources list every shared blueprint declares: a Config clones each of
	// its sources there (#1910).
	home = "/home/user"
	// projectSource names the team's project among its sources, and its
	// entry in a Config's spec.sources.
	projectSource = "project"
	// roleSourceEntry names the role's own source in a Config's
	// spec.sources, whatever the team calls that source (#1910).
	roleSourceEntry = config.RoleSourceName
	workContainer   = "work"

	groupRole    = "role"
	groupHarness = "harness"
	groupImage   = "image"
	groupState   = "state"
)

// composed names the parameters whose value composition derives from the role
// and source selections; an operator's spec.parameters cannot set them.
//
//nolint:gochecknoglobals // package-level membership set, read-only.
var composed = map[string]bool{
	"IMAGE": true, "ROLE_SOURCE_DIR": true, "ROLE_PATH": true, "INITIAL_PATH": true, "PROJECT_DIR": true,
	"HARNESS_SETTINGS": true, "STATE_VOLUME": true, "STATE_VOLUME_REALM": true, "STATE_VOLUME_SPACE": true,
	"STATE_VOLUME_STACK": true, "ROLE_NAME": true, "SANDBOX": true, "APPROVAL": true, "PERMISSIONS": true,
	"COMMAND": true,
}

func checkAssets(source fs.FS, rolePath string, role *model.Role, settings model.RoleHarness, harness string) error {
	// A program role on the script harness loads no instructions and no
	// skills, so its directory may hold only role.yaml.
	var assets []string
	if harness != scriptHarness {
		assets = append([]string{path.Join(rolePath, "AGENTS.md")}, role.Spec.Skills...)
	}
	for _, name := range assets {
		if !fs.ValidPath(name) {
			return errors.New("role asset: require source-relative paths")
		}
		file := name
		if name != path.Join(rolePath, "AGENTS.md") {
			file = path.Join(name, "SKILL.md")
		}
		if _, err := fs.Stat(source, file); err != nil {
			return fmt.Errorf("missing role asset %s: %w", file, err)
		}
	}
	// Claude loads role instructions only through --add-dir, which reads the
	// role folder's CLAUDE.md; the installer no longer writes one into the
	// login folder (#1876), so a role without it would start uninstructed.
	if harness == "claude" {
		file := path.Join(rolePath, "CLAUDE.md")
		if _, err := fs.Stat(source, file); err != nil {
			return fmt.Errorf("claude harness requires role instructions %s: %w", file, err)
		}
	}
	if settings.Settings != "" {
		if !fs.ValidPath(settings.Settings) || !config.SafePath("/"+settings.Settings) {
			return errors.New("harness settings: require a safe role-relative path")
		}
		if _, err := fs.Stat(source, path.Join(rolePath, settings.Settings)); err != nil {
			return errors.New("missing selected role harness settings file")
		}
	}
	if harness == "opencode" {
		raw, readErr := fs.ReadFile(source, path.Join(rolePath, "config/opencode.json"))
		if readErr != nil || !json.Valid(raw) {
			return errors.New("opencode requires a valid role config/opencode.json")
		}
	}
	for _, mount := range role.Spec.Needs.Mounts {
		// `ssh` stays accepted so roles written before stored git credentials
		// still compose; it selects no mount.
		if mount != "ssh" && !slices.Contains(hostMounts, mount) {
			return fmt.Errorf("unsupported mount selector %q", mount)
		}
	}
	return nil
}

// The values each role-specific harness setting accepts.
//
//nolint:gochecknoglobals // package-level enumerations, read-only.
var (
	codexSandboxes  = []string{"read-only", "workspace-write", "danger-full-access"}
	codexApprovals  = []string{"untrusted", "on-failure", "on-request", "never"}
	opencodePermits = []string{"ask", "skip"}
)

func checkSettings(h string, s model.RoleHarness) error {
	if h != scriptHarness && s.Command != "" {
		return fmt.Errorf("command is a script harness setting; harness %s does not run one", h)
	}
	switch h {
	case scriptHarness:
		if strings.TrimSpace(s.Command) == "" {
			return errors.New("the script harness requires harnesses.script.command")
		}
		// kukeon substitutes ${NAME} in blueprint scalars; the cell's shell
		// expands $NAME, so the command must use that form.
		if strings.Contains(s.Command, "${") {
			return errors.New("harnesses.script.command: write $VAR, not ${VAR}; the cell's shell expands it")
		}
	case "codex":
		if s.Sandbox != "" && !slices.Contains(codexSandboxes, s.Sandbox) {
			return errors.New("unsupported Codex sandbox setting")
		}
		if s.Approval != "" && !slices.Contains(codexApprovals, s.Approval) {
			return errors.New("unsupported Codex approval setting")
		}
	case "claude":
		if s.Settings == "" {
			return errors.New("claude requires a role-relative settings path")
		}
	case "opencode":
		if s.Permissions != "" && !slices.Contains(opencodePermits, s.Permissions) {
			return errors.New("unsupported OpenCode permissions setting")
		}
	}
	return nil
}

// rendererInput is contract revision 3 for the bundled kukeon/bundled set: a
// shared blueprint, free of anything a team decides. The security posture is
// no longer an input: it is a set of optional components (issue #1911).
// Lists and mounts remain structured; scripts are opaque shell source.
type rendererInput struct {
	Name, Realm, Shell, Prompt string
	Requires                   []string
	Environment                []string
	Parameters                 []api.CellBlueprintParameter
	Components                 []api.BlueprintComponent
	Mounts                     []harness.Mount
	StatePath                  string
	SourcesRoot                string
	OnInit                     []harness.Script
}

// shellPrompt single-quotes a tty prompt for the shell. sbsh stamps the prompt
// verbatim into `export PS1=<prompt>`, so a bare "codex> " parses as a
// redirection and the wrapped bash reports a syntax error on every start.
func shellPrompt(prompt string) string {
	return "'" + strings.ReplaceAll(prompt, "'", `'\''`) + "'"
}

// render builds the shared blueprint one group of pairs uses. Everything in it
// comes from the harness definition, the component library and the posture
// components; nothing comes from a role or a team (issue #1911), so every team
// on the harness renders the same blueprint.
func render(
	h *harness.Harness, images *harness.ImageCatalog, lib []component.Component, catalog *connector.Catalog,
	realm string,
) (*api.CellBlueprintDoc, error) {
	if err := h.Validate(); err != nil {
		return nil, err
	}
	const filename = "blueprint.tmpl.yaml"
	funcs := template.FuncMap{
		"upper":      strings.ToUpper,
		"replace":    func(old, newValue, value string) string { return strings.ReplaceAll(value, old, newValue) },
		"quote":      strconv.Quote,
		"yamlIndent": yamlIndent,
	}
	tpl, err := template.New(filename).
		Funcs(funcs).
		Option("missingkey=error").
		ParseFS(renderers.Templates, harness.Renderer+"/*.tmpl.yaml")
	if err != nil {
		return nil, fmt.Errorf("bundled renderer: %w", err)
	}
	ctx, err := blueprintInputs(h, images, lib, catalog, realm)
	if err != nil {
		return nil, err
	}
	var output bytes.Buffer
	if err = tpl.ExecuteTemplate(&output, path.Base(filename), ctx); err != nil {
		return nil, fmt.Errorf("execute template %s: %w", filename, err)
	}
	var bp api.CellBlueprintDoc
	if err = decode(output.Bytes(), filename, &bp); err != nil {
		return nil, err
	}
	if version.Check(string(bp.APIVersion)) != nil || bp.Kind != api.KindCellBlueprint ||
		len(bp.Spec.Cell.Containers) == 0 {
		return nil, errors.New("template must render a v1beta1 CellBlueprint with containers")
	}
	// Catch a component/template collision here, where the message can name
	// the harness or component document, rather than at daemon apply.
	if err = cellblueprint.ValidateDeclaration(bp); err != nil {
		return nil, err
	}
	if _, err = cellblueprint.Flatten(bp, cellblueprint.FlattenOptions{All: true}); err != nil {
		return nil, err
	}
	if err = checkDestinations(bp); err != nil {
		return nil, err
	}
	digest, err := contentDigest(&bp)
	if err != nil {
		return nil, err
	}
	bp.Metadata.Labels = map[string]string{api.LabelShared: "true", api.LabelContentDigest: digest}
	return &bp, nil
}

// checkDestinations refuses a blueprint in which two declarations write the
// same environment variable. The validation view tolerates repeats (alternative
// modes legitimately repeat each other), so the cell template is checked here
// and every mode is flattened strictly with every optional component enabled:
// a collision would otherwise surface only when a cell is created in the one
// mode, or with the one connector, that collides.
func checkDestinations(bp api.CellBlueprintDoc) error {
	for _, c := range bp.Spec.Cell.Containers {
		taken := map[string]bool{}
		for _, entry := range c.Env {
			taken[envName(entry)] = true
		}
		destinations := map[string]bool{}
		for _, slot := range c.Secrets {
			if taken[slot.EnvName] {
				return fmt.Errorf(
					"secret %q: destination %s conflicts with template environment",
					slot.Name,
					slot.EnvName,
				)
			}
			if destinations[slot.EnvName] {
				return fmt.Errorf(
					"secret %q: conflicting secret environment destinations (%s)",
					slot.Name,
					slot.EnvName,
				)
			}
			destinations[slot.EnvName] = true
		}
	}
	modes := cellblueprint.Modes(bp)
	if len(modes) == 0 {
		modes = []string{""}
	}
	for _, selection := range componentSelections(bp) {
		for _, mode := range modes {
			opts := cellblueprint.FlattenOptions{Components: selection, Mode: mode}
			if _, err := cellblueprint.Flatten(bp, opts); err != nil {
				return err
			}
		}
	}
	return nil
}

// componentSelections lists the sets of optional components checkDestinations
// flattens: every ungrouped optional component, plus one member of each group.
// The members of a group are alternatives and cannot be enabled together, so
// each one is tried in turn next to the first member of every other group.
func componentSelections(bp api.CellBlueprintDoc) [][]string {
	var ungrouped []string
	groups := map[string][]string{}
	var order []string
	for _, c := range bp.Spec.Components {
		if !c.Optional {
			continue
		}
		if c.Group == "" {
			ungrouped = append(ungrouped, c.Name)
			continue
		}
		if _, seen := groups[c.Group]; !seen {
			order = append(order, c.Group)
		}
		groups[c.Group] = append(groups[c.Group], c.Name)
	}
	base := slices.Clone(ungrouped)
	for _, group := range order {
		base = append(base, groups[group][0])
	}
	out := [][]string{base}
	for _, group := range order {
		for _, member := range groups[group][1:] {
			selection := slices.Clone(ungrouped)
			for _, other := range order {
				if other == group {
					selection = append(selection, member)
				} else {
					selection = append(selection, groups[other][0])
				}
			}
			out = append(out, selection)
		}
	}
	return out
}

// contentDigest identifies what a shared blueprint renders, independent of the
// name it is stored under.
func contentDigest(bp *api.CellBlueprintDoc) (string, error) {
	raw, err := yaml.Marshal(bp.Spec)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	const digestBytes = 8
	return hex.EncodeToString(sum[:digestBytes]), nil
}

// yamlIndent serializes structural inputs, including opaque shell scripts, rather
// than constructing YAML or shell source by concatenating user-supplied values.
func yamlIndent(indent int, value any) (string, error) {
	raw, err := yaml.Marshal(value)
	if err != nil {
		return "", err
	}
	prefix := strings.Repeat(" ", indent)
	return prefix + strings.ReplaceAll(strings.TrimSuffix(string(raw), "\n"), "\n", "\n"+prefix), nil
}

var inputToken = regexp.MustCompile(`\$\{([^}]*)\}`)

var parameterName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)

func text(value string) *string { return &value }

// blueprintInputs assembles the renderer input of one shared blueprint from
// the harness definition, the component library and the posture components.
//
//nolint:gocyclo,cyclop,funlen // one linear assembly; each step feeds the next.
func blueprintInputs(
	h *harness.Harness, images *harness.ImageCatalog, lib []component.Component, catalog *connector.Catalog,
	realm string,
) (rendererInput, error) {
	name := resourceName(h.Metadata.Name)
	legacy := len(h.Spec.Modes) == 0

	// Documented harness inputs. A role fact is no longer a literal: it
	// resolves to the blueprint parameter the Config fills.
	values := map[string]string{
		"HOME": home, "ROLE_SOURCE_DIR": "${ROLE_SOURCE_DIR}", "ROLE_PATH": "${ROLE_PATH}",
		"INITIAL_PATH": "${INITIAL_PATH}", "ROLE_NAME": "${ROLE_NAME}", "SETTINGS": "${HARNESS_SETTINGS}",
		"SANDBOX": "${SANDBOX}", "APPROVAL": "${APPROVAL}", "PERMISSIONS": "${PERMISSIONS}",
	}
	shell := h.Metadata.Name == ShellHarness
	if shell {
		// No role: the shell harness reads only where it starts.
		values = map[string]string{"HOME": home, "INITIAL_PATH": "${INITIAL_PATH}"}
	}
	used := map[string]bool{}
	resolve := inputResolver(values, used)

	// Blueprint-level parameters: the image and the role inputs.
	image := api.CellBlueprintParameter{
		Name: "IMAGE", Type: api.ParameterTypeImage, Group: groupImage,
		Description: "Container image; it must provide every required capability.",
	}
	// The default is the unprivileged image; a Config enabling `root` sets
	// the root-capable one.
	if fallback, err := SelectImage(images, h.Metadata.Name, nil); err == nil {
		image.Default = text(fallback.Image)
	} else {
		image.Required = true
	}
	if shell {
		image.Description = "Container image. Any image: the shell harness requires no capability."
	}
	parameters := []api.CellBlueprintParameter{
		image,
		{
			Name: "ROLE_SOURCE_DIR", Type: api.ParameterTypePath, Required: true, Group: groupRole,
			Description: "In-cell checkout of the repository the role is read from.",
		},
		{
			Name: "ROLE_PATH", Type: api.ParameterTypePath, Required: true, Group: groupRole,
			Description: "Role directory inside the role source.",
		},
		{
			Name: "INITIAL_PATH", Type: api.ParameterTypePath, Default: text(home), Group: groupRole,
			Description: "Directory the harness starts in.",
		},
		{
			Name: "PROJECT_DIR", Type: api.ParameterTypePath, Default: text(home + "/project"), Group: groupRole,
			Description: "In-cell checkout of the project repository.",
		},
		{
			Name: "HARNESS_SETTINGS", Default: text(""), Group: groupRole,
			Description: "Harness settings file, relative to the role directory.",
		},
		{Name: "AGENT_NAME", Default: text(""), Group: groupRole, Description: "Name the agent reports as."},
	}
	environment := []string{
		"ROLE_SOURCE_DIR=${ROLE_SOURCE_DIR}", "ROLE_PATH=${ROLE_PATH}", "INITIAL_PATH=${INITIAL_PATH}",
		"PROJECT_DIR=${PROJECT_DIR}", "HARNESS_SETTINGS=${HARNESS_SETTINGS}", "AGENT_NAME=${AGENT_NAME}",
	}
	if shell {
		// Of the role inputs it keeps where the command starts and the
		// project checkout; the attachable container runs COMMAND.
		parameters = []api.CellBlueprintParameter{
			image,
			{
				Name: "INITIAL_PATH", Type: api.ParameterTypePath, Default: text(home), Group: groupRole,
				Description: "Directory the command starts in.",
			},
			{
				Name: "PROJECT_DIR", Type: api.ParameterTypePath, Default: text(home + "/project"), Group: groupRole,
				Description: "In-cell checkout of the project repository.",
			},
			{
				Name: shellCommand, Default: text(""), Group: groupHarness,
				Description: "Program the attachable container runs; empty runs the image's own command.",
			},
		}
		environment = []string{"INITIAL_PATH=${INITIAL_PATH}", "PROJECT_DIR=${PROJECT_DIR}"}
	}
	if h.Metadata.Name != scriptHarness && !shell {
		// The role installer reads it; the script harness installs no
		// skills. kukeond derives true when nothing sets it (#1876), and
		// false on a host login identity's state volume (#1877).
		parameters = append(parameters, api.CellBlueprintParameter{
			Name: config.ParamCleanSkills, Default: text(""), Group: groupRole,
			Description: "true deletes every kuke-* skill in the login folder before installing the role's; " +
				"false keeps other roles' kuke-* skills. Empty means true, or false when the login is a " +
				"host login folder.",
		})
		environment = append(environment, config.ParamCleanSkills+"=${"+config.ParamCleanSkills+"}")
	}
	if legacy {
		// A harness without modes still branches on $PROMPT in its one onInit.
		parameters = append(parameters, api.CellBlueprintParameter{
			Name: "PROMPT", Default: text(""), Group: groupHarness,
			Description: "Prompt of an unattended run; empty starts an interactive session.",
		})
		environment = append(environment, "PROMPT=${PROMPT}")
	}

	// The harness component: its own parameters, env, secrets and modes.
	comp := api.BlueprintComponent{
		Kind: api.ComponentKindHarness, Name: h.Metadata.Name, Requires: []string{h.Metadata.Name},
		Secrets: slices.Clone(h.Spec.Secrets),
	}
	if shell {
		// Any image: no capability is required of it.
		comp.Requires = nil
	}
	reserved := maps.Clone(values)
	for _, p := range parameters {
		reserved[p.Name] = ""
	}
	declare := func(list []api.CellBlueprintParameter, scope map[string]string) ([]api.CellBlueprintParameter, error) {
		out := make([]api.CellBlueprintParameter, 0, len(list))
		for _, p := range list {
			if _, taken := reserved[p.Name]; taken {
				return nil, fmt.Errorf("parameter %s conflicts with startup input", p.Name)
			}
			if p.Group == "" {
				p.Group = groupHarness
			}
			scope[p.Name] = "${" + p.Name + "}"
			out = append(out, p)
		}
		return out, nil
	}
	var err error
	if comp.Parameters, err = declare(h.Spec.Parameters, values); err != nil {
		return rendererInput{}, err
	}
	if comp.Env, err = resolveEnvironment(h.Spec.Environment, resolve); err != nil {
		return rendererInput{}, err
	}
	var onInit []harness.Script
	if legacy {
		onInit = h.Spec.OnInit
	}
	for _, modeName := range slices.Sorted(maps.Keys(h.Spec.Modes)) {
		mode := h.Spec.Modes[modeName]
		// A mode's parameters are visible only to that mode's environment.
		scope := maps.Clone(values)
		rendered := api.BlueprintComponentMode{
			Description: mode.Description, Secrets: slices.Clone(mode.Secrets),
		}
		if rendered.Parameters, err = declare(mode.Parameters, scope); err != nil {
			return rendererInput{}, fmt.Errorf("spec.modes.%s: %w", modeName, err)
		}
		if rendered.Env, err = resolveEnvironment(mode.Environment, inputResolver(scope, used)); err != nil {
			return rendererInput{}, fmt.Errorf("spec.modes.%s: %w", modeName, err)
		}
		// Scripts read parameters from the environment, never by interpolation,
		// so every mode parameter is exported under its own name.
		for _, p := range rendered.Parameters {
			if _, set := mode.Environment[p.Name]; !set {
				rendered.Env = append(rendered.Env, p.Name+"=${"+p.Name+"}")
			}
		}
		for _, stage := range slices.Concat(h.Spec.OnInit, mode.OnInit) {
			rendered.OnInit = append(rendered.OnInit, api.TtyStage{Script: stage.Script})
		}
		if comp.Modes == nil {
			comp.Modes = map[string]api.BlueprintComponentMode{}
		}
		comp.Modes[modeName] = rendered
	}

	statePath, err := resolve(h.Spec.StatePath)
	if err != nil {
		return rendererInput{}, err
	}
	if statePath != "" {
		if !config.SafePath(statePath) {
			return rendererInput{}, errors.New("spec.statePath: require safe absolute or $HOME path")
		}
		// The Config names the Volume and its scope: a shared blueprint serves
		// Configs of every space and stack of the realm.
		parameters = append(parameters,
			api.CellBlueprintParameter{
				Name: "STATE_VOLUME", Required: true, Group: groupState,
				Description: "Volume holding the harness state (logins, sessions) across cells.",
			},
			api.CellBlueprintParameter{
				Name: "STATE_VOLUME_REALM", Required: true, Group: groupState,
				Description: "Realm of the harness state volume.",
			},
			api.CellBlueprintParameter{
				Name: "STATE_VOLUME_SPACE", Required: true, Group: groupState,
				Description: "Space of the harness state volume.",
			},
			api.CellBlueprintParameter{
				Name: "STATE_VOLUME_STACK", Required: true, Group: groupState,
				Description: "Stack of the harness state volume.",
			},
		)
	}
	mounts := slices.Clone(h.Spec.Mounts)
	for i := range mounts {
		if mounts[i].Source, err = resolve(mounts[i].Source); err != nil {
			return rendererInput{}, err
		}
		if mounts[i].Target, err = resolve(mounts[i].Target); err != nil {
			return rendererInput{}, err
		}
		if !config.SafePath(mounts[i].Source) || !config.SafePath(mounts[i].Target) {
			return rendererInput{}, errors.New("spec.mounts: require safe absolute source/target paths")
		}
	}
	// Role-specific harness settings become typed parameters, declared only
	// when the harness actually reads them.
	if used["ROLE_NAME"] {
		parameters = append(parameters, api.CellBlueprintParameter{
			Name: "ROLE_NAME", Required: true, Group: groupRole, Description: "Name of the role.",
		})
	}
	for _, setting := range []struct {
		name, description, fallback string
		enum                        []string
	}{
		{"SANDBOX", "Codex sandbox mode.", "danger-full-access", codexSandboxes},
		{"APPROVAL", "Codex approval policy.", "never", codexApprovals},
		{"PERMISSIONS", "OpenCode permission mode.", "ask", opencodePermits},
	} {
		if used[setting.name] {
			comp.Parameters = append(comp.Parameters, api.CellBlueprintParameter{
				Name: setting.name, Type: api.ParameterTypeEnum, Enum: setting.enum,
				Default: text(setting.fallback), Group: groupHarness, Description: setting.description,
			})
		}
	}
	if err = checkScripts(h, parameters, comp); err != nil {
		return rendererInput{}, err
	}

	components := []api.BlueprintComponent{comp}
	for _, c := range lib {
		// A harness's auth methods belong to that harness's blueprints only.
		if !rendersInto(c, h, catalog) {
			continue
		}
		rendered := api.BlueprintComponent{
			Kind: c.Spec.Kind, Name: c.Metadata.Name, Description: c.Spec.Description, Optional: true,
			Requires: slices.Clone(c.Spec.Requires), Parameters: slices.Clone(c.Spec.Parameters),
			Group: c.Spec.Group,
		}
		// Each connector component carries a copy of its connector's
		// definition: the daemon keeps no catalog and validates against it.
		if c.Spec.Connector != nil {
			desc := *c.Spec.Connector
			desc.SecretTypes, desc.Scopes = slices.Clone(desc.SecretTypes), slices.Clone(desc.Scopes)
			desc.Fields = slices.Clone(desc.Fields)
			rendered.Connector = &desc
		}
		for _, key := range slices.Sorted(maps.Keys(c.Spec.Environment)) {
			rendered.Env = append(rendered.Env, key+"="+c.Spec.Environment[key])
		}
		for _, secret := range c.Spec.Secrets {
			rendered.Secrets = append(rendered.Secrets, componentSlot(secret))
		}
		components = append(components, rendered)
	}

	input := rendererInput{
		Name: name, Realm: realm, Shell: h.Spec.Shell, Prompt: shellPrompt(h.Metadata.Name + "> "),
		Requires: []string{"git"}, Environment: environment,
		Parameters: parameters, Components: components, Mounts: mounts,
		StatePath: statePath, SourcesRoot: home, OnInit: onInit,
	}
	if shell {
		// No git (an image without it starts; kuketty clones only the
		// sources a Config lists), no posture components, and the container
		// runs COMMAND, or the image's own command when it is empty.
		input.Requires = []string{}
		input.Shell = "${" + shellCommand + "}"
		return input, nil
	}
	input.Components = append(input.Components, postureComponents()...)
	return input, nil
}

// dockerTmpfsBytes sizes each tmpfs a root cell's inner runtime keeps its
// state in.
const dockerTmpfsBytes = 4 << 30

// postureComponents are the optional components every shared blueprint
// declares for the security posture (issue #1911): `root` and one per host
// mount. A Config enables the ones its role needs; one that enables none
// creates an unprivileged cell with no host mount.
//
// The daemon socket and the kuke binary are replaced on the host (daemon
// restart, rebuild), so they are mounted through directories: a single-file
// bind pins the replaced inode (#1483). The sources name the rendering
// daemon's own paths through the reserved ${KUKEON_RUN_PATH} and
// ${KUKEOND_SOCKET_DIR} variables, which kukeond expands when it renders the
// cell (cellblueprint.ExpandHostPaths, #1710); the in-cell targets are the
// standard layout on every host.
func postureComponents() []api.BlueprintComponent {
	return []api.BlueprintComponent{
		{
			Kind: api.ComponentKindPosture, Name: rootComponent, Optional: true,
			Description: "Run as root, privileged, with a nested container runtime (docker or " +
				"containerd in the cell). Needs a root-capable image.",
			Requires: []string{"root"}, Privileged: true, NestedCgroupRuntime: true,
			Env: []string{"IS_SANDBOX=1"},
			// CNI plugin binaries and conflists for the inner runtime's
			// networking; the daemon's own /opt/cni binds target the
			// kukeond cell, not workload cells.
			Volumes: []api.VolumeMount{{Source: "/opt/cni", Target: "/opt/cni"}},
			// The host rootfs is an overlay on sandboxed dev hosts: an inner
			// runtime cannot stack its overlay driver on a host bind.
			Tmpfs: []api.ContainerTmpfsMount{
				{Path: "/var/lib/docker", SizeBytes: dockerTmpfsBytes},
				{Path: "/var/lib/containerd", SizeBytes: dockerTmpfsBytes},
			},
		},
		{
			Kind: api.ComponentKindPosture, Name: "kuke-binary", Optional: true,
			Description: "Mount the host's kuke client at /usr/local/bin/kuke: a constant shim that " +
				"execs the client `kuke init` stages under the run path.",
			Volumes: []api.VolumeMount{
				{Source: "${KUKEON_RUN_PATH}/bin/client", Target: "/.kukeon/client", ReadOnly: true},
				{Source: "${KUKEON_RUN_PATH}/bin/kuke-shim", Target: "/usr/local/bin/kuke", ReadOnly: true},
			},
		},
		{
			Kind: api.ComponentKindPosture, Name: "kukeon-install", Optional: true,
			Description: "Mount the host's kukeon run path read-only at /opt/kukeon.",
			Volumes:     []api.VolumeMount{{Source: "${KUKEON_RUN_PATH}", Target: "/opt/kukeon", ReadOnly: true}},
		},
		{
			Kind: api.ComponentKindPosture, Name: "kukeond-socket", Optional: true,
			Description: "Mount the kukeond socket directory and point KUKEON_HOST at it, so kuke in " +
				"the cell drives the host's daemon.",
			// kukeond hard-links its socket into <socket dir>/kukeond/ on
			// every start, under the name its socket has (#1483, #1710).
			Env: []string{"KUKEON_HOST=unix:///run/kukeon/kukeond/${KUKEOND_SOCKET_NAME}"},
			Volumes: []api.VolumeMount{
				{Source: "${KUKEOND_SOCKET_DIR}/kukeond", Target: "/run/kukeon/kukeond", ReadOnly: true},
			},
		},
	}
}

func resolveEnvironment(values map[string]string, resolve func(string) (string, error)) ([]string, error) {
	var out []string
	for _, key := range slices.Sorted(maps.Keys(values)) {
		value, err := resolve(values[key])
		if err != nil {
			return nil, err
		}
		out = append(out, key+"="+value)
	}
	return out, nil
}

// checkScripts refuses a script that interpolates a blueprint parameter into
// shell source: kukeon substitutes ${PARAM} in every scalar, so the value
// would be spliced into the script unquoted.
func checkScripts(h *harness.Harness, parameters []api.CellBlueprintParameter, comp api.BlueprintComponent) error {
	names := map[string]bool{}
	for _, p := range slices.Concat(parameters, comp.Parameters) {
		names[p.Name] = true
	}
	scripts := slices.Clone(h.Spec.OnInit)
	for _, mode := range comp.Modes {
		for _, p := range mode.Parameters {
			names[p.Name] = true
		}
	}
	for _, mode := range h.Spec.Modes {
		scripts = append(scripts, mode.OnInit...)
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		for _, stage := range scripts {
			if strings.Contains(stage.Script, "${"+name+"}") {
				return fmt.Errorf(
					"onInit: ${%s} would interpolate a blueprint parameter into shell source; use $%s and pass values through environment",
					name,
					name,
				)
			}
		}
	}
	return nil
}

// inputResolver substitutes the documented ${INPUT} tokens of a harness value
// and records which inputs were read.
func inputResolver(values map[string]string, used map[string]bool) func(string) (string, error) {
	return func(raw string) (string, error) {
		var invalid bool
		result := inputToken.ReplaceAllStringFunc(raw, func(token string) string {
			name := token[2 : len(token)-1]
			value, ok := values[name]
			if !ok {
				invalid = true
			}
			used[name] = true
			return value
		})
		if invalid {
			return "", errors.New(
				"harness renderer input: unsupported environment substitution; use documented inputs or declared parameters",
			)
		}
		return strings.Replace(result, "$HOME", home, 1), nil
	}
}

// allParameters lists every parameter a blueprint can take: its own, its
// components' and its harness modes'.
func allParameters(bp *api.CellBlueprintDoc) map[string]api.CellBlueprintParameter {
	out := map[string]api.CellBlueprintParameter{}
	for _, p := range bp.Spec.Parameters {
		out[p.Name] = p
	}
	for _, c := range bp.Spec.Components {
		for _, p := range c.Parameters {
			out[p.Name] = p
		}
		for _, mode := range c.Modes {
			for _, p := range mode.Parameters {
				out[p.Name] = p
			}
		}
	}
	return out
}
