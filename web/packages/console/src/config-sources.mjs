// Pure logic of a Config's Sources section (#1915): a Blueprint container's
// sources list (#1910) and the Config's spec.sources entries cloned into it.
// The Config page and the New config form share it. No DOM, no network —
// unit-tested with node --test.

export const roleSourceParameter = "ROLE_SOURCE_DIR";
export const projectParameter = "PROJECT_DIR";
export const initialPathParameter = "INITIAL_PATH";

const list = value => Array.isArray(value) ? value : [];
const text = value => typeof value === "string" ? value : "";
const trimmed = value => text(value).trim();

// cleanPath is path.Clean for an absolute path, as kukeond resolves a source's
// target (internal/cellconfig SourceTarget).
export function cleanPath(value) {
  const parts = [];
  for (const part of text(value).split("/")) {
    if (!part || part === ".") continue;
    if (part === "..") parts.pop();
    else parts.push(part);
  }
  return "/" + parts.join("/");
}

// declaredParameters maps every parameter the Blueprint declares (top level,
// components and their modes) to its default, "" when it has none.
function declaredParameters(spec) {
  const out = new Map();
  const add = raw => { if (trimmed(raw?.name) && !out.has(raw.name)) out.set(raw.name, text(raw.default)); };
  list(spec?.parameters).forEach(add);
  for (const component of list(spec?.components)) {
    list(component?.parameters).forEach(add);
    for (const mode of Object.values(component?.modes ?? {})) list(mode?.parameters).forEach(add);
  }
  return out;
}

// blueprintSources reads a Blueprint's sources list: the root of the first
// container that declares one, and the parameters the section works with.
// Null when no container declares a sources list.
export function blueprintSources(blueprint) {
  const spec = blueprint?.spec ?? {};
  const container = list(spec.cell?.containers).find(item => item?.sources && typeof item.sources === "object");
  if (!container) return null;
  const parameters = declaredParameters(spec);
  return {
    root: trimmed(container.sources.root),
    parameters: Object.fromEntries(parameters),
    roleSource: parameters.has(roleSourceParameter),
    project: parameters.has(projectParameter),
    initialPath: parameters.has(initialPathParameter),
  };
}

// resolveText expands ${NAME} from the Config's values, then the parameter
// defaults. "" when a reference stays unresolved.
export function resolveText(value, values, parameters) {
  let out = trimmed(value);
  for (let round = 0; round < 8 && out.includes("${"); round++) {
    let missing = false;
    out = out.replace(/\$\{([A-Za-z0-9_]+)\}/g, (_, name) => {
      const found = typeof values?.[name] === "string" ? values[name] : parameters?.[name];
      if (typeof found !== "string" || found === "") { missing = true; return ""; }
      return found;
    });
    if (missing) return "";
  }
  return out.includes("${") ? "" : out;
}

// sourcesRoot is the list's root with the Config's values applied, "" when it
// stays unresolved.
export function sourcesRoot(sources, values) {
  const root = resolveText(sources?.root, values, sources?.parameters);
  return root.startsWith("/") ? cleanPath(root) : "";
}

// entryTarget is where an entry is cloned, as kukeond places it: <root>/<name>
// without a target, a relative target under the root and an absolute one as
// it is. "" when the root is unresolved and the target is not absolute.
export function entryTarget(root, entry) {
  const target = trimmed(entry?.target);
  if (target.startsWith("/")) return cleanPath(target);
  if (!root) return "";
  return cleanPath(`${root}/${target || trimmed(entry?.name)}`);
}

function parameterPath(sources, values, name) {
  const value = resolveText(typeof values?.[name] === "string" ? values[name] : sources?.parameters?.[name], values, sources?.parameters);
  return value.startsWith("/") ? cleanPath(value) : "";
}

// roleSourceIndex is the entry that holds ROLE_SOURCE_DIR (the role's own
// source), or -1. Only a Blueprint that declares ROLE_SOURCE_DIR has one.
export function roleSourceIndex(sources, values, entries) {
  if (!sources?.roleSource) return -1;
  const dir = parameterPath(sources, values, roleSourceParameter);
  if (!dir) return -1;
  const root = sourcesRoot(sources, values);
  return list(entries).findIndex(entry => {
    const target = entryTarget(root, entry);
    return !!target && (dir === target || dir.startsWith(target === "/" ? "/" : `${target}/`));
  });
}

// projectIndex is the entry PROJECT_DIR points at, or -1.
export function projectIndex(sources, values, entries) {
  if (!sources?.project) return -1;
  const dir = parameterPath(sources, values, projectParameter);
  if (!dir) return -1;
  const root = sourcesRoot(sources, values);
  return list(entries).findIndex(entry => entryTarget(root, entry) === dir);
}

