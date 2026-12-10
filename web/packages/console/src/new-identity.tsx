import { useEffect, useState, type FormEvent } from "react";
import { Button, Checkbox, FactList, Notice, Stepper, Tag, buttonClass } from "@kukeon/ui";
import { HeadingActions } from "./page-heading";
import { ErrorNotice, useResource, type Failure } from "./request";
import { useFailureReport, useNotify } from "./notifications";
import type { InventoryResource } from "./inventory";
import { IdentityForm, ScopePicker, ScopeRadio, connectorAPI, identitiesLink, identityPageLink, newIdentityLink, sendJSON, toFailure, useStartLogin } from "./connector-ui";
import {
  connectorLevels, defaultScopeName, importPayload, loginBody, loginIdentitiesFor, loginMethods, loginNameError, refKey, scopeAt, scopeFromParts, scopeLevel, scopeLevels, scopeParts, sharedLoginNote,
} from "./connectors.mjs";
import type { Connector, ImportForm, ImportResult, Scope } from "./connectors.mjs";
import { kindHost, kindImport, kindLogin, kindSecret, kindType, wizardStart } from "./identity-types.mjs";
import type { TypeCard } from "./identity-types.mjs";
import { navigate, routeHref } from "./router";
import { homeLink } from "./routes";
import { markReturned } from "./login-return";
import { HostLinkOffer } from "./host-login";
import { hostLoginFor, type HostLogin } from "./onboarding.mjs";

// The New identity wizard (#1812), #/identities/new: step 1 picks what to add — a card per login method,
// this host's login, token or key method, git Secret type and import, built from the connector catalog
// alone — and step 2 is
// that type's form. The historical #/identities/<name>/new-identity and …/new-login open it on their
// connector. Secret material lives only in step 2's form: leaving the step unmounts it.

// leave goes to the page the wizard was opened from (#2008), once the identity is created; back on the
// Workbench, the Get started card focuses its next step.
function leave(href: string) {
  if (href === homeLink()) markReturned();
  navigate(href);
}

function firstRealm(inventory: InventoryResource): string {
  const realms = inventory.data?.rows[0] ?? [];
  return (realms.find(row => row.scope[0] === defaultScopeName) ?? realms[0])?.scope[0] ?? "";
}
// useScope holds a scope picker's value, starting on the linked scope or, once the inventory arrives, on a
// Realm.
export function useScope(inventory: InventoryResource, initial: Scope | undefined): [Scope, (scope: Scope) => void] {
  const [scope, setScope] = useState<Scope>(initial ?? { realm: "" });
  const fallback = firstRealm(inventory);
  useEffect(() => { if (!scope.realm && fallback) setScope({ realm: fallback }); }, [scope.realm, fallback]);
  return [scope, setScope];
}

