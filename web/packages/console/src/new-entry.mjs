import { harnessLabel, isTemplate, roleLabel, taskLabel, teamLabel } from "./cells.mjs";

// Pure logic of the New page (#1854): default names, the team → role → harness → Config tree, the Shell
// path's images, its request body (#1917), and the target a cell lands in. No DOM, no network — unit-tested with
// node --test.

const text = value => typeof value === "string" ? value.trim() : "";
const byName = (a, b) => a.localeCompare(b);

// The three options of the chooser, as #/new/<option> names them.
export const newOptions = ["standalone", "team", "shell"];

// nextName is the lowest unused "<prefix>-<n>".
export function nextName(prefix, taken) {
  const used = new Set(taken);
  let n = 1;
  while (used.has(`${prefix}-${n}`)) n += 1;
  return `${prefix}-${n}`;
}

// The common images of the Shell path: interactive images, each with the command that opens its shell.
// `name` is the prefix of a default cell name. `git: false` marks an image that has no git, so a Shell from
// it cannot clone Sources (#1917). An image catalog can replace this list without changing the picker.
export const commonImages = [
  { label: "Debian (slim)", name: "debian", image: "docker.io/library/debian:stable-slim", command: "/bin/bash", git: false },
  { label: "Ubuntu", name: "ubuntu", image: "docker.io/library/ubuntu:latest", command: "/bin/bash" },
  { label: "Alpine", name: "alpine", image: "docker.io/library/alpine:latest", command: "/bin/sh", git: false },
  { label: "BusyBox", name: "busybox", image: "docker.io/library/busybox:latest", command: "/bin/sh", git: false },
  { label: "Fedora", name: "fedora", image: "docker.io/library/fedora:latest", command: "/bin/bash" },
  { label: "Kali", name: "kali", image: "docker.io/kalilinux/kali-rolling:latest", command: "/bin/bash" },
];

const commonImage = image => commonImages.find(item => item.image === text(image));

// lacksGit says whether the common-image list marks an image as having no git. Any other image is not known
// to lack it.
export const lacksGit = image => commonImage(image)?.git === false;

// defaultCommand is the command a common image opens with, "" for any other image (its own command runs).
export const defaultCommand = image => commonImage(image)?.command ?? "";

// shellPrefix is the prefix of a Shell's default name: a common image's short name, else the last path
// segment of the reference without its tag or digest, made a valid cell name ("my_app" → "my-app").
export function shellPrefix(image) {
  const common = commonImage(image);
  if (common) return common.name;
  const segment = text(image).split("@")[0].split("/").at(-1).split(":")[0];
  return segment.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "") || "shell";
}

// cellNameError checks a cell name the way the daemon does (ScopeNamePattern in internal/util/naming).
// Empty is valid: the default name, or the one kukeon picks, is used. Returns "" when valid.
export function cellNameError(value) {
  const name = text(value);
  return !name || /^[a-z0-9]+([a-z0-9-]*[a-z0-9])?$/.test(name) ? "" : "Use lowercase letters, digits and dashes, starting and ending with a letter or digit.";
}

// realmImages lists the images of a realm for the picker: the ones its spec.images declares, by name
// (GET /realms/{name}/images), then the stored ones not listed yet (GET /realms/{realm}/image-inventory).
// A declared Dockerfile image without a digest is not built, and kukeond never pulls one: it is disabled.
export function realmImages(declared, stored) {
  const found = new Map();
  for (const item of Array.isArray(declared) ? declared : []) {
    const image = text(item?.ref);
    if (!image || found.has(image)) continue;
    const missing = !!item.built && !item.digest;
    found.set(image, { image, label: `${text(item.name) || image} — ${image}${missing ? " (not built yet)" : ""}`, disabled: missing });
  }
  const names = (Array.isArray(stored) ? stored : []).map(item => text(item?.name)).filter(Boolean).sort(byName);
  for (const image of names) if (!found.has(image)) found.set(image, { image, label: image, disabled: false });
  return [...found.values()];
}

