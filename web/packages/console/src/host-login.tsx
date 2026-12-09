import { useRef, useState, type ReactNode } from "react";
import { Button, Checkbox, FactList, Notice, useModalDialog } from "@kukeon/ui";
import { LoginButton, sendJSON, toFailure } from "./connector-ui";
import { loginLoggedIn, type SecretRef } from "./connectors.mjs";
import type { Failure } from "./request";
import { hostChoiceSummary, type HostLogin, type HostLoginResult } from "./onboarding.mjs";

// The login choice of Getting started (#1878, #2008), per harness: "Use this host's login" points the default
// agent template and majordomo at the login folder this host keeps (~/.claude, ~/.codex), the same change as
// `kuke team init --identity CONNECTOR=host`, and is sent only after the access warning is accepted in a
// dialog; "Log in to kukeon" makes the kukeon choice (`--identity CONNECTOR=kukeon`: majordomo shares the
// agent template's own login, default-agent-<harness>-state) and then logs in to that login. Neither is
// preselected. A choice that reached only one team shows what changed and a retry.

export const hostLoginAPI = "/teams/host-login";
export type HostLoginMode = "host" | "kukeon" | "standalone";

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
      <FactList className="cell-action-target" facts={[
        { term: "Login folder", value: <code>{login.path}</code> },
        { term: "Used by", value: usedBy ?? <>The default agent template and majordomo of {title}, through the login identity <code>{login.identity}</code>. Agents created before this keep their own login.</> },
      ]} />
      <p id="host-login-dialog-warning" className="scope-action-warning" role="note">{warning}</p>
      <Checkbox className="cell-action-acknowledgment" checked={accepted} onChange={event => setAccepted(event.target.checked)} label="I accept that agents can read and change this folder." />
      <div className="cell-action-dialog-buttons">
        <Button onClick={onCancel}>Cancel</Button>
        <Button type="submit" variant="primary" disabled={!accepted}>{action}</Button>
      </div>
    </form>
  </dialog>;
}

// KukeonLogin is what "Log in to kukeon" logs in to: the agent template's own login identity (volume), its
// listed state and login method, and whether a login session runs on it.
export type KukeonLogin = { volume: Partial<SecretRef>; state?: string; running?: boolean; method?: string };

// HarnessLoginChoice is the login row of one harness with an agent template. It says which login the template
// uses — this host's (using), or the login found on this host (login) — and offers Use this host's login when
// one was found and is not in use, and Log in to kukeon: Log in again once the kukeon login holds a login and
// is in use, or Use the kukeon login when it holds one while this host's is in use. main draws the row's
// main action large. onChosen is called when a choice is sent. One component holds the outcome, so a choice
// that reached only one team keeps its report and its Retry.
export function HarnessLoginChoice({ connector, title, login, using, path, warning, kukeon, main, returnTo, extra, onChosen, onChanged }: {
  connector: string;
  title: string;
  login?: HostLogin;
  using: boolean;
  path?: string;
  warning: string;
  kukeon: KukeonLogin;
  main: boolean;
  returnTo: string;
  extra?: ReactNode;
  onChosen?: () => void;
  onChanged: () => void;
}) {
  const [confirming, setConfirming] = useState(false);
  const { pending, result, error, choose: send, last } = useHostChoice(connector, onChanged);
  const choose = (mode: HostLoginMode) => { onChosen?.(); return send(mode); };
  const kukeonReady = kukeon.state === loginLoggedIn;
  return <div className="host-login-choice" role="group" aria-label={`${title} login`}>
    {using ? <p className="description">Uses this host's login{path ? <> in <code>{path}</code></> : ""}.</p>
      : login && <p className="description">Found {login.login || "a login"} in <code>{login.path}</code>.</p>}
    <div className="host-login-actions get-started-actions">
      {!using && login && <Button size="sm" disabled={pending} onClick={() => setConfirming(true)}>Use this host's login</Button>}
      {using && kukeonReady ? <Button size="sm" disabled={pending} onClick={() => void choose("kukeon")}>Use the kukeon login</Button>
        : <LoginButton connector={connector} title={title} volume={kukeon.volume} state={using ? undefined : kukeon.state} running={!!kukeon.running} method={kukeon.method} idle="Log in to kukeon"
          size={main ? "md" : "sm"} disabled={pending} returnTo={returnTo} before={async () => !!await choose("kukeon")} onStarted={onChanged} />}
      {extra}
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
  // choose sends a choice and resolves to what it did, or undefined when it was refused.
  async function choose(mode: HostLoginMode): Promise<HostLoginResult | undefined> {
    setPending(true); setError(undefined); setResult(undefined); setLast(mode);
    try {
      const got = await sendJSON<HostLoginResult>(hostLoginAPI, { connector, mode, accept: mode === "host" });
      setResult(got);
      if (hostChoiceSummary(got).changed || got.linked) onChanged();
      return got;
    } catch (caught) {
      setError(toFailure(caught));
      return undefined;
    } finally { setPending(false); }
  }
  return { pending, result, error, choose, last };
}

function HostChoiceOutcome({ pending, result, error, onRetry }: { pending: boolean; result?: HostLoginResult; error?: Failure; onRetry: () => void }) {
  if (pending) return <p className="description" role="status">Applying the default and kuke teams…</p>;
  if (error) return <Notice tone="danger" title="Login not changed"><p className="error-message">{error.message}</p></Notice>;
  if (!result) return null;
  const summary = hostChoiceSummary(result);
  if (!summary.failed) return <p className="description" role="status">{summary.lines.join("; ")}.</p>;
  return <div className="host-login-partial"><Notice tone="danger" title="The choice reached only part of the teams" action={<Button size="sm" onClick={onRetry}>Retry</Button>}>
    <ul>{summary.lines.map(line => <li key={line}>{line}</li>)}</ul>
    {result.error && <p className="error-message">{result.error}</p>}
  </Notice></div>;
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
    {!linked && <div className="host-login-actions"><Button size="sm" busy={pending} onClick={() => setConfirming(true)}>{pending ? "Linking…" : "Link this host's login"}</Button></div>}
    {error && <Notice tone="danger" title="Not linked"><p className="error-message">{error.message}</p></Notice>}
    {confirming && <HostAccessDialog title={title} login={login} warning={warning} heading={`Link this host's ${title} login`} action="Link this host's login"
      usedBy={<>Nothing yet: it becomes the login identity <code>{login.identity}</code>, which a team, a Config or a cell can select. Only a role that declares <code>spec.hostIdentity</code> can use it.</>}
      onCancel={() => setConfirming(false)} onAccept={() => { setConfirming(false); void link(); }} />}
  </div>;
}