// ImportFromHost runs the server's import of a git-delivered connector's identity (#1591): the SSH key and
// git configuration of the account running `kuke serve`, stored as one identity — the same import as
// `kuke connector import git`. Only paths and readable fields come back. Its realm is asked only when the
// host has more than one.
// done, when set, is the page to go to once the identity is stored, instead of showing what was imported.
export function ImportFromHost({ connector, inventory, done, onChanged }: { connector: Connector; inventory: InventoryResource; done?: string; onChanged: () => void }) {
  const title = connector.title || connector.name;
  const [scope, setScope] = useScope(inventory, undefined);
  // "Make it the Realm default" starts ticked; unticked, the import sets no default.
  const [form, setForm] = useState<Omit<ImportForm, "realm">>({ hosts: "", name: "", key: "", passphraseFile: "", makeDefault: true });
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<Failure>();
  const [result, setResult] = useState<ImportResult>();
  const { notify } = useNotify();
  const { shown, report } = useFailureReport();
  const realms = inventory.data?.rows[0] ?? [];
  const set = (next: Partial<typeof form>) => { setForm(old => ({ ...old, ...next })); setError(undefined); };
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (pending) return;
    setPending(true); setError(undefined); setResult(undefined);
    try {
      const imported = await sendJSON<ImportResult>(connectorAPI(connector.name, "import"), importPayload({ ...form, realm: scope.realm }));
      setResult(imported);
      const stored = imported.secrets.find(secret => secret.name === imported.name)?.action === "updated" ? "updated" : "imported";
      notify({ key: `identity-import:${connector.name}`, tone: "success", message: `${title} identity ${imported.name} ${stored} in ${imported.realm}${imported.default ? `; it is now the ${imported.realm} default` : ""}.` });
      onChanged();
      if (done && shown.current) leave(done);
    } catch (caught) { report(toFailure(caught), { key: `identity-import:${connector.name}`, title: `${title} identity not imported` }, setError); }
    finally { setPending(false); }
  }
  return <form className="creation-form identity-form connector-import" aria-label={`Import ${title} identity from host`} method="post" autoComplete="off" onSubmit={submit}>
    <p className="description">Reads the SSH key and global git configuration of the account running <code>kuke serve</code> and stores them as one {title} identity: an SSH key identity when a key is found, else an author-only one. Rerunning updates it in place. Key material goes to the daemon only — it is never shown here.</p>
    {realms.length > 1 && <ScopePicker label="Import" inventory={inventory} levels={[scopeLevels[0]]} value={scope} disabled={pending} onChange={setScope} />}
    <div className="schema-fields">
      <label className="schema-field"><span>Hosts</span><input value={form.hosts} placeholder="github.com" disabled={pending} autoComplete="off" spellCheck={false} onChange={event => set({ hosts: event.target.value })} /><small>Comma-separated hosts or URL prefixes the key authenticates.</small></label>
      <label className="schema-field"><span>Identity name</span><input value={form.name} placeholder="git-ssh, or git-author without a key" disabled={pending} autoComplete="off" spellCheck={false} onChange={event => set({ name: event.target.value })} /></label>
      <label className="schema-field"><span>Key</span><input value={form.key} placeholder=".ssh/id_ed25519" disabled={pending} autoComplete="off" spellCheck={false} onChange={event => set({ key: event.target.value })} /><small>A file in the server account's home directory. Empty: the key git signs with, else id_ed25519, id_ecdsa, id_rsa.</small></label>
      <label className="schema-field"><span>Passphrase file</span><input value={form.passphraseFile} placeholder=".ssh/passphrase" disabled={pending} autoComplete="off" spellCheck={false} onChange={event => set({ passphraseFile: event.target.value })} /><small>For a passphrase-protected key: a file in the server account's home directory.</small></label>
      <Checkbox checked={form.makeDefault !== false} disabled={pending} onChange={event => set({ makeDefault: event.target.checked })} label="Make it the Realm default" />
    </div>
    <div className="form-actions"><Button type="submit" variant="primary" disabled={!scope.realm} busy={pending}>{pending ? "Importing…" : "Import identity"}</Button></div>
    {error && <ErrorNotice error={error} kind="Identity" />}
    {result && <div className="connector-import-result" role="status" aria-label="Imported identity">
      <FactList facts={[
        { term: "Identity", value: <><a className="resource-name" href={identityPageLink(connector.name, "identity", { name: result.name, realm: result.realm })}><code>{result.name}</code></a> <span className="description">{result.realm}</span> <Tag>{result.type}</Tag></> },
        { term: "Read from", value: <>{result.home}{result.keyPath ? <> — key <code>{result.keyPath}</code></> : <> — no SSH key: author-only</>}</> },
        ...Object.keys(result.identity).length > 0 ? [{ term: "Fields", value: <span className="tag-list">{Object.entries(result.identity).map(([name, value]) => <Tag className="label-badge" key={name}>{name}: {value}</Tag>)}</span> }] : [],
        ...result.default ? [{ term: "Realm default", value: <>{result.default.identity?.name}{result.default.previous && result.default.previous.name !== result.default.identity?.name && <> (replaces <code>{result.default.previous.name}</code>)</>}</> }] : [],
      ]} />
      {!!result.notes?.length && <ul className="description">{result.notes.map(note => <li key={note}>{note}</li>)}</ul>}
    </div>}
  </form>;
}