// The reserved team whose templates the Standalone agent path copies; the Team agent path leaves it out.
const reservedTeam = "default";

// teamAgentTree groups the Config catalog by team, role and harness, each sorted by name. Task Configs,
// templates, the default team and Configs missing one of the three labels are left out. One Config runs
// each team, role and harness; should two carry the same labels, the first by scope and name is taken.
export function teamAgentTree(configs) {
  const key = config => [config.metadata.realm, config.metadata.space, config.metadata.stack, config.metadata.name].map(text).join("/");
  const teams = new Map();
  const usable = (Array.isArray(configs) ? configs : []).filter(config => config?.metadata && !isTemplate(config) && !text(config.metadata.labels?.[taskLabel]));
  for (const config of usable.sort((a, b) => byName(key(a), key(b)))) {
    const [team, role, harness] = [teamLabel, roleLabel, harnessLabel].map(label => text(config.metadata.labels?.[label]));
    if (!team || !role || !harness || team === reservedTeam) continue;
    const roles = teams.get(team) ?? new Map();
    const harnesses = roles.get(role) ?? new Map();
    if (!harnesses.has(harness)) harnesses.set(harness, config);
    roles.set(role, harnesses);
    teams.set(team, roles);
  }
  const sorted = map => [...map].sort(([a], [b]) => byName(a, b));
  return sorted(teams).map(([team, roles]) => ({
    team,
    roles: sorted(roles).map(([role, harnesses]) => ({ role, harnesses: sorted(harnesses).map(([harness, config]) => ({ harness, config })) })),
  }));
}

// resolveTeamAgent narrows the tree to one Config. A pick that is not offered any more is ignored, and a
// step with one choice has it preselected, so changing the team and back keeps the answers given for it.
export function resolveTeamAgent(tree, picks) {
  const pick = (list, field, value) => list.find(item => item[field] === value) ?? (list.length === 1 ? list[0] : undefined);
  const team = pick(tree, "team", picks.team);
  const roles = team?.roles ?? [];
  const role = pick(roles, "role", picks.role);
  const harnesses = role?.harnesses ?? [];
  const harness = pick(harnesses, "harness", picks.harness);
  return { team: team?.team ?? "", role: role?.role ?? "", harness: harness?.harness ?? "", roles, harnesses, config: harness?.config };
}

// initialTarget is where a target space or stack starts (#1603): the Config's own coordinate, else
// "default" when it is listed, else the first listed one.
export function initialTarget(own, options) {
  if (own) return own;
  return options.includes("default") || !options.length ? "default" : options[0];
}

// configTarget is the target the From Config form starts on for a Config: rows are the inventory's.
export function configTarget(metadata, rows) {
  const realm = metadata.realm || "default";
  const space = initialTarget(metadata.space, rows[1].filter(row => row.scope[0] === realm).map(row => row.scope[1]));
  const stack = initialTarget(metadata.stack, rows[2].filter(row => row.scope[0] === realm && row.scope[1] === space).map(row => row.scope[2]));
  return { realm, space, stack };
}

// optionCount is how many of a cell's options differ from its Config's defaults (#1901): each connector,
// method or harness state picked for the cell, each environment override, ignoring disk pressure, a
// CLEAN_SKILLS value and a moved target. The Team agent path sums them up in its More options row.
export function optionCount({ picked = 0, env = 0, ignoreDiskPressure = false, cleanSkills = false, target = false }) {
  return picked + env + (ignoreDiskPressure ? 1 : 0) + (cleanSkills ? 1 : 0) + (target ? 1 : 0);
}

// optionSummary is the More options row's summary: "Defaults" until something is set.
export function optionSummary(count) {
  return count ? `${count} ${count === 1 ? "override" : "overrides"}` : "Defaults";
}

