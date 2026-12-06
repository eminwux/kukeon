// The Blueprints page's harness Blueprints (#1733): a Blueprint with
// metadata.origin was rendered by kuke team init or kuke harness update and is
// written only by those, so Update replaces Edit document.

const text = value => (typeof value === "string" ? value : "");
const list = value => (Array.isArray(value) ? value : []);

import { shellHarness } from "./team-form.mjs";

// harnessOrigin is a harness Blueprint's origin, or null for a hand-written Blueprint.
export function harnessOrigin(doc) {
  const origin = doc?.metadata?.origin;
  if (!origin || typeof origin !== "object" || !text(origin.source)) return null;
  return { source: text(origin.source), path: text(origin.path), commit: text(origin.commit), kukeVersion: text(origin.kukeVersion) };
}

// shortCommit is a commit as the console lists it (#1952): 10 characters; the full hash goes in its title.
export function shortCommit(commit) {
  return text(commit).slice(0, 10);
}

// outOfDate reports whether another kuke version rendered the Blueprint than the one running.
export function outOfDate(origin, running) {
  return !!origin && !!text(running) && !!origin.kukeVersion && origin.kukeVersion !== running;
}

// harnessUpdateAPI is the route of Update, or of its preview.
export function harnessUpdateAPI(name, preview) {
  return `/harnesses/${encodeURIComponent(name)}/update${preview ? "/preview" : ""}`;
}

// harnessUpdateBody is Update's request: the ref, when one is given.
export function harnessUpdateBody(ref) {
  const trimmed = text(ref).trim();
  return trimmed ? { ref: trimmed } : {};
}

// editRefusal says why a harness Blueprint has no Edit document.
export const editRefusal = "A harness Blueprint is rendered from its Source: use Update to change it.";

// deleteRefusal says why a Blueprint cannot be deleted while Configs use it, naming them; "" when none does.
export function deleteRefusal(configs) {
  const names = list(configs).map(text).filter(Boolean);
  if (!names.length) return "";
  return `${names.length === 1 ? "Config" : "Configs"} ${names.join(", ")} ${names.length === 1 ? "uses" : "use"} this Blueprint: delete ${names.length === 1 ? "it" : "them"} first.`;
}

// defaultTogglable reports whether a harness can be a default one: every one but shell.
export function defaultTogglable(name) {
  return !!text(name) && name !== shellHarness;
}

// inheritingHarnessTeams are the stored teams that take their harnesses from the defaults.
export function inheritingHarnessTeams(teams) {
  return list(teams).filter(team => team?.harnessesInherited).map(team => text(team.name)).filter(Boolean);
}

// updateSummary says what an Update did, or, for a preview, would do.
export function updateSummary(result) {
  const name = text(result?.name);
  const after = shortCommit(result?.after?.commit);
  const before = shortCommit(result?.before?.commit);
  const at = after && after !== before ? `at ${after} (was ${before || "unknown"})` : `at ${after || "the same commit"}, unchanged`;
  return `${result?.written ? "Updated" : "Update renders"} harness ${name} ${at}.`;
}

// outOfSyncNote names the Configs an Update puts OutOfSync.
export function outOfSyncNote(result) {
  const users = list(result?.users);
  if (!users.length) return "No Config uses this harness.";
  return `${users.length === 1 ? "Config" : "Configs"} going OutOfSync: ${users.join(", ")}. Each takes the new Blueprint when its cells restart.`;
}