// useHostLinked is what follows a host login linked from New identity (#1878, #1909): a notification, the
// identities reloaded, and the new identity's page (or done), unless the person has left the wizard.
function useHostLinked(connector: Connector, onChanged: () => void, done?: string) {
  const title = connector.title || connector.name;
  const { notify } = useNotify();
  const { shown } = useFailureReport();
  return (result: { name: string; realm: string; path: string; created: boolean }) => {
    notify({ key: `host-link:${connector.name}`, tone: "success", message: result.created ? `Linked ${result.path} as ${title} login identity ${result.name}.` : `${title} login identity ${result.name} already points at ${result.path}.` });
    onChanged();
    if (shown.current) leave(done ?? identityPageLink(connector.name, kindLogin, { name: result.name, realm: result.realm }));
  };
}

// HostLoginStep is step 2 of Use this host's login (#1909): what detection found for the connector in the
// home of the account running kuke serve. Found and not linked, HostLinkOffer links it once the access
// warning is accepted; already linked, it names the identity; not found, it says why and how to link a
// folder anyway, instead of hiding the option.
function HostLoginStep({ connector, logins, back, done, onChanged }: { connector: Connector; logins: unknown[] | undefined; back: string; done?: string; onChanged: () => void }) {
  const title = connector.title || connector.name;
  const detected = useResource<{ logins: HostLogin[]; warning: string }>("/connectors/host-logins", 0);
  const onLinked = useHostLinked(connector, onChanged, done);
  const entry = detected.data?.logins?.find(item => item?.connector === connector.name);
  const found = hostLoginFor(detected.data?.logins, connector);
  const linked = entry?.identity ? loginIdentitiesFor(logins, connector.name).find(item => item.host === true && item.volume.name === entry.identity) : undefined;
  let body;
  if (detected.error) body = <Notice tone="danger" title={`This host's ${title} login could not be checked`}><p className="error-message">{detected.error.message}</p></Notice>;
  else if (!detected.data) body = <p className="description" role="status">Looking for this host's {title} login…</p>;
  else if (linked) body = <div className="host-login-choice host-link-offer" role="group" aria-label={`This host's ${title} login`}>
    <p className="description">This host's {title} login{linked.hostPath ? <> in <code>{linked.hostPath}</code></> : ""} is already linked as the login identity <a className="resource-name" href={identityPageLink(connector.name, kindLogin, linked.volume)}><code>{linked.volume.name}</code></a>.</p>
  </div>;
  else if (found) body = <HostLinkOffer connector={connector.name} title={title} login={found} warning={detected.data.warning ?? ""} linked={false} onLinked={onLinked} />;
  else body = <div className="host-login-choice host-link-offer" role="group" aria-label={`This host's ${title} login`}>
    <p className="description">No {title} login to link was found on this host: {entry?.reason || "detection reported nothing for this connector"}.</p>
    <p className="description">Log in to {title} on this host as the account running <code>kuke serve</code>, then come back here, or link a login folder elsewhere on this host with <code>kuke connector link {connector.name} --path &lt;folder&gt;</code>.</p>
  </div>;
  return <>
    <p className="description">A host login identity is the login folder this host keeps for {title}, shared with you and every cell that uses it; kukeon keeps no copy. Only a role that declares <code>spec.hostIdentity</code> can use it.</p>
    {body}
    <div className="form-actions"><a className={buttonClass({})} href={back}>Cancel</a></div>
  </>;
}

