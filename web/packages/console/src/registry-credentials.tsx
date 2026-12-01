import { useEffect, useRef, useState, type FormEvent } from "react";
import { ErrorNotice, type Failure } from "./request";
import { useFailureReport, useNotify } from "./notifications";
import { RowAction, RowActions } from "@kukeon/ui";
import { apiFetch } from "@kukeon/api-client";
import { routeHref } from "./router";
import { resourceLink } from "./routes";

// RegistryCredential is the realm entry kuke serve returns (#1407, #1548): a
// server and the realm Secret holding its credential (#1741). The username and
// password live only in that Secret, so neither is read from the document.
export type RegistryCredential = { serverAddress?: string; secretRef?: { name: string; realm?: string } };

function serverLabel(server?: string): string {
  return server ? server : "Default (registry from image reference)";
}

// The form is rendered only when asked for: by Add credential, or by a row's edit icon for its server.
type FormMode = { mode: "closed" } | { mode: "adding" } | { mode: "replacing"; server: string };

// RegistryCredentialsPanel adds or replaces a realm's pull credential by
// server, matching `kuke create registry-credential`: the credential is stored
// as a Secret of the realm and the entry points at it. The token is
// write-only: it is held only while the form is filled, sent in the POST body,
// and cleared after every submission and when the form closes. There is no
// delete: an entry is removed by editing the realm's document.
export function RegistryCredentialsPanel({ realm, credentials, onSaved }: { realm: string; credentials: RegistryCredential[]; onSaved: () => void }) {
  const [form, setForm] = useState<FormMode>({ mode: "closed" });
  const [server, setServer] = useState("");
  const [username, setUsername] = useState("");
  const [token, setToken] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<Failure>();
  const { notify } = useNotify();
  const { report } = useFailureReport();
  const serverInput = useRef<HTMLInputElement>(null);
  const usernameInput = useRef<HTMLInputElement>(null);
  const addButton = useRef<HTMLButtonElement>(null);
  // The control that opened the form, which gets the focus back when the form closes.
  const opener = useRef<HTMLButtonElement>(null);
  const exists = credentials.some(cred => (cred.serverAddress ?? "") === server.trim());

  // The form is mounted, and a button disabled during a save enabled again, only after the render.
  useEffect(() => {
    if (form.mode === "adding") serverInput.current?.focus();
    else if (form.mode === "replacing") usernameInput.current?.focus();
    else if (opener.current) {
      (opener.current.isConnected ? opener.current : addButton.current)?.focus();
      opener.current = null;
    }
  }, [form]);

  function show(next: FormMode) {
    setForm(next);
    setServer(next.mode === "replacing" ? next.server : "");
    setUsername("");
    setToken("");
    setError(undefined);
  }
  function open(next: FormMode, control: HTMLButtonElement) {
    opener.current = control;
    show(next);
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (pending) return;
    const target = server.trim();
    if (!username.trim() || !token) {
      setError({ code: "invalid_request", message: !username.trim() ? "Username is required." : "Token is required." });
      return;
    }
    setPending(true);
    setError(undefined);
    const body = JSON.stringify({ server: target, username: username.trim(), password: token });
    setToken("");
    try {
      const response = await apiFetch(`/realms/${encodeURIComponent(realm)}/registry-credentials`, {
        method: "POST",
        headers: { Accept: "application/json", "Content-Type": "application/json" },
        body,
      });
      const result = await response.json().catch(() => ({}));
      if (!response.ok) throw result.error ?? { code: "http_error", message: `HTTP ${response.status}` };
      notify({ key: `registry-credential:${realm}`, tone: "success", message: `Saved credential for ${serverLabel(target)} (user ${result.username ?? username.trim()}).` });
      show({ mode: "closed" });
      onSaved();
    } catch (caught) {
      const failure = caught as Partial<Failure>;
      report({ code: failure.code ?? "unavailable", message: failure.message ?? "Request failed. Try again." }, { key: `registry-credential:${realm}`, title: `Credential not saved: ${serverLabel(target)}` }, setError);
    } finally {
      setPending(false);
    }
  }

  return <section className="panel registry-credentials" aria-label="Registry credentials">
    <div className="panel-heading"><h2>Registry credentials</h2><span className="badge">{credentials.length} configured</span><button ref={addButton} type="button" className="subtle-button" disabled={pending || form.mode === "adding"} onClick={event => open({ mode: "adding" }, event.currentTarget)}>Add credential</button></div>
    <div className="panel-body">
      <p className="description">Pull credentials for private registries. Each is stored as a Secret of the realm; tokens are write-only and never shown. Saving an entry for an existing server replaces it.</p>
      {credentials.length ? <table className="data-table"><thead><tr><th scope="col">Server</th><th scope="col">Secret</th><th scope="col"><span className="sr-only">Actions</span></th></tr></thead><tbody>
        {credentials.map(cred => <tr key={cred.serverAddress ?? ""}><td>{cred.serverAddress ? <code>{cred.serverAddress}</code> : serverLabel()}</td><td>{cred.secretRef ? <a className="resource-name" href={routeHref(`/secrets/${encodeURIComponent(cred.secretRef.realm || realm)}/${encodeURIComponent(cred.secretRef.name)}`)}>{cred.secretRef.name}</a> : <span className="description">None</span>}</td><td className="row-actions"><RowActions><RowAction icon="edit" label={`Replace credential for ${serverLabel(cred.serverAddress)}`} title="Replace credential" disabled={pending} onClick={event => open({ mode: "replacing", server: cred.serverAddress ?? "" }, event.currentTarget)} /></RowActions></td></tr>)}
      </tbody></table> : <p>No registry credentials are configured for this realm.</p>}
      <p className="description">A credential can be replaced but not deleted here. To remove an entry, <a className="text-link" href={resourceLink([realm], false, true)}>edit the realm's document</a>; its Secret is kept.</p>
      {form.mode !== "closed" && <><form className="registry-credential-form" aria-label="Add or replace registry credential" method="post" autoComplete="off" onSubmit={submit}>
        <label>Server (empty: from image reference)<input ref={serverInput} name="server" value={server} placeholder="ghcr.io" autoComplete="off" spellCheck={false} onChange={e => setServer(e.target.value)} /></label>
        <label>Username<input ref={usernameInput} name="username" value={username} required autoComplete="off" spellCheck={false} onChange={e => setUsername(e.target.value)} /></label>
        <label>Token<input name="token" type="password" value={token} required autoComplete="new-password" spellCheck={false} onChange={e => setToken(e.target.value)} /></label>
        <button type="submit" disabled={pending}>{pending ? "Saving…" : exists ? "Replace credential" : "Add credential"}</button>
        <button type="button" disabled={pending} onClick={() => show({ mode: "closed" })}>Cancel</button>
      </form>
      {error && <ErrorNotice error={error} />}</>}
    </div>
  </section>;
}