// sourceFromStored copies a stored Source into an entry: its name, address,
// ref and git identity. The Config does not follow the Source afterwards. The
// web UI stores a Source's identity in the default realm.
export function sourceFromStored(source) {
  const entry = { name: trimmed(source?.name), url: trimmed(source?.url) };
  if (trimmed(source?.branch)) entry.branch = trimmed(source.branch);
  else if (trimmed(source?.tag)) entry.ref = trimmed(source.tag);
  else if (trimmed(source?.commit)) entry.ref = trimmed(source.commit);
  if (trimmed(source?.identity)) entry.git = { identityRef: { name: trimmed(source.identity), realm: "default" } };
  return entry;
}

// uniqueName is name, or name-2, name-3, … when entries already use it.
export function uniqueName(name, entries) {
  const taken = new Set(list(entries).map(entry => trimmed(entry?.name)));
  if (!taken.has(name)) return name;
  for (let n = 2; ; n++) if (!taken.has(`${name}-${n}`)) return `${name}-${n}`;
}

// identityOf is an entry's git identity reference, if any.
export function identityOf(entry) {
  const ref = entry?.git?.identityRef;
  return ref && trimmed(ref.name) ? ref : undefined;
}

// withIdentity sets or clears an entry's git identity and keeps its other git
// settings.
export function withIdentity(entry, ref) {
  const git = { ...entry?.git ?? {} };
  if (ref && trimmed(ref.name)) git.identityRef = Object.fromEntries(Object.entries(ref).filter(([, value]) => typeof value === "string" && value !== ""));
  else delete git.identityRef;
  const out = { ...entry };
  if (Object.keys(git).length) out.git = git;
  else delete out.git;
  return out;
}

// revisionOf reads an entry's ref as the form shows it: a branch or a ref.
export function revisionOf(entry) {
  return trimmed(entry?.ref) ? { kind: "ref", value: text(entry.ref) } : { kind: "branch", value: text(entry?.branch) };
}
export function withRevision(entry, kind, value) {
  const out = { ...entry };
  delete out.branch; delete out.ref;
  if (value !== "") out[kind === "ref" ? "ref" : "branch"] = value;
  return out;
}

// cleanEntry is an entry as it is stored: trimmed, without empty fields.
// Fields the form does not show (git author, signing, …) are kept.
export function cleanEntry(entry) {
  const out = { ...entry, name: trimmed(entry?.name), url: trimmed(entry?.url) };
  for (const key of ["branch", "ref", "target"]) {
    if (trimmed(out[key])) out[key] = trimmed(out[key]);
    else delete out[key];
  }
  if (out.required !== true) delete out.required;
  if (out.git && !Object.keys(out.git).length) delete out.git;
  return out;
}

// applySources writes the entries into a Config spec. project is the index of
// the entry marked Project, or -1: its target becomes PROJECT_DIR, and the
// starting directory where the Blueprint declares INITIAL_PATH. Both are only
// written when that target differs from previous, so a save that keeps the
// Project leaves the stored values as they are. Unmarking
// (project -1 while previous, the Project's target before the edit, is set)
// drops PROJECT_DIR and an INITIAL_PATH that still pointed at it, so both fall
// back to the Blueprint's defaults.
export function applySources(sources, spec, entries, project = -1, previous = "") {
  const out = { ...spec };
  const cleaned = list(entries).map(cleanEntry);
  if (cleaned.length) out.sources = cleaned;
  else delete out.sources;
  const values = { ...out.values ?? {} };
  const root = sourcesRoot(sources, values);
  const target = project >= 0 && project < cleaned.length ? entryTarget(root, cleaned[project]) : "";
  if (target && sources?.project) {
    if (target !== previous) {
      values[projectParameter] = target;
      if (sources.initialPath) values[initialPathParameter] = target;
    }
  } else if (previous) {
    if (parameterPath(sources, values, projectParameter) === previous) delete values[projectParameter];
    if (typeof values[initialPathParameter] === "string" && cleanPath(values[initialPathParameter]) === previous) delete values[initialPathParameter];
  }
  if (Object.keys(values).length) out.values = values;
  else delete out.values;
  return out;
}

// configDocument is the Config document Save applies: the stored one with its
// spec replaced, without the status kukeond owns. JSON is YAML, so the apply
// route reads it as Edit document's text.
export function configDocument(doc, spec) {
  return JSON.stringify({ apiVersion: "v1beta1", kind: "CellConfig", metadata: doc?.metadata ?? {}, spec }, null, 2);
}