// LoginIdentityForm creates a login identity (#1685): a name and where cells can use it, with Create and log
// in — the identity cell's terminal — or Create without logging in, which opens the new identity's page.
// The login method is sent only when the connector has several, as before.
function LoginIdentityForm({ connector, method: initialMethod, logins, scope, setScope, inventory, back, done, onChanged }: { connector: Connector; method: string; logins: unknown[] | undefined; scope: Scope; setScope: (scope: Scope) => void; inventory: InventoryResource; back: string; done?: string; onChanged: () => void }) {
  const title = connector.title || connector.name;
  const methods = loginMethods(connector);
  const [name, setName] = useState("");
  const [method, setMethod] = useState(initialMethod);
  const [pending, setPending] = useState("");
  const [error, setError] = useState<Failure>();
  const { notify } = useNotify();
  const { shown, report } = useFailureReport();
  const onLinked = useHostLinked(connector, onChanged, done);
  const startLogin = useStartLogin();
  const problem = loginNameError(name);
  const sent = methods.length > 1 ? method || undefined : undefined;
  const taken = loginIdentitiesFor(logins, connector.name).some(item => refKey(item.volume) === refKey({ name: name.trim(), ...scope }));
  // A login found on this host is offered as a host login identity (#1878).
  const detected = useResource<{ logins: HostLogin[]; warning: string }>("/connectors/host-logins", 0);
  const found = hostLoginFor(detected.data?.logins, connector);
  const linked = !!found && loginIdentitiesFor(logins, connector.name).some(item => item.host === true && item.volume.name === found.identity);
  async function create(event: FormEvent, login: boolean) {
    event.preventDefault();
    if (pending) return;
    if (problem || !scope.realm) { setError({ code: "invalid_request", message: problem || "Choose where the login identity is stored." }); return; }
    setPending(login ? "login" : "create"); setError(undefined);
    try {
      // The login comes back to the new identity's page, or done, when it ends.
      if (login) await startLogin(connector.name, { name: name.trim(), ...scope }, sent, { title, returnTo: done ?? identityPageLink(connector.name, kindLogin, { name: name.trim(), ...scope }) });
      else {
        await sendJSON(connectorAPI(connector.name, "logins"), loginBody(name, scope, sent));
        notify({ key: `login-identity:${connector.name}:${name.trim()}`, tone: "success", message: `${title} login identity ${name.trim()} created in ${scopeParts(scope).join(" / ")}.` });
        if (shown.current) leave(done ?? identityPageLink(connector.name, kindLogin, { name: name.trim(), ...scope }));
      }
      onChanged();
    } catch (caught) { report(toFailure(caught), { key: `login-identity:${connector.name}:${name.trim()}`, title: `${title} login identity not created: ${name.trim()}` }, setError); }
    finally { setPending(""); }
  }
  return <form className="creation-form identity-form" aria-label={`New ${title} login identity`} method="post" autoComplete="off" onSubmit={event => void create(event, true)}>
    <p className="description">A login identity is a Volume tagged <code>{connector.name}</code>: the harness keeps its login in its state directory, and that directory is the Volume. <strong>Create and log in</strong> opens a short-lived identity cell that mounts only that Volume and runs the {title} login; the cell is deleted when the login ends. Only whether a login is present is shown — never the login itself. {sharedLoginNote}</p>
    {found && <HostLinkOffer connector={connector.name} title={title} login={found} warning={detected.data?.warning ?? ""} linked={linked} onLinked={onLinked} />}
    <ScopeRadio label="Identity" connector={connector} inventory={inventory} value={scope} disabled={!!pending} onChange={setScope} />
    <div className="schema-fields">
      <label className="schema-field"><span>Login identity name<b aria-label="required"> *</b></span><input value={name} placeholder="personal" disabled={!!pending} autoComplete="off" spellCheck={false} aria-invalid={(!!name && !!problem) || undefined} onChange={event => { setName(event.target.value); setError(undefined); }} /><small>{taken ? "A login identity of this name already exists here: logging in logs in to it again." : "The Volume's name. It is created retained, so it outlives a purge of its scope."}</small></label>
      {methods.length > 1 && <label className="schema-field"><span>Login method</span><select className="select" aria-label={`${title} login method`} value={method} disabled={!!pending} onChange={event => setMethod(event.target.value)}>{methods.map(item => <option key={item.name} value={item.name}>{item.name}</option>)}</select></label>}
    </div>
    <div className="form-actions">
      {/* Enter submits the form, so the primary action is the submit (docs/web-ui-design.md). */}
      <Button type="submit" variant="primary" disabled={(!!pending && pending !== "login") || !scope.realm || !name.trim()} busy={pending === "login"}>{pending === "login" ? "Starting…" : "Create and log in"}</Button>
      <Button disabled={(!!pending && pending !== "create") || !scope.realm || !name.trim()} busy={pending === "create"} onClick={event => void create(event, false)}>{pending === "create" ? "Creating…" : "Create without logging in"}</Button>
      <a className={buttonClass({})} href={back}>Cancel</a>
    </div>
    {error && <ErrorNotice error={error} kind="Identity" />}
  </form>;
}

