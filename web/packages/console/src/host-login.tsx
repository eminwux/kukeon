import { useRef, useState, type ReactNode } from "react";
import { useModalDialog } from "@kukeon/ui";
import { sendJSON, toFailure } from "./connector-ui";
import type { Failure } from "./request";
import { hostChoiceSummary, type HostLogin, type HostLoginResult } from "./onboarding.mjs";

// The host login choice of Getting started (#1878): "Use this host's login" points the default agent
// template and majordomo of one harness at the login folder this host keeps (~/.claude, ~/.codex), the same
// change as `kuke team init --identity CONNECTOR=host`; "Log in separately" keeps their own logins. Neither
// is preselected, and host is sent only after the access warning is accepted in a dialog. A choice that
// reached only one team shows what changed and a retry.

export const hostLoginAPI = "/teams/host-login";
export type HostLoginMode = "host" | "standalone";

// The confirmation of a host choice: the access warning, accepted before the request is sent. usedBy says
// what will use the folder; heading and action name the step.
export function HostAccessDialog({ title, login, warning, onCancel, onAccept, usedBy, heading, action = "Use this host's login" }: {
  title: string;
  login: HostLogin;
  warning: string;
  onCancel: () => void;
  onAccept: () => void;
  usedBy?: ReactNode;
  heading?: string;
  action?: string;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [accepted, setAccepted] = useState(false);
  useModalDialog(dialog);
  return <dialog className="cell-action-dialog host-login-dialog" ref={dialog} aria-labelledby="host-login-dialog-title" aria-describedby="host-login-dialog-warning"
    onCancel={event => { event.preventDefault(); onCancel(); }}
    onClick={event => { if (event.target === event.currentTarget) onCancel(); }}>
    <form onSubmit={event => { event.preventDefault(); if (accepted) onAccept(); }}>
      <h2 id="host-login-dialog-title">{heading ?? `Use this host's ${title} login`}</h2>
      <dl className="cell-action-target">
        <dt>Login folder</dt><dd><code>{login.path}</code></dd>
        <dt>Used by</dt><dd>{usedBy ?? <>The default agent template and majordomo of {title}, through the login identity <code>{login.identity}</code>. Agents created before this keep their own login.</>}</dd>
      </dl>
      <p id="host-login-dialog-warning" className="scope-action-warning" role="note">{warning}</p>
      <label className="cell-action-acknowledgment">
        <input type="checkbox" checked={accepted} onChange={event => setAccepted(event.target.checked)} />
        I accept that agents can read and change this folder.
      </label>
      <div className="cell-action-dialog-buttons">
        <button type="button" onClick={onCancel}>Cancel</button>
        <button type="submit" disabled={!accepted}>{action}</button>
      </div>
    </form>
  </dialog>;
}

// HostLoginChoice is the login row of one harness whose login was found on this host, or whose agent
// template already uses this host's login (using). Found, it offers both choices; using, it says so and
// offers to log in separately instead, which points the template and majordomo back at their own logins.
// onSeparate is called when the user picks "Log in separately" before choosing host: the row then shows its
// usual login controls. One component holds the outcome across the switch, so a choice that reached only
// one team keeps its report and its Retry.
export function HostLoginChoice({ connector, title, login, using, path, warning, onSeparate, onChanged }: {
  connector: string;
  title: string;
  login?: HostLogin;
  using: boolean;
  path?: string;
  warning: string;
  onSeparate: () => void;
  onChanged: () => void;
}) {
  const [confirming, setConfirming] = useState(false);
  const { pending, result, error, choose, last } = useHostChoice(connector, onChanged);
  return <div className="host-login-choice" role="group" aria-label={`${title} login`}>
    {using ? <p className="description">Uses this host's login{path ? <> in <code>{path}</code></> : ""}.</p>
      : login && <p className="description">Found {login.login || "a login"} in <code>{login.path}</code>.</p>}
    <div className="host-login-actions">
      {!using && login && <button type="button" disabled={pending} onClick={() => setConfirming(true)}>Use this host's login</button>}
      <button type="button" className="subtle-button" disabled={pending} onClick={() => using ? void choose("standalone") : onSeparate()}>Log in separately</button>
    </div>
    <HostChoiceOutcome pending={pending} result={result} error={error} onRetry={() => void choose(last ?? "host")} />
    {confirming && login && <HostAccessDialog title={title} login={login} warning={warning} onCancel={() => setConfirming(false)}
      onAccept={() => { setConfirming(false); void choose("host"); }} />}
  </div>;
}

function useHostChoice(connector: string, onChanged: () => void) {
  const [last, setLast] = useState<HostLoginMode>();
  const [pending, setPending] = useState(false);
  const [result, setResult] = useState<HostLoginResult>();
  const [error, setError] = useState<Failure>();
  async function choose(mode: HostLoginMode) {
    setPending(true); setError(undefined); setResult(undefined); setLast(mode);
    try {
      const got = await sendJSON<HostLoginResult>(hostLoginAPI, { connector, mode, accept: mode === "host" });
      setResult(got);
      if (hostChoiceSummary(got).changed || got.linked) onChanged();
    } catch (caught) {
      setError(toFailure(caught));
    } finally { setPending(false); }
  }
  return { pending, result, error, choose, last };
}

function HostChoiceOutcome({ pending, result, error, onRetry }: { pending: boolean; result?: HostLoginResult; error?: Failure; onRetry: () => void }) {
  if (pending) return <p className="description" role="status">Applying the default and kuke teams…</p>;
  if (error) return <div className="error" role="alert"><strong>Login not changed</strong><p className="error-message">{error.message}</p></div>;
  if (!result) return null;
  const summary = hostChoiceSummary(result);
  if (!summary.failed) return <p className="description" role="status">{summary.lines.join("; ")}.</p>;
  return <div className="error host-login-partial" role="alert">
    <strong>The choice reached only part of the teams</strong>
    <ul>{summary.lines.map(line => <li key={line}>{line}</li>)}</ul>
    {result.error && <p className="error-message">{result.error}</p>}
    <button type="button" onClick={onRetry}>Retry</button>
  </div>;
}

// HostLinkOffer is New identity's offer of the login found on this host (#1878): it links the folder as the
// host login identity host-<connector>, assigned to nothing, as `kuke connector link` does. A Config, team
// or cell then selects it; only a role that declares spec.hostIdentity can use it.
export function HostLinkOffer({ connector, title, login, warning, linked, onLinked }: {
  connector: string;
  title: string;
  login: HostLogin;
  warning: string;
  // linked: the host login identity is already stored.
  linked: boolean;
  onLinked: (result: { name: string; realm: string; path: string; created: boolean }) => void;
}) {
  const [confirming, setConfirming] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<Failure>();
  async function link() {
    setPending(true); setError(undefined);
    try { onLinked(await sendJSON(`/connectors/${encodeURIComponent(connector)}/host-link`, { accept: true })); }
    catch (caught) { setError(toFailure(caught)); }
    finally { setPending(false); }
  }
  return <div className="host-login-choice host-link-offer" role="group" aria-label={`This host's ${title} login`}>
    <p className="description">Found {login.login || "a login"} in <code>{login.path}</code> on this host.{linked ? <> It is linked as <code>{login.identity}</code>.</> : " Link it instead of logging in again: cells that use it share this host's login."}</p>
    {!linked && <div className="host-login-actions"><button type="button" disabled={pending} onClick={() => setConfirming(true)}>{pending ? "Linking…" : "Link this host's login"}</button></div>}
    {error && <div className="error" role="alert"><strong>Not linked</strong><p className="error-message">{error.message}</p></div>}
    {confirming && <HostAccessDialog title={title} login={login} warning={warning} heading={`Link this host's ${title} login`} action="Link this host's login"
      usedBy={<>Nothing yet: it becomes the login identity <code>{login.identity}</code>, which a team, a Config or a cell can select. Only a role that declares <code>spec.hostIdentity</code> can use it.</>}
      onCancel={() => setConfirming(false)} onAccept={() => { setConfirming(false); void link(); }} />}
  </div>;
}
