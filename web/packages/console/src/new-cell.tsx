import { useEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";
import type { Doc, InventoryResource } from "./inventory";
import { useResource } from "./request";
import { useFailureReport } from "./notifications";
import { cellAdvanced, containerFields, setSummary } from "./creation-schema.mjs";
import type { Field } from "./creation-schema.mjs";
import { defaultTarget, initialTarget, optionCount, shellContainer, type ManualSeed } from "./new-entry.mjs";
import { SourceGroups, SourceIdentities, type RenderedValue } from "./merged-values";
import { groupGitValues } from "./config-form.mjs";
import { Badge, Button, Checkbox, Disclosure, FactList, Notice, Section, Segmented, Tag, buttonClass } from "@kukeon/ui";
import { catalogAPI, referenceScope } from "./catalog-url.mjs";
import { ConnectorFixes, ConnectorStateBadge, ConnectorWarning, IdentitySelect, LoginIdentitySelect, StatusIdentity } from "./connector-ui";
import { blocksCells, changedMethods, changedPicks, connectorStatuses, connectorTitle, harnessEphemeral, harnessPersistent, harnessStates, cleanSkillsDefault, cleanSkillsParam, cleanSkillsWarning, hostSupport, identitiesFor, isSharedLogin, keepsLogin, loginIdentitiesFor, refKey, methodChoices, methodStatuses, responseWarnings, sharedLoginNote, stateResolved, statusIdentity, takesIdentity, teamOf, unresolvedConnectors } from "./connectors.mjs";
import type { Connector, ConnectorStatus, SecretRef } from "./connectors.mjs";
import { repositoryFromSource } from "./teams.mjs";
import { RepositorySourcePicker } from "./source-picker";
import { apiFetch } from "@kukeon/api-client";
import { createFailureTitle, UnconfirmedCreate } from "./create-cell";
import { routeHref } from "./router";

type ScopeMetadata = { name: string; realm?: string; space?: string; stack?: string; labels?: Record<string, string> };
type CatalogDoc = { metadata: ScopeMetadata; spec?: Record<string, unknown>; kind?: string; status?: unknown };
type CellDoc = Doc & { spec: { realmId: string; spaceId: string; stackId: string; containers?: Container[]; provenance?: unknown } };
type Container = { id: string; image?: string; attachable?: boolean; root?: boolean; [key: string]: unknown };
export type Preview = { document: CellDoc; preview: string; digest?: string; values?: RenderedValue[]; connectors?: ConnectorStatus[] };
type FormValue = Record<string, unknown>;

function scopedName(metadata: ScopeMetadata): string[] {
  return [metadata.realm, metadata.space, metadata.stack, metadata.name].filter((value): value is string => !!value);
}
function catalogLink(kind: string, scope: string[], document = false): string { return routeHref(`/${kind}/` + scope.map(encodeURIComponent).join("/") + (document ? "?document=1" : "")); }
function scopeLabel(scope: string[]): string { return scope.join(" / "); }
function blueprintAPI(reference: FormValue): string | null {
  if (typeof reference.name !== "string" || typeof reference.realm !== "string") return null;
  return catalogAPI("blueprints", referenceScope(reference));
}
function setAt(value: FormValue, key: string, next: unknown): FormValue { return { ...value, [key]: next }; }
function emptyObject(fields: Field[]): FormValue {
  return Object.fromEntries(fields.filter(field => field.kind !== "objects").map(field => [field.key, field.kind === "boolean" ? false : field.kind === "strings" || field.kind === "env" ? [] : field.kind === "map" ? {} : field.kind === "number" ? undefined : field.kind === "object" ? undefined : ""]));
}
function fieldErrors(value: FormValue, fields: Field[], prefix: string): Record<string, string> {
  const errors: Record<string, string> = {};
  for (const field of fields) {
    const path = `${prefix}.${field.key}`;
    const item = value[field.key];
    if (field.required && (item === undefined || item === null || String(item).trim() === "")) errors[path] = "This field is required.";
    if (field.kind === "object" && field.fields && item && typeof item === "object") Object.assign(errors, fieldErrors(item as FormValue, field.fields, path));
    if (field.kind === "objects" && field.fields && Array.isArray(item)) item.forEach((entry, index) => Object.assign(errors, fieldErrors(entry as FormValue, field.fields!, `${path}.${index}`)));
  }
  return errors;
}

// The preview leads with a short summary (#1568): what will be created and where. The complete document
// stays one click away in a collapsed disclosure, wrapped so it never widens the page.
function PreviewSummary({ document, connectors }: { document: CellDoc; connectors?: ConnectorStatus[] }) {
  const containers = document.spec.containers ?? [];
  const images = [...new Set(containers.map(container => container.image).filter((image): image is string => !!image))];
  return <FactList className="creation-summary" facts={[
    { term: "Name", value: document.metadata.name },
    { term: "Scope", value: scopeLabel([document.spec.realmId, document.spec.spaceId, document.spec.stackId]), mono: true },
    { term: "Containers", value: containers.length ? `${containers.length} (${containers.map(container => container.id).join(", ")})` : "None declared" },
    { term: "Images", value: images.length ? images.map(image => <code className="creation-summary-image" key={image}>{image}</code>) : "None declared" },
    { term: "Connectors", value: connectors?.length ? connectors.map(status => `${connectorTitle(status)}${status.method ? ` (${status.method})` : ""}`).join(", ") : "None" },
  ]} />;
}
function PreviewDocument({ document, label }: { document: CellDoc; label: string }) {
  return <details className="creation-json"><summary>Full preview (JSON)</summary><pre tabIndex={0} aria-label={label}>{JSON.stringify(document, null, 2)}</pre></details>;
}
// A fresh preview scrolls its review into view, so the summary shows without hunting below the form.
function useReviewScroll(preview: Preview | undefined) {
  const review = useRef<HTMLElement>(null);
  useEffect(() => { if (preview) review.current?.scrollIntoView({ block: "nearest" }); }, [preview]);
  return review;
}

// What happens after Create (#1603): the cell is started and a terminal attached unless the operator opts out.
// warnings are risks the daemon accepted when it created the cell (#1791), such as a login identity another
// role uses; the created-cell notice shows them.
// shown says whether the form was still on screen when the create ended.
// started: the cell is running already (the Shell path's server starts it, #1917), so start is not asked again.
export type CreatedOptions = { start: boolean; attach: boolean; shown: boolean; warnings?: string[]; started?: boolean };

// PreviewPanel holds only preview output, set apart from the form (#1603): its own heading, a "Not created
// yet" badge and an accent border, and a control to hide it. Hiding it makes Create render afresh.
const PreviewPanel = ({ review, onHide, children }: { review: RefObject<HTMLElement | null>; onHide: () => void; children: ReactNode }) =>
  <section className="section preview-panel" aria-label="Preview" ref={review}>
    <div className="section-heading"><h2>Preview</h2><div className="section-actions"><Badge tone="neutral">Not created yet</Badge><Button size="sm" onClick={onHide}>Hide preview</Button></div></div>
    <div className="section-body creation-review">{children}</div>
  </section>;

// CreationActions is the end of a New cell form (#1603): what happens after creation, then the one action row,
// Create cell (the primary action) leading and Preview (secondary) after it, as every create form has them
// (#1953). Create needs no preview.
function CreationActions({ start, attach, onStart, onAttach, pending, hasPreview, previewLabel, canPreview, canCreate, onPreview, onCreate }: {
  start: boolean; attach: boolean; onStart: (value: boolean) => void; onAttach: (value: boolean) => void; pending: boolean;
  hasPreview: boolean; previewLabel: string; canPreview: boolean; canCreate: boolean; onPreview: () => void; onCreate: () => void;
}) {
  return <div className="creation-actions">
    <div className="creation-options" role="group" aria-label="After creation">
      <Checkbox checked={start} disabled={pending} onChange={event => onStart(event.target.checked)} label="Start the cell" />
      <Checkbox checked={start && attach} disabled={pending || !start} onChange={event => onAttach(event.target.checked)} label="Attach a terminal" hint={start ? undefined : "Start the cell to attach a terminal."} />
    </div>
    <div className="form-actions">
      <Button variant="primary" disabled={!canCreate} onClick={onCreate}>Create cell</Button>
      <Button disabled={!canPreview} onClick={onPreview}>{hasPreview ? "Refresh preview" : previewLabel}</Button>
    </div>
  </div>;
}

// TargetSelect picks the space or stack a cell lands in. A coordinate the Config pins is shown, disabled.
function TargetSelect({ label, value, options, pinned, disabled, onChange }: { label: string; value: string; options: string[]; pinned: boolean; disabled: boolean; onChange: (value: string) => void }) {
  const choices = options.includes(value) ? options : [value, ...options];
  return <label className="schema-field"><span>{label}</span><select className="select" value={value} disabled={disabled || pinned} onChange={event => onChange(event.target.value)}>{choices.map(option => <option key={option} value={option}>{option}</option>)}</select>{pinned && <small>Set by the Config's scope.</small>}</label>;
}

function FieldEditor({ field, value, onChange, path, errors, disabled = false }: { field: Field; value: unknown; onChange: (value: unknown) => void; path: string; errors: Record<string, string>; disabled?: boolean }) {
  const error = errors[path];
  const id = `field-${path.replace(/[^a-zA-Z0-9_-]/g, "-")}`;
  const helpId = field.help ? `${id}-help` : undefined;
  const errorId = error ? `${id}-error` : undefined;
  const describedBy = [helpId, errorId].filter(Boolean).join(" ") || undefined;
  if (field.kind === "boolean") return <Checkbox id={id} checked={value === true} disabled={disabled} onChange={event => onChange(event.target.checked)} label={field.label} hint={field.help || error ? <>{field.help}{error && <span className="field-error"> {error}</span>}</> : undefined} />;
  if (field.kind === "object") {
    const object = value && typeof value === "object" ? value as FormValue : undefined;
    return <fieldset className="schema-object"><legend>{field.label}</legend>{field.help && <p className="description">{field.help}</p>}{!object ? <button type="button" className={buttonClass({ size: "sm" })} disabled={disabled} onClick={() => onChange(emptyObject(field.fields ?? []))}>Add {field.label.toLowerCase()}</button> : <><div className="schema-fields">{(field.fields ?? []).map(child => <FieldEditor key={`${path}.${child.key}`} field={child} value={object[child.key]} path={`${path}.${child.key}`} errors={errors} disabled={disabled} onChange={next => onChange(setAt(object, child.key, next))} />)}</div><button type="button" className={buttonClass({ size: "sm" })} disabled={disabled} onClick={() => onChange(undefined)}>Remove {field.label.toLowerCase()}</button></>}</fieldset>;
  }
  if (field.kind === "objects") {
    const items = Array.isArray(value) ? value as FormValue[] : [];
    return <fieldset className="schema-array"><legend>{field.label}</legend>{field.help && <p className="description">{field.help}</p>}{items.map((item, index) => <section className="schema-array-item" key={`${path}.${index}`}><div className="schema-array-heading"><h4>{field.itemLabel ?? field.label.slice(0, -1)} {index + 1}</h4><button type="button" className={buttonClass({ size: "sm" })} disabled={disabled} onClick={() => onChange(items.filter((_, current) => current !== index))}>Remove</button></div>{field.sourcePicker && <RepositorySourcePicker label={`${field.itemLabel ?? "Item"} ${index + 1}`} disabled={disabled} onPick={source => { const patch = repositoryFromSource(source); onChange(items.map((current, n) => n === index ? { ...current, ...patch } : current)); }} />}<div className="schema-fields">{(field.fields ?? []).map(child => <FieldEditor key={`${path}.${index}.${child.key}`} field={child} value={item[child.key]} path={`${path}.${index}.${child.key}`} errors={errors} disabled={disabled} onChange={next => onChange(items.map((current, n) => n === index ? setAt(current, child.key, next) : current))} />)}</div></section>)}<button type="button" className={buttonClass({ size: "sm" })} disabled={disabled} onClick={() => onChange([...items, emptyObject(field.fields ?? [])])}>Add {field.itemLabel?.toLowerCase() ?? "item"}</button></fieldset>;
  }
  if (field.kind === "map") {
    const entries = Object.entries((value && typeof value === "object" ? value : {}) as Record<string, string>);
    const changeEntry = (index: number, key: string, next: string) => {
      const result = { ...Object.fromEntries(entries) };
      const oldKey = entries[index]?.[0];
      delete result[oldKey];
      if (key.trim()) result[key] = next;
      onChange(result);
    };
    return <fieldset className="schema-array"><legend>{field.label}</legend>{entries.map(([key, item], index) => <div className="map-entry" key={`${path}.${index}`}><label>Key<input className="input" value={key} disabled={disabled} onChange={event => changeEntry(index, event.target.value, item)} /></label><label>Value<input className="input" value={item} disabled={disabled} onChange={event => changeEntry(index, key, event.target.value)} /></label><button type="button" className={buttonClass({ size: "sm" })} disabled={disabled} onClick={() => onChange(Object.fromEntries(entries.filter((_, n) => n !== index)))}>Remove</button></div>)}<button type="button" className={buttonClass({ size: "sm" })} disabled={disabled} onClick={() => onChange({ ...Object.fromEntries(entries), [`key-${entries.length + 1}`]: "" })}>Add key/value</button></fieldset>;
  }
  if (field.kind === "strings" || field.kind === "env") {
    const items = Array.isArray(value) ? value as string[] : [];
    const update = (index: number, next: string) => onChange(items.map((entry, n) => n === index ? next : entry));
    if (field.kind === "env") return <fieldset className="schema-array"><legend>{field.label}</legend>{field.help && <p className="description">{field.help}</p>}{items.map((entry, index) => { const [key, ...parts] = entry.split("="); const itemValue = parts.join("="); return <div className="map-entry" key={`${path}.${index}`}><label>Variable<input className="input" value={key} disabled={disabled} onChange={event => update(index, `${event.target.value}=${itemValue}`)} /></label><label>Value<input className="input" value={itemValue} disabled={disabled} onChange={event => update(index, `${key}=${event.target.value}`)} /></label><button type="button" className={buttonClass({ size: "sm" })} disabled={disabled} onClick={() => onChange(items.filter((_, n) => n !== index))}>Remove</button></div>; })}<button type="button" className={buttonClass({ size: "sm" })} disabled={disabled} onClick={() => onChange([...items, "="])}>Add environment variable</button></fieldset>;
    return <fieldset className="schema-array"><legend>{field.label}</legend>{field.help && <p className="description">{field.help}</p>}{items.map((item, index) => <div className="string-entry" key={`${path}.${index}`}><input className="input" aria-label={`${field.label} ${index + 1}`} value={item} disabled={disabled} onChange={event => update(index, event.target.value)} /><button type="button" className={buttonClass({ size: "sm" })} disabled={disabled} onClick={() => onChange(items.filter((_, n) => n !== index))}>Remove</button></div>)}<button type="button" className={buttonClass({ size: "sm" })} disabled={disabled} onClick={() => onChange([...items, ""])}>Add {field.label.toLowerCase().replace(/s$/, "")}</button></fieldset>;
  }
  const input = field.kind === "enum" ? <select className="select" id={id} value={typeof value === "string" ? value : ""} disabled={disabled} onChange={event => onChange(event.target.value)} aria-invalid={!!error} aria-describedby={describedBy}><option value="">Select…</option>{(field.options ?? []).filter(option => option !== "").map(option => <option key={option}>{option}</option>)}</select>
    : <input className="input" id={id} type={field.kind === "number" ? "number" : "text"} min={field.kind === "number" ? 0 : undefined} value={value === undefined || value === null ? "" : String(value)} disabled={disabled} aria-invalid={!!error} aria-describedby={describedBy} onChange={event => onChange(field.kind === "number" ? event.target.value === "" ? undefined : Number(event.target.value) : event.target.value)} />;
  return <label className="schema-field" htmlFor={id}><span>{field.label}{field.required && <b aria-label="required"> *</b>}</span>{input}{field.help && <small id={helpId}>{field.help}</small>}{error && <small className="field-error" id={errorId}>{error}</small>}</label>;
}

// useConfigOptions holds what a cell created from a Config may set for itself: connector and method picks,
// harness state, the target space and stack, environment overrides, Advanced and the preview. The From
// Config form and the New page's Team agent path (#1901) share it and the sections below, so both send the
// same request for the same values. A change of Config starts the picks over; with clearOnConfigChange (the
// Team agent path) it also clears the environment overrides and ignore disk pressure, which the From Config
// form keeps across a change of Config.
export function useConfigOptions(revision: number, inventory: InventoryResource, metadata?: ScopeMetadata, { clearOnConfigChange = false }: { clearOnConfigChange?: boolean } = {}) {
  const scope = metadata ? scopedName(metadata) : undefined;
  const key = scope ? JSON.stringify(scope) : "";
  // A saved default or Config pick re-reads the Config, so its connector status follows at once.
  const [saved, setSaved] = useState(0);
  const detail = useResource<CatalogDoc>(scope ? catalogAPI("configs", scope) : null, revision + saved);
  // Each connector the Config requires starts on the identity it resolves to; a pick is for this cell only.
  const configStatuses = connectorStatuses(detail.data);
  const connectors = useResource<Connector[]>(configStatuses.length ? "/connectors" : null, revision);
  // A connector with several methods may use another one for this cell only (#1551); its identity then
  // fills that method's slot, so the statuses below are the Config's with the method picks applied.
  const [methodPicks, setMethodPicks] = useState<Record<string, string | undefined>>({});
  const methods = changedMethods(configStatuses, methodPicks);
  const statuses = methodStatuses(configStatuses, connectors.data, methodPicks);
  const secrets = useResource<unknown[]>(statuses.some(status => takesIdentity(status.delivery)) ? "/catalog/secrets" : null, revision + saved);
  const logins = useResource<unknown[]>(statuses.some(keepsLogin) ? "/connectors/logins" : null, revision + saved);
  const [picks, setPicks] = useState<Record<string, Partial<SecretRef> | undefined>>({});
  // Harness state for this cell only (#1685): persistent or ephemeral, empty for the Config's. A cell
  // whose method keeps a login always has persistent state, so the choice is offered for token methods.
  const [stateChoice, setStateChoice] = useState("");
  const configState = configStatuses.find(status => !!status.harnessState)?.harnessState ?? "";
  const keepsLoginNow = statuses.some(keepsLogin);
  const offersState = !!configState && !keepsLoginNow;
  const state = offersState && stateChoice !== configState ? stateChoice : "";
  const overrides = changedPicks(statuses, picks);
  const unresolved = unresolvedConnectors(statuses, picks);
  // CLEAN_SKILLS for this cell only (#1876, #1878), offered when the Config's blueprint declares it: empty
  // keeps the default, which follows the Config's value and else the login identity the cell uses.
  const [cleanSkills, setCleanSkills] = useState("");
  const loginStatus = statuses.find(keepsLogin);
  const loginRef = loginStatus ? picks[loginStatus.connector] ?? statusIdentity(loginStatus) : undefined;
  const loginItem = loginStatus && loginRef ? loginIdentitiesFor(logins.data, loginStatus.connector).find(item => refKey(item.volume) === refKey(loginRef)) : undefined;
  const hostLogin = loginItem?.host === true;
  // A folder other roles share: a host login identity, or the kukeon login of a harness (#2008).
  const sharedFolder = hostLogin || isSharedLogin(loginRef);
  const configValues = (detail.data?.spec?.values ?? {}) as Record<string, unknown>;
  // A cell moved to such a login by its own pick ignores the Config's value, as kukeond does.
  const ownHostPick = sharedFolder && !!loginStatus && !!overrides[loginStatus.connector];
  const configCleanSkills = typeof configValues[cleanSkillsParam] === "string" && !ownHostPick ? configValues[cleanSkillsParam] as string : "";
  const derivedCleanSkills = cleanSkillsDefault({ configValue: configCleanSkills, host: sharedFolder });
  const team = teamOf(detail.data);
  const blueprintRef = detail.data?.spec?.blueprint as FormValue | undefined;
  const blueprintValid = !!blueprintRef && typeof blueprintRef.name === "string" && !!blueprintRef.name && typeof blueprintRef.realm === "string" && !!blueprintRef.realm && !(blueprintRef.stack && !blueprintRef.space);
  const blueprintPath = blueprintValid && blueprintRef ? blueprintAPI(blueprintRef) : null;
  const blueprint = useResource<CatalogDoc>(blueprintPath, revision);
  const offersCleanSkills = ((blueprint.data?.spec?.parameters ?? []) as Array<{ name?: unknown }>).some(parameter => parameter?.name === cleanSkillsParam);
  const blueprintScope = referenceScope(blueprintRef);
  const [env, setEnv] = useState("");
  const [ignoreDiskPressure, setIgnoreDiskPressure] = useState(false);
  const [preview, setPreview] = useState<Preview>();
  const [connectorsOpen, setConnectorsOpen] = useState(false);
  const [envOpen, setEnvOpen] = useState(false);
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [gitOpen, setGitOpen] = useState(false);
  // A required connector without an identity opens its section by itself, so the fix is in view.
  const needsConnector = unresolved.length > 0;
  useEffect(() => { if (needsConnector) setConnectorsOpen(true); }, [needsConnector]);
  // The target (#1603): the Config's realm, and a space and stack at or below its scope. A coordinate the
  // Config sets is pinned; an open one starts on "default" when listed.
  const ownRealm = metadata?.realm || "default";
  const ownSpace = metadata?.space || "";
  const ownStack = metadata?.stack || "";
  const [pickedSpace, setPickedSpace] = useState<string>();
  const [pickedStack, setPickedStack] = useState<string>();
  const spaceOptions = (inventory.data?.rows[1] ?? []).filter(row => row.scope[0] === ownRealm).map(row => row.scope[1]);
  const initialSpace = ownSpace || initialTarget("", spaceOptions);
  const targetSpace = ownSpace || pickedSpace || initialSpace;
  const stackOptions = (inventory.data?.rows[2] ?? []).filter(row => row.scope[0] === ownRealm && row.scope[1] === targetSpace).map(row => row.scope[2]);
  const targetStack = ownStack || pickedStack || initialTarget("", stackOptions);
  const initialStack = ownStack || initialTarget("", (inventory.data?.rows[2] ?? []).filter(row => row.scope[0] === ownRealm && row.scope[1] === initialSpace).map(row => row.scope[2]));
  const stackMissing = !!metadata && !!inventory.data && !inventory.data.rows[2].some(row => row.scope[0] === ownRealm && row.scope[1] === targetSpace && row.scope[2] === targetStack);
  function reset() { setPicks({}); setMethodPicks({}); setStateChoice(""); setCleanSkills(""); setPickedSpace(undefined); setPickedStack(undefined); setPreview(undefined); }
  const [current, setCurrent] = useState(key);
  if (current !== key) { setCurrent(key); reset(); if (clearOnConfigChange) { setEnv(""); setIgnoreDiskPressure(false); } }
  function changed() { setPreview(undefined); }
  // The previewed resolution of a connector of the Config, for its warning (#1791). A method picked for the cell
  // changes the component, so the connector alone is the fallback.
  function previewStatus(status: ConnectorStatus): ConnectorStatus | undefined {
    const rendered = preview?.connectors ?? [];
    return rendered.find(item => item.connector === status.connector && item.component === status.component) ?? rendered.find(item => item.connector === status.connector);
  }
  // The body of POST /cells/from-config/{preview,create}. Only the picks that differ from the Config's own
  // identity are sent, as per-cell overrides. A create after a preview sends its token and name, so what was
  // reviewed is what gets created.
  function request(name: string, create: boolean) {
    return { config: { name: metadata?.name, realm: metadata?.realm, space: metadata?.space, stack: metadata?.stack }, name: name.trim(), ...(create && preview ? { resolvedName: preview.document.metadata.name, preview: preview.preview } : {}), env: env.split("\n").filter(Boolean), ignoreDiskPressure, targetSpace, targetStack, ...(Object.keys(overrides).length ? { connectors: overrides } : {}), ...(Object.keys(methods).length ? { methods } : {}), ...(state ? { state } : {}), ...(offersCleanSkills && cleanSkills ? { cleanSkills } : {}) };
  }
  const previewBlocked = (preview?.connectors ?? []).some(blocksCells);
  const ready = !!detail.data && !!blueprint.data && !stackMissing && unresolved.length === 0;
  const pickedCount = Object.keys(overrides).length + Object.keys(methods).length + (state ? 1 : 0);
  const envCount = env.split("\n").filter(line => line.trim()).length;
  // What differs from the Config's defaults, for the Team agent path's summary.
  const setCount = optionCount({ picked: pickedCount, env: envCount, ignoreDiskPressure, cleanSkills: offersCleanSkills && !!cleanSkills, target: targetSpace !== initialSpace || targetStack !== initialStack });
  return {
    metadata, scope, detail, setSaved, configStatuses, connectors, methodPicks, setMethodPicks, methods, statuses, secrets, logins, picks, setPicks,
    stateChoice, setStateChoice, configState, keepsLoginNow, offersState, state, overrides, unresolved, cleanSkills, setCleanSkills, loginItem, hostLogin,
    derivedCleanSkills, team, blueprintRef, blueprintValid, blueprint, offersCleanSkills, blueprintScope, env, setEnv, ignoreDiskPressure, setIgnoreDiskPressure,
    preview, setPreview, connectorsOpen, setConnectorsOpen, envOpen, setEnvOpen, advancedOpen, setAdvancedOpen, gitOpen, setGitOpen,
    ownRealm, ownSpace, ownStack, setPickedSpace, setPickedStack, spaceOptions, stackOptions, targetSpace, targetStack, stackMissing,
    reset, changed, previewStatus, request, previewBlocked, ready, pickedCount, envCount, setCount,
  };
}
export type ConfigOptions = ReturnType<typeof useConfigOptions>;

// requestConfigCell sends a preview or create of the From Config form. A connector the daemon could not
// resolve calls onConnector, so the caller re-reads the Config and its flag and fixes show.
export async function requestConfigCell(create: boolean, body: unknown, onConnector: () => void): Promise<unknown> {
  const response = await apiFetch(`/cells/from-config/${create ? "create" : "preview"}`, { method: "POST", headers: { "Content-Type": "application/json", Accept: "application/json" }, body: JSON.stringify(body) });
  const result = await response.json();
  if (!response.ok) {
    const message = result.error?.message ?? result.message ?? `Request failed (HTTP ${response.status})`;
    if (result.error?.code === "connector_unresolved" || result.error?.code === "connector_invalid") onConnector();
    if (create && (result.error?.code === "unavailable" || response.status >= 500)) throw new UnconfirmedCreate(`The creation outcome could not be confirmed. Refresh the Cell inventory before retrying. ${message}`);
    throw new Error(message);
  }
  return result;
}

// BlueprintStatus says when the Config's Blueprint reference is missing, incomplete or unreadable.
export function BlueprintStatus({ options }: { options: ConfigOptions }) {
  const { blueprintRef, blueprintValid, blueprint, blueprintScope } = options;
  return !blueprintRef ? <Notice tone="danger"><p>This config does not contain a Blueprint reference.</p></Notice> : !blueprintValid ? <Notice tone="danger"><p>The Blueprint reference is incomplete: {scopeLabel(blueprintScope)}</p></Notice> : blueprint.loading ? <p role="status">Checking referenced Blueprint…</p> : blueprint.error ? <Notice tone="danger" title={blueprint.error.code === "not_found" ? "Blueprint reference is missing" : "Blueprint could not be loaded"}><p>{blueprint.error.message}</p><p>Reference: {scopeLabel(blueprintScope)}</p></Notice> : null;
}

// TargetFields picks where the cell lands: the Config's realm and a space and stack.
export function TargetFields({ options, inventory, pending }: { options: ConfigOptions; inventory: InventoryResource; pending: boolean }) {
  const { ownRealm, ownSpace, ownStack, targetSpace, targetStack, spaceOptions, stackOptions, setPickedSpace, setPickedStack, stackMissing, changed } = options;
  return <>
    <div className="schema-fields">
      <p className="schema-field"><span>Realm</span><strong>{ownRealm}</strong></p>
      <TargetSelect label="Target space" value={targetSpace} options={spaceOptions} pinned={!!ownSpace} disabled={pending} onChange={value => { setPickedSpace(value); setPickedStack(undefined); changed(); }} />
      <TargetSelect label="Target stack" value={targetStack} options={stackOptions} pinned={!!ownStack} disabled={pending} onChange={value => { setPickedStack(value); changed(); }} />
    </div>
    {stackMissing && <Notice tone="danger"><p>The target Stack is not present in the loaded inventory.</p></Notice>}
    {inventory.data?.failures.length ? <Notice tone="warning"><p className="stale">Inventory is incomplete. Target scope may be unavailable.</p></Notice> : null}
  </>;
}

// ConnectorSection lists the Config's connectors with a method, identity and harness state to pick for this cell.
export function ConnectorSection({ options, pending }: { options: ConfigOptions; pending: boolean }) {
  const { metadata, detail, statuses, unresolved, pickedCount, team, secrets, overrides, methods, configStatuses, connectors, picks, setPicks, setMethodPicks, logins, setSaved, changed, previewStatus, offersState, stateChoice, setStateChoice, configState, state, keepsLoginNow, connectorsOpen, setConnectorsOpen } = options;
  if (!metadata || !detail.data || statuses.length === 0) return null;
  return <Disclosure className="cell-connectors" label="Connectors" title="Connectors" level={3} open={connectorsOpen} onToggle={setConnectorsOpen}
    summary={unresolved.length ? undefined : `${statuses.length} resolved${pickedCount ? `, ${pickedCount} picked for this cell` : ""}`}
    badge={unresolved.length ? <Badge tone="warning">Needs connector: {[...new Set(unresolved.map(connectorTitle))].join(", ")}</Badge> : undefined}><div className="disclosure-content">
    <p className="description">A method or identity picked here applies to this cell only.</p>
    {team && <p className="connector-team" role="note">This Config's identities are set by team <code>{team}</code>. A pick here still applies to this cell only.</p>}
    {secrets.error && <p className="stale">Identities could not be listed: {secrets.error.message}. Name a secret by hand instead.</p>}
    <ul className="state-list connector-status-list">{statuses.map(status => {
      const title = connectorTitle(status);
      const picked = overrides[status.connector];
      const methodPicked = methods[status.connector];
      const configStatus = configStatuses.find(item => item.connector === status.connector) ?? status;
      const choices = configStatus.method ? methodChoices(connectors.data?.find(item => item.name === status.connector)) : [];
      const flagged = unresolved.includes(status);
      return <li key={`${status.connector}:${status.component}`} aria-label={`${title} connector`}><div className="connector-status">
        <div className="connector-status-heading"><strong>{title}</strong> <Tag>{status.connector}</Tag>{status.method && <> <Tag className="mono-id">{status.method}</Tag></>} {picked || methodPicked ? <Badge tone="info">Picked for this cell</Badge> : <ConnectorStateBadge status={status} />}</div>
        {choices.length > 0 && <label className="schema-field"><span>Method</span><select className="select" aria-label={`${title} method`} value={methodPicked ?? configStatus.method} disabled={pending} onChange={event => { const next = event.target.value; setMethodPicks(old => ({ ...old, [status.connector]: next === configStatus.method ? undefined : next })); setPicks(old => ({ ...old, [status.connector]: undefined })); changed(); }}>{choices.map(method => <option key={method.name} value={method.name}>{method.name}{method.name === configStatus.method ? " (the Config's)" : ""}</option>)}</select><small>{methodPicked ? `${choices.find(method => method.name === methodPicked)?.description ?? ""} Used for this cell only; the Config uses ${configStatus.method}.` : choices.find(method => method.name === configStatus.method)?.description}</small></label>}
        {takesIdentity(status.delivery) ? <IdentitySelect label={`${title} identity`} identities={identitiesFor(secrets.data, status.connector)} value={picks[status.connector] ?? status.identity} extra={[status.identity]} emptyLabel={methodPicked ? "Use the default identity for this method" : status.identity ? "Use the Config's identity" : status.required ? "No identity — required" : "No identity"} disabled={pending} required={status.required} realm={metadata.realm} onChange={ref => { setPicks(old => ({ ...old, [status.connector]: ref })); changed(); }} help={methodPicked ? <>The {methodPicked} method resolves its identity from the Realm, Space or Stack defaults unless one is picked here; the preview shows which.</> : <>The Config resolves to: <StatusIdentity status={status} team={team} /></>} /> : keepsLogin(status) ? <LoginIdentitySelect label={`${title} login identity`} identities={loginIdentitiesFor(logins.data, status.connector)} value={picks[status.connector] ?? statusIdentity(status)} extra={[statusIdentity(status)]} emptyLabel="Use the Config's login identity" disabled={pending} host={hostSupport(metadata.labels)} onChange={ref => { setPicks(old => ({ ...old, [status.connector]: ref })); changed(); }} help={<>The Config resolves to: <StatusIdentity status={status} team={team} />. A login identity picked here becomes this cell's state volume. {sharedLoginNote}</>} /> : <p className="description"><StatusIdentity status={status} team={team} /></p>}
        <ConnectorWarning warning={previewStatus(status)?.warning} />
        {flagged && <p className="field-error" role="alert">{title} has no usable identity{status.message ? `: ${status.message}` : ""}. Pick one for this cell above, set a default, or pick one for the Config.</p>}
        {!methodPicked && status.state !== stateResolved && <ConnectorFixes status={status} connector={connectors.data?.find(item => item.name === status.connector)} config={detail.data!.metadata} identities={identitiesFor(secrets.data, status.connector)} logins={loginIdentitiesFor(logins.data, status.connector)} secrets={secrets.data} onChanged={() => { setSaved(value => value + 1); changed(); }} />}
      </div></li>;
    })}</ul>
    {offersState && <label className="schema-field"><span>Harness state</span><select className="select" aria-label="Harness state" value={stateChoice || configState} disabled={pending} onChange={event => { setStateChoice(event.target.value); changed(); }}>{harnessStates.map(item => <option key={item} value={item}>{item}{item === configState ? " (the Config's)" : ""}</option>)}</select><small>{(stateChoice || configState) === harnessEphemeral ? "Ephemeral: this cell mounts no state volume; the harness state directory lives and dies with the cell, and the cell authenticates from its Secret." : "Persistent: this cell mounts the Config's state volume, so sessions and settings survive the cell."}{state ? ` Used for this cell only; the Config uses ${configState || harnessPersistent}.` : ""}</small></label>}
    {!!configState && keepsLoginNow && <p className="description">Harness state is persistent: a method that keeps its login in the state volume cannot use ephemeral state.</p>}
  </div></Disclosure>;
}

export function EnvironmentSection({ options, pending }: { options: ConfigOptions; pending: boolean }) {
  const { env, setEnv, envCount, envOpen, setEnvOpen, changed } = options;
  return <Disclosure title="Environment overrides" level={3} summary={envCount ? `${envCount} set` : "None"} open={envOpen} onToggle={setEnvOpen}><div className="disclosure-content creation-form">
    <label className="schema-field"><span>Environment overrides</span><textarea className="textarea" value={env} disabled={pending} placeholder="KEY=VALUE, one per line" onChange={event => { setEnv(event.target.value); changed(); }} /><small>Values are redacted in the preview.</small></label>
  </div></Disclosure>;
}

export function AdvancedSection({ options, pending }: { options: ConfigOptions; pending: boolean }) {
  const { ignoreDiskPressure, setIgnoreDiskPressure, offersCleanSkills, cleanSkills, setCleanSkills, derivedCleanSkills, hostLogin, loginItem, advancedOpen, setAdvancedOpen, changed } = options;
  return <Disclosure title="Advanced" level={3} summary={[ignoreDiskPressure ? "Ignoring disk pressure" : "", offersCleanSkills && cleanSkills ? `CLEAN_SKILLS=${cleanSkills}` : ""].filter(Boolean).join(" · ") || "Defaults"} open={advancedOpen} onToggle={setAdvancedOpen}><div className="disclosure-content creation-form">
    <Checkbox checked={ignoreDiskPressure} disabled={pending} onChange={event => { setIgnoreDiskPressure(event.target.checked); changed(); }} label="Ignore disk pressure for this creation" />
    {offersCleanSkills && <label className="schema-field"><span>Clean kuke-* skills (CLEAN_SKILLS)</span><select className="select" aria-label="CLEAN_SKILLS" value={cleanSkills} disabled={pending} onChange={event => { setCleanSkills(event.target.value); changed(); }}>
      <option value="">Default ({derivedCleanSkills})</option>
      <option value="true">true</option>
      <option value="false">false</option>
    </select><small>true deletes every kuke-* skill in the login folder before installing the role's; false keeps other roles' kuke-* skills. The default follows the Config, else the login identity: false on this host's login, true on a standalone one.</small>
      {cleanSkillsWarning(cleanSkills || derivedCleanSkills, hostLogin, loginItem?.hostPath) && <small className="field-warning" role="note">{cleanSkillsWarning(cleanSkills || derivedCleanSkills, hostLogin, loginItem?.hostPath)}</small>}</label>}
  </div></Disclosure>;
}

// ConfigPreview is the preview of a cell from a Config, in its own panel.
export function ConfigPreview({ options }: { options: ConfigOptions }) {
  const { preview, setPreview, team, blueprint, blueprintValid, blueprintScope, metadata, scope, gitOpen, setGitOpen } = options;
  const review = useReviewScroll(preview);
  if (!preview || !metadata || !scope) return null;
  const git = groupGitValues(preview.values);
  return <PreviewPanel review={review} onHide={() => setPreview(undefined)}>
    <PreviewSummary document={preview.document} connectors={preview.connectors} />
    <SourceGroups values={preview.values} connectors={preview.connectors} team={team} sources={{
      blueprint: blueprint.data && blueprintValid ? <a className="resource-name" href={catalogLink("blueprints", blueprintScope)}>{blueprint.data.metadata.name}</a> : undefined,
      config: <a className="resource-name" href={catalogLink("configs", scope, true)}>{metadata.name}</a>,
      realm: preview.document.spec.realmId, space: preview.document.spec.spaceId, stack: preview.document.spec.stackId,
    }} />
    {(git.repos.length > 0 || git.defaults.length > 0) && <Disclosure title="Git identity per repository" level={3} open={gitOpen} onToggle={setGitOpen}><div className="disclosure-content"><SourceIdentities values={preview.values ?? []} /></div></Disclosure>}
    <PreviewDocument document={preview.document} label="Complete Cell preview" />
    {preview.digest && <p className="description">Render digest: <code>{preview.digest}</code></p>}
  </PreviewPanel>;
}

function ConfigCreation({ revision, inventory, configScope, onCreated }: { revision: number; inventory: InventoryResource; configScope?: string[]; onCreated: (cell: CellDoc, options: CreatedOptions) => void }) {
  const configs = useResource<CatalogDoc[]>("/catalog/configs", revision);
  const [query, setQuery] = useState("");
  const [selected, setSelected] = useState(configScope ? JSON.stringify(configScope) : "");
  // Opened from a Config, the form leads with a one-line summary of it; "Change" reveals the chooser (#1603).
  const [choosing, setChoosing] = useState(!configScope);
  const configRows = (configs.data ?? []).map(doc => ({ doc, scope: scopedName(doc.metadata) }));
  const filtered = configRows.filter(({ scope }) => scopeLabel(scope).toLowerCase().includes(query.toLowerCase()));
  const config = configRows.find(row => JSON.stringify(row.scope) === selected);
  const showChooser = choosing || (!configs.loading && !config);
  const options = useConfigOptions(revision, inventory, config?.doc.metadata);
  const { detail, blueprint, blueprintValid, blueprintScope, unresolved, ready, previewBlocked, preview, setPreview, setSaved, changed } = options;
  const [name, setName] = useState("");
  // Create starts the cell and attaches a terminal by default (#1603); input changes leave both alone.
  const [start, setStart] = useState(true);
  const [attach, setAttach] = useState(true);
  const [pending, setPending] = useState(false);
  const [stage, setStage] = useState<"preview" | "create">("preview");
  const [error, setError] = useState("");
  const { shown, report } = useFailureReport();
  async function submit(create: boolean) {
    if (!config || pending) return;
    setPending(true); setStage(create ? "create" : "preview"); setError("");
    try {
      const result = await requestConfigCell(create, options.request(name, create), () => setSaved(value => value + 1));
      if (create) onCreated(result as CellDoc, { start, attach: start && attach, shown: shown.current, warnings: responseWarnings(result) });
      else setPreview(result as Preview);
    } catch (failure) {
      const message = failure instanceof Error ? failure.message : "The request could not reach the web server.";
      const text = create && failure instanceof TypeError ? `The creation outcome could not be confirmed. Refresh the Cell inventory before retrying. ${message}` : message;
      const unconfirmed = failure instanceof TypeError || failure instanceof UnconfirmedCreate;
      const subject = name.trim() || config.doc.metadata.name;
      if (create) report({ message: text }, { key: `cell-create:${subject}`, title: `${createFailureTitle(unconfirmed)}: ${subject}` }, () => setError(text));
      else setError(text);
    }
    finally { setPending(false); }
  }
  const canCreate = !pending && ready && !previewBlocked;
  return <div className="creation-layout">
    <Section title="Config" label="Config" actions={config && !showChooser && <Button size="sm" onClick={() => setChoosing(true)}>Change</Button>}><div className="creation-form">
      {showChooser ? <>
        {configs.loading && <p role="status">Loading CellConfigs…</p>}{configs.error && <Notice tone="danger" title="CellConfigs unavailable"><p>{configs.error.message}</p>{configs.data && <p className="stale">Showing stale CellConfigs.</p>}</Notice>}
        <label className="schema-field"><span>Search CellConfigs</span><input className="input" type="search" value={query} placeholder="Name or full scope" onChange={event => setQuery(event.target.value)} /></label>
        <label className="schema-field"><span>CellConfig</span><select className="select" value={selected} onChange={event => { setSelected(event.target.value); options.reset(); setError(""); }}><option value="">Select a CellConfig…</option>{filtered.map(row => <option key={JSON.stringify(row.scope)} value={JSON.stringify(row.scope)}>{row.doc.metadata.name} — {scopeLabel(row.scope.slice(0, -1))}</option>)}</select></label>
        {!configs.loading && !configs.error && !configRows.length && <p className="description">No CellConfigs are available.</p>}
      </> : !config ? <p role="status">Loading CellConfigs…</p> : null}
      {config && <>
        {detail.loading && <p role="status">{detail.data ? "Refreshing CellConfig details…" : "Loading CellConfig details…"}</p>}{detail.error && <Notice tone="danger" title="CellConfig details unavailable"><p>{detail.error.message}</p>{detail.data && <p className="stale">Showing stale CellConfig details.</p>}</Notice>}
        {detail.data && <p className="config-summary">Config <a className="resource-name" href={catalogLink("configs", config.scope, true)}>{detail.data.metadata.name}</a> <span className="description">{scopeLabel(config.scope.slice(0, -1))}</span>{blueprint.data && blueprintValid && <> · Blueprint <a className="resource-name" href={catalogLink("blueprints", blueprintScope)}>{blueprint.data.metadata.name}</a> <span className="description">{scopeLabel(blueprintScope.slice(0, -1))}</span></>}</p>}
        {detail.data && <BlueprintStatus options={options} />}
      </>}
    </div></Section>
    {config && <>
      <Section title="Cell" label="Cell"><form className="creation-form" onSubmit={event => { event.preventDefault(); if (ready) void submit(false); }}>
        <label className="schema-field"><span>Cell name (optional)</span><input className="input" value={name} disabled={pending} onChange={event => { setName(event.target.value); changed(); }} /><small>Leave blank to let kukeon pick a name.</small></label>
        <TargetFields options={options} inventory={inventory} pending={pending} />
      </form></Section>
      <ConnectorSection options={options} pending={pending} />
      <EnvironmentSection options={options} pending={pending} />
      <AdvancedSection options={options} pending={pending} />
      {error && <Notice tone="danger"><p>{error}</p></Notice>}{pending && <p role="status">{stage === "create" ? "Creating cell…" : "Preparing preview…"}</p>}
      <ConfigPreview options={options} />
      {unresolved.length > 0 && <Notice tone="warning"><p className="field-error">Create is disabled until every required connector resolves: {[...new Set(unresolved.map(connectorTitle))].join(", ")}.</p></Notice>}
      <CreationActions start={start} attach={attach} onStart={setStart} onAttach={setAttach} pending={pending} hasPreview={!!preview} previewLabel="Preview cell" canPreview={!pending && ready} canCreate={canCreate} onPreview={() => void submit(false)} onCreate={() => void submit(true)} />
    </>}
  </div>;
}

// The Manual form's collapsed options are disclosures like the From Config form's (#1900); each row counts what is set.
const advancedContainerFields = containerFields.filter(field => field.advanced);
const manualCellAdvanced: Field[] = [...cellAdvanced, { key: "autoDelete", label: "Delete Cell after root exits", kind: "boolean" }];

// seed is what the Shell path carried over (#1854): the cell name and its one container.
function ManualCreation({ inventory, seed, onCreated }: { inventory: InventoryResource; seed?: ManualSeed; onCreated: (cell: CellDoc, options: CreatedOptions) => void }) {
  const realms = inventory.data?.rows[0] ?? [];
  const [model, setModel] = useState<FormValue>(() => ({ name: seed?.name ?? "", realm: "", space: "", stack: "", labels: {}, annotations: {}, spec: { containers: seed ? [{ ...emptyObject(containerFields), id: shellContainer, image: seed.image, command: seed.command, attachable: true }] : [], autoDelete: false, nestedCgroupRuntime: false, ignoreDiskPressure: false } }));
  const [advanced, setAdvanced] = useState(false);
  const [containerAdvanced, setContainerAdvanced] = useState<Record<number, boolean>>({});
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [preview, setPreview] = useState<Preview>();
  const [pending, setPending] = useState(false);
  const [stage, setStage] = useState<"preview" | "create">("preview");
  const [start, setStart] = useState(true);
  const [attach, setAttach] = useState(true);
  const [error, setError] = useState("");
  const { shown, report } = useFailureReport();
  const realm = String(model.realm ?? "");
  const spaces = (inventory.data?.rows[1] ?? []).filter(row => row.scope[0] === realm);
  const space = String(model.space ?? "");
  const stacks = (inventory.data?.rows[2] ?? []).filter(row => row.scope[0] === realm && row.scope[1] === space);
  const spec = model.spec as FormValue;
  const containers = (spec.containers as FormValue[] | undefined) ?? [];
  useEffect(() => {
    if (!inventory.data || model.realm) return;
    const target = defaultTarget(inventory.data.rows);
    if (target) setModel(old => old.realm ? old : { ...old, ...target });
  }, [inventory.data, model.realm]);
  const localErrors = useMemo(() => ({ ...fieldErrors({ name: model.name }, [{ key: "name", label: "Cell name", kind: "text", required: true }], "cell"), ...fieldErrors({ realm, space, stack: model.stack }, ["realm", "space", "stack"].map(key => ({ key, label: key, kind: "text" as const, required: true })), "cell"), ...fieldErrors({ containers }, [{ key: "containers", label: "Containers", kind: "objects", fields: containerFields.filter(field => field.required) }], "cell.spec") }), [model, realm, space, spec, containers]);
  function changeRoot(key: string, value: unknown) { setModel(old => setAt(old, key, value)); setPreview(undefined); setErrors({}); }
  function changeSpec(key: string, value: unknown) { setModel(old => setAt(old, "spec", setAt(old.spec as FormValue, key, value))); setPreview(undefined); setErrors({}); }
  function changeContainer(index: number, key: string, value: unknown) { changeSpec("containers", containers.map((container, i) => i === index ? setAt(container, key, value) : container)); }
  async function submit(create: boolean) {
    if (pending) return;
    // A create without a preview runs the same local validation a preview does (#1603).
    if ((!create || !preview) && Object.keys(localErrors).length) { setErrors(localErrors); return; }
    setPending(true); setStage(create ? "create" : "preview"); setError("");
    try {
      const payload = { name: String(model.name).trim(), realm, space, stack: String(model.stack ?? ""), labels: model.labels, annotations: model.annotations, spec };
      const response = await apiFetch(`/cells/manual/${create ? "create" : "preview"}`, { method: "POST", headers: { "Content-Type": "application/json", Accept: "application/json" }, body: JSON.stringify({ ...payload, ...(create && preview ? { preview: preview.preview } : {}) }) });
      const result = await response.json();
      if (!response.ok) {
        const message = result.error?.message ?? result.message ?? `Request failed (HTTP ${response.status})`;
        if (create && (result.error?.code === "unavailable" || response.status >= 500)) throw new UnconfirmedCreate(`The creation outcome could not be confirmed. Refresh the Cell inventory before retrying. ${message}`);
        throw new Error(message);
      }
      if (create) onCreated(result as CellDoc, { start, attach: start && attach, shown: shown.current });
      else setPreview(result as Preview);
    } catch (failure) {
      const message = failure instanceof Error ? failure.message : "The request could not reach the web server.";
      const text = create && failure instanceof TypeError ? `The creation outcome could not be confirmed. Refresh the Cell inventory before retrying. ${message}` : message;
      const unconfirmed = failure instanceof TypeError || failure instanceof UnconfirmedCreate;
      const subject = String(model.name).trim();
      if (create) report({ message: text }, { key: `cell-create:${subject}`, title: `${createFailureTitle(unconfirmed)}: ${subject}` }, () => setError(text));
      else setError(text);
    }
    finally { setPending(false); }
  }
  const review = useReviewScroll(preview);
  return <div className="creation-layout">
    <section className="section" aria-labelledby="manual-cell-title"><div className="section-heading"><h2 id="manual-cell-title">Build a cell specification</h2><div className="section-actions"><Tag>No Config or Blueprint</Tag></div></div><form className="section-body creation-form" onSubmit={event => { event.preventDefault(); void submit(false); }}>
      <p className="description manual-no-config" role="note">This form creates a cell without a Config: nothing stores its specification to edit or create it again. New → Shell creates a cell from a Config of its own.</p>
      <div className="schema-section"><h3>Basic cell configuration</h3><div className="schema-fields">
        <label className="schema-field" htmlFor="manual-name"><span>Cell name <b aria-label="required"> *</b></span><input id="manual-name" value={String(model.name)} disabled={pending} aria-invalid={!!errors["cell.name"]} aria-describedby={errors["cell.name"] ? "manual-name-error" : undefined} onChange={event => changeRoot("name", event.target.value)} />{errors["cell.name"] && <small id="manual-name-error" className="field-error">{errors["cell.name"]}</small>}</label>
        {/* Realm, Space and Stack on one row (#1953); a level that waits for the one above says so. */}
        <div className="scope-row">
        <label className="schema-field"><span>Realm <b aria-label="required"> *</b></span><select className="select" value={realm} disabled={pending} onChange={event => { changeRoot("realm", event.target.value); changeRoot("space", ""); changeRoot("stack", ""); }}><option value="">Select a Realm…</option>{realms.map(row => <option key={row.scope[0]}>{row.scope[0]}</option>)}</select>{errors["cell.realm"] && <small className="field-error">{errors["cell.realm"]}</small>}</label>
        <label className="schema-field"><span>Space <b aria-label="required"> *</b></span><select className="select" value={space} disabled={pending || !realm} onChange={event => { changeRoot("space", event.target.value); changeRoot("stack", ""); }}><option value="">Select a Space…</option>{spaces.map(row => <option key={row.scope[1]}>{row.scope[1]}</option>)}</select>{!realm && <small>Pick a realm first.</small>}{errors["cell.space"] && <small className="field-error">{errors["cell.space"]}</small>}</label>
        <label className="schema-field"><span>Stack <b aria-label="required"> *</b></span><select className="select" value={String(model.stack ?? "")} disabled={pending || !space} onChange={event => changeRoot("stack", event.target.value)}><option value="">Select a Stack…</option>{stacks.map(row => <option key={row.scope[2]}>{row.scope[2]}</option>)}</select>{!space && <small>Pick a space first.</small>}{errors["cell.stack"] && <small className="field-error">{errors["cell.stack"]}</small>}</label>
        </div>
      </div></div>
      <div className="schema-section"><h3>Metadata</h3><div className="schema-fields">{(["labels", "annotations"] as const).map(key => <FieldEditor key={key} field={{ key, label: key === "labels" ? "Labels" : "Annotations", kind: "map" }} value={model[key]} path={`cell.${key}`} errors={errors} disabled={pending} onChange={value => changeRoot(key, value)} />)}</div></div>
      <div className="schema-section"><div className="schema-section-heading"><h3>Workload containers</h3><button type="button" className={buttonClass({ size: "sm" })} disabled={pending} onClick={() => changeSpec("containers", [...containers, emptyObject(containerFields)])}>Add container</button></div><p className="description">Define workload containers only; kukeon adds its default root container unless one is marked as root.</p>
        {!containers.length && <p className="empty-state compact-empty">No workload containers added. kukeon will add its default root container when the Cell is created.</p>}
        {containers.map((container, index) => <section className="container-editor" key={index}><div className="schema-array-heading"><h4>Container {index + 1}{container.id ? ` · ${String(container.id)}` : ""}</h4><button type="button" className={buttonClass({ size: "sm" })} disabled={pending} onClick={() => changeSpec("containers", containers.filter((_, current) => current !== index))}>Remove container</button></div><div className="schema-fields">{containerFields.filter(field => !field.advanced).map(field => <FieldEditor key={field.key} field={field} value={container[field.key]} path={`cell.spec.containers.${index}.${field.key}`} errors={errors} disabled={pending} onChange={value => changeContainer(index, field.key, value)} />)}</div><Disclosure title="Advanced container fields" level={3} className="advanced-disclosure" summary={setSummary(advancedContainerFields, container)} open={!!containerAdvanced[index]} onToggle={open => setContainerAdvanced(old => ({ ...old, [index]: open }))}>{containerAdvanced[index] && <div className="disclosure-content schema-fields">{advancedContainerFields.map(field => <FieldEditor key={field.key} field={field} value={container[field.key]} path={`cell.spec.containers.${index}.${field.key}`} errors={errors} disabled={pending} onChange={value => changeContainer(index, field.key, value)} />)}</div>}</Disclosure></section>)}
      </div>
      <Disclosure title="Advanced Cell configuration" level={3} className="advanced-disclosure" summary={setSummary(manualCellAdvanced, spec)} open={advanced} onToggle={setAdvanced}>{advanced && <div className="disclosure-content schema-fields">{manualCellAdvanced.map(field => <FieldEditor key={field.key} field={field} value={spec[field.key]} path={`cell.spec.${field.key}`} errors={errors} disabled={pending} onChange={value => changeSpec(field.key, value)} />)}</div>}</Disclosure>
      {inventory.error && <Notice tone="danger"><p>Scope inventory could not be loaded: {inventory.error.message}</p></Notice>}{!!inventory.data?.failures.length && <Notice tone="warning"><p className="stale">Scope inventory is incomplete. Verify the selected target resources before creating.</p></Notice>}
      {Object.keys(errors).length > 0 && <Notice tone="danger"><p className="field-error">Fix the highlighted fields before previewing or creating.</p></Notice>}
    </form></section>
    {error && <Notice tone="danger"><p>{error}</p></Notice>}{pending && <p role="status">{stage === "create" ? "Creating cell…" : "Validating and preparing preview…"}</p>}
    {preview && <PreviewPanel review={review} onHide={() => setPreview(undefined)}>
      <PreviewSummary document={preview.document} />
      <p className="description">kukeon adds its default root container on creation unless one is defined; the created Cell shows the final specification.</p>
      <PreviewDocument document={preview.document} label="Complete manual Cell preview" />
    </PreviewPanel>}
    <CreationActions start={start} attach={attach} onStart={setStart} onAttach={setAttach} pending={pending} hasPreview={!!preview} previewLabel="Validate and preview cell" canPreview={!pending} canCreate={!pending} onPreview={() => void submit(false)} onCreate={() => void submit(true)} />
  </div>;
}

// The full form: the advanced page behind the New page's More options and Full specification (#1854).
export function NewCellPage({ revision, inventory, configScope, manual, onCreated }: { revision: number; inventory: InventoryResource; configScope?: string[]; manual?: ManualSeed; onCreated: (cell: CellDoc, options: CreatedOptions) => void }) {
  const [method, setMethod] = useState<"config" | "manual">(manual && !configScope ? "manual" : "config");
  return <>
    <div className="creation-method-switch"><Segmented label="Cell creation method" value={method} onChange={setMethod} options={[{ value: "config", label: "From Config" }, { value: "manual", label: "Manual" }]} /></div>
    {method === "config" ? <ConfigCreation key={JSON.stringify(configScope ?? [])} revision={revision} inventory={inventory} configScope={configScope} onCreated={onCreated} /> : <ManualCreation inventory={inventory} seed={manual} onCreated={onCreated} />}
  </>;
}