// Configure is step 2: the form of the picked type, storing on the wizard's scope. done is the page to go to
// once the identity is created, instead of its own page.
function Configure({ card, connector, target, logins, secrets, inventory, back, done, onChanged }: { card: TypeCard; connector: Connector; target: Scope | undefined; logins: unknown[] | undefined; secrets: unknown[] | undefined; inventory: InventoryResource; back: string; done?: string; onChanged: () => void }) {
  const title = connector.title || connector.name;
  const levels = connectorLevels(connector);
  // A linked scope is preset as deep as it goes, down to the deepest level the connector stores at.
  const depth = target ? scopeLevels.indexOf(scopeLevel(target)) : 0;
  const preset = [...levels].reverse().find(level => scopeLevels.indexOf(level) <= depth) ?? levels[0];
  const [store, setStore] = useScope(inventory, target && scopeAt(target, preset));
  // Only a scope the user picks starts the form over. The Realm useScope fills in once the inventory arrives
  // does not: it would drop a token already pasted.
  const [picked, setPicked] = useState("");
  const storable = !!store.realm && levels.includes(scopeLevel(store));
  if (card.kind === kindImport) return <ImportFromHost connector={connector} inventory={inventory} done={done} onChanged={onChanged} />;
  if (card.kind === kindHost) return <HostLoginStep connector={connector} logins={logins} back={back} done={done} onChanged={onChanged} />;
  if (card.kind === kindLogin) return <LoginIdentityForm connector={connector} method={card.method ?? ""} logins={logins} scope={store} setScope={setStore} inventory={inventory} back={back} done={done} onChanged={onChanged} />;
  return <>
    <ScopeRadio label="Identity" connector={connector} inventory={inventory} value={store} onChange={scope => { setStore(scope); setPicked(scopeParts(scope).join("/")); }} />
    {store.realm && !storable && <p className="field-error" role="alert">{title} identities are stored at {levels.join(" or ")} level.</p>}
    <IdentityForm key={`new:${picked}`} connector={connector} scope={store} secrets={secrets} method={card.method} secretType={card.secretType} heading={false}
      onSaved={(ref, shown) => { onChanged(); if (shown) leave(done ?? identityPageLink(connector.name, "identity", ref)); }} onCancel={() => navigate(back)} />
  </>;
}