// defaultTarget is the realm, space and stack a cell without a Config lands in: "default" at each level
// when it exists, else the first one. Undefined without a realm; a missing space or stack is "".
export function defaultTarget(rows) {
  const pick = list => list.find(row => row.scope.at(-1) === "default") ?? list[0];
  const realm = pick(rows[0]);
  if (!realm) return undefined;
  const space = pick(rows[1].filter(row => row.scope[0] === realm.scope[0]));
  const stack = space && pick(rows[2].filter(row => row.scope[0] === space.scope[0] && row.scope[1] === space.scope[1]));
  return { realm: realm.scope[0], space: space?.scope[1] ?? "", stack: stack?.scope[2] ?? "" };
}

// The container of a Shell cell.
export const shellContainer = "shell";

// The annotation that ties a Shell cell to the create request that made it: a random ID per request. A
// name does not: another client can create a cell with the same one. kukeond stores annotations before it
// pulls an image, and never adds a request's annotations to a cell that exists.
export const createRequestAnnotation = "kukeon.io/create-request";

// createdBy says whether the create request with this ID made the cell.
export const createdBy = (cell, request) => !!request && cell?.metadata?.annotations?.[createRequestAnnotation] === request;

// shellRequest is the body of POST /shells (#1917): the Config the server stores against the shell
// Blueprint, the name of its first cell, where it goes, and the ID of this create request. sources and
// project only when picked.
export function shellRequest({ image, command, name, realm, space, stack, request, sources = [], project = "" }) {
  const body = { image, command, name, realm, space, stack, createRequest: request };
  if (sources.length) body.sources = [...sources];
  if (project && sources.includes(project)) body.project = project;
  return body;
}

// manualSeed reads what the Shell path carries over to the Manual form, the JSON of
// #/new-cell?manual=<JSON>. Anything that is not an object of strings is undefined.
export function manualSeed(raw) {
  let value;
  try { value = JSON.parse(raw ?? "null"); } catch { return undefined; }
  if (!value || typeof value !== "object" || Array.isArray(value)) return undefined;
  const seed = { image: value.image ?? "", command: value.command ?? "", name: value.name ?? "" };
  return Object.values(seed).every(item => typeof item === "string") ? seed : undefined;
}

// The Sources step (#1916): stored Sources picked for a new cell, one of them maybe its project. The
// Standalone agent and Shell paths use it. A pick is a Source's name; the order is the order
// picked, the order the cell clones them in.

// pickedSources keeps the picks that name a stored Source, each once, so a Source deleted since it was
// picked drops out, and the project when it is still picked, else "".
export function pickedSources(picks, project, stored) {
  const names = new Set((Array.isArray(stored) ? stored : []).map(source => text(source?.name)).filter(Boolean));
  const sources = [];
  for (const pick of Array.isArray(picks) ? picks : []) if (names.has(pick) && !sources.includes(pick)) sources.push(pick);
  return { sources, project: sources.includes(project) ? project : "" };
}

// samePicks says whether two sets of picks name the same Sources, in the same order, and the same project.
export function samePicks(a, b) {
  const sources = picks => (Array.isArray(picks?.sources) ? picks.sources : []);
  return sources(a).join("\n") === sources(b).join("\n") && (a?.project ?? "") === (b?.project ?? "");
}

// toggleSource adds or removes a pick. Removing the project unmarks it.
export function toggleSource(picks, project, name) {
  const list = Array.isArray(picks) ? picks : [];
  if (list.includes(name)) return { sources: list.filter(pick => pick !== name), project: project === name ? "" : project };
  return { sources: [...list, name], project };
}

// agentPayload is the POST /api/agents body: sources and project only when picked, so creating with none
// sends what it sent before.
export function agentPayload({ harness, displayName, sources = [], project = "", connectors }) {
  const body = { harness, displayName };
  if (sources.length) body.sources = [...sources];
  if (project && sources.includes(project)) body.project = project;
  // The login picked for the first cell (#2008), when it is not the template's.
  if (connectors && Object.keys(connectors).length) body.connectors = { ...connectors };
  return body;
}