export function NewIdentityWizard({ connectors, filter, type, action, target, returnTo, logins, secrets, inventory, onChanged }: {
  connectors: Connector[];
  filter: string | undefined;
  type: string | undefined;
  action: string | undefined;
  target: string[] | undefined;
  // returnTo, a route path, is the page the wizard goes back to once the identity is created, and on Cancel
  // (#2008): Get started's New git identity returns to Get started.
  returnTo?: string;
  logins: unknown[] | undefined;
  secrets: unknown[] | undefined;
  inventory: InventoryResource;
  onChanged: () => void;
}) {
  const scope: Scope | undefined = target?.length ? scopeFromParts(target) : undefined;
  const known = !!filter && connectors.some(item => item.name === filter);
  const start = wizardStart(connectors, { filter, type, action });
  const done = returnTo ? routeHref(returnTo) : undefined;
  const back = done ?? identitiesLink(known ? filter : undefined);
  // Back to step 1 keeps what the wizard was opened on: its filter, a connector it was restricted to, the scope
  // and the page to return to.
  const restrict = start.connector && start.connector !== filter ? start.connector : undefined;
  const stepOne = newIdentityLink(known ? filter : undefined, scope, restrict, returnTo);
  const pick = (card: TypeCard) => newIdentityLink(known ? filter : undefined, scope, card.id, returnTo);
  const card = start.step === 2 ? start.card : undefined;
  const connector = card ? connectors.find(item => item.name === card.connector) : undefined;
  const title = connector ? connector.title || connector.name : "";
  // Step 1 is done once a type is picked, and can be revisited (#1953).
  const steps = <Stepper label="Steps" steps={[
    { label: "Type", state: card ? "done" : "current", onSelect: card ? () => navigate(stepOne) : undefined },
    { label: "Configure", state: card ? "current" : "todo" },
  ]} />;
  return <>
    <HeadingActions back={<a className="page-back" href={back}>{done ? "← Back" : "← Back to Identities"}</a>} />
    <section className="wizard new-identity-wizard" aria-label="New identity wizard">
      {steps}
      <div className="wizard-heading"><h2>{card ? `${title} · ${card.heading}` : "What do you want to add?"}</h2>{card && <a className={buttonClass({})} href={stepOne}>Back</a>}</div>
      <div className="wizard-body creation-form">
        {card && connector ? <>
          {card.description && <p className="description">{card.description}{card.note && <> — {card.note}.</>}</p>}
          <Configure key={card.id} card={card} connector={connector} target={scope} logins={logins} secrets={secrets} inventory={inventory} back={back} done={done} onChanged={onChanged} />
        </> : start.groups.length ? <div className="identity-types" role="group" aria-label="What do you want to add?">
          {/* A list grouped by connector: each row a plain name, its method in monospace beside it (#1953). */}
          {start.groups.map(group => <div key={group.connector} className="identity-type-group" role="group" aria-label={group.title}>
            <h3>{group.title}</h3>
            <ul className="identity-choices">{group.cards.map(item => <li key={item.id}><a className="identity-choice" href={pick(item)} aria-label={`${item.heading}${item.description ? ` ${item.description}` : ""}`}>
              <span className="identity-choice-title"><strong>{cardName(item)}</strong>{cardMethod(item) && <code>{cardMethod(item)}</code>}</span>
              {item.description && <span className="description">{item.description}</span>}
              {item.note && <span className="description identity-choice-note">{item.note}</span>}
            </a></li>)}</ul>
          </div>)}
        </div> : <Notice tone="danger" title="Nothing to add"><p>{filter && !known ? <>No connector named {filter} is defined. </> : <>No connector takes an identity. </>}<a className="text-link" href={identitiesLink()}>Back to Identities</a></p></Notice>}
        {!card && <div className="form-actions"><a className={buttonClass({})} href={back}>Cancel</a></div>}
      </div>
    </section>
  </>;
}

// cardName is a step 1 row's plain name, and cardMethod the method shown in monospace beside it.
function cardName(card: TypeCard): string {
  return card.kind === kindLogin ? "Log in" : card.kind === kindSecret ? "Token or key" : card.heading;
}
function cardMethod(card: TypeCard): string {
  return card.kind === kindLogin || card.kind === kindSecret ? card.method ?? "" : card.kind === kindType ? card.secretType ?? "" : "";
}
