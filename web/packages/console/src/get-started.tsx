import { Button, buttonClass } from "@kukeon/ui";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { LoginButton, identitiesLink, newIdentityLink } from "./connector-ui";
import { loginLoggedIn } from "./connectors.mjs";
import { InitializePrompt } from "./initialize";
import { homeLink, majordomoLink, newAgentLink } from "./routes";
import { useSettings } from "./settings";
import { takeReturned } from "./login-return";
import type { Onboarding } from "./use-onboarding";
import { HostLoginChoice } from "./host-login";
import { harnessState, hostChoiceOffered, hostLoginFor, nextStep, progress, requiredOpen, stepAgent, stepGit, stepInitialize, stepLogin, stepMajordomo, stepState, usesHostLogin, type Step } from "./onboarding.mjs";

// The Get started card of the Workbench (#1694): the first-run checklist. Its
// five steps are derived from data the UI already reads (onboarding.mjs,
// use-onboarding.ts) and nothing is stored in kukeond; only whether the card
// shows is kept, in this browser (showGetStarted, #1745). It shows until it is
// dismissed, also once every required step is done; the Profile switch and the
// user menu turn it back on. It is a focused checklist (#1921): one disclosure
// row per step (#1900), with only the step to do next open, and after a login
// started here ends, the Workbench returns to the card with that step focused.

// homePath is the route path of the Workbench: the actions that open another page return to it (#2008).
const homePath = "/";

// loginKept: the user acted in the Log in row (a login started there, or a login chosen there) in this page
// session (#2008). While another harness has no login yet, the done Log in row then stays open and the card
// does not fold to its strip, so the other harness can be set up next, in either order. A login started here
// unmounts the card, so this lives outside it, in memory only; closing the row, or Hide steps, forgets it.
let loginKept = false;
function keepLogin() { loginKept = true; }
function forgetLogin() { loginKept = false; }

// glanceWords words a harness state for the done Log in row's one-line glance.
const glanceWords: Record<string, string> = { "logged-in": "logged in", token: "uses a token", unknown: "login unknown" };

// keepActions keeps a done step's actions: the Log in step stays the place to log in to the other harness.
// glance is the muted line the closed row shows beside its title.
function StepRow({ step, next, open, onToggle, keepActions = false, glance, children }: {
  step: Step;
  next: boolean;
  open: boolean;
  onToggle: (open: boolean) => void;
  keepActions?: boolean;
  glance?: string;
  children?: ReactNode;
}) {
  const tone = step.done ? "ok" : step.kind === "required" ? "pending" : "stopped";
  return <li className={`get-started-step disclosure${step.done ? " is-done" : ""}${next ? " is-next" : ""}`} data-step={step.id} aria-current={next ? "step" : undefined} aria-label={`${step.title}: ${stepState(step)}`}>
    <details open={open} onToggle={event => { if (event.currentTarget.open !== open) onToggle(event.currentTarget.open); }}>
      <summary>
        <span className="get-started-title">{step.title}</span>
        {glance && <span className="get-started-glance">{glance}</span>}
        <span className={`state-badge tone-${tone}`}><span className="state-dot" aria-hidden="true" />{stepState(step)}</span>
      </summary>
      <div className="get-started-body">
        <p className="description">{step.description}</p>
        {(!step.done || keepActions) && children}
      </div>
    </details>
  </li>;
}

export function GetStarted({ onboarding, onChanged }: {
  onboarding: Onboarding;
  onChanged: () => void;
}) {
  const [settings, set] = useSettings();
  const active = settings.showGetStarted;
  const { items, ready, loading, teamsLoaded, harnesses, git, secrets, hostLogins, hostWarning } = onboarding;
  // Harnesses whose row the user switched to "Log in separately" (#1878).
  const [separate, setSeparate] = useState<Record<string, boolean>>({});
  const card = useRef<HTMLElement>(null);
  // Once every required step is done the card is its one-line strip (#1951); Show steps opens the rows again.
  const [expanded, setExpanded] = useState(false);
  const initialized = items.find(item => item.id === stepInitialize)?.done ?? false;
  const shown = active && teamsLoaded && (!initialized || ready);
  const next = nextStep(items);
  // The rows the user opened or closed, for this next step only: when the next step changes, the open set
  // resets, so a step done in place folds to its Done line and the new next step opens. Every change resets
  // it, also back to an earlier next step (a done step undone by a re-read), so toggles made the first time
  // that step was next do not come back (#1939). Kept in component state only, never stored.
  const [opened, setOpened] = useState<{ next: string; rows: Record<string, boolean> }>({ next, rows: {} });
  if (opened.next !== next) setOpened({ next, rows: {} });
  const rows = opened.next === next ? opened.rows : {};
  // Back from a login started here: bring the next step into view and focus its first action. It runs
  // once the re-read data says which step is next, and after the route change has focused the page heading,
  // so the step keeps the focus.
  useEffect(() => {
    if (!shown || loading) return undefined;
    const timer = window.setTimeout(() => {
      if (!takeReturned()) return;
      const row = card.current?.querySelector<HTMLElement>(".get-started-step.is-next");
      row?.scrollIntoView({ block: "nearest" });
      row?.querySelector<HTMLElement>("details[open] > .get-started-body :is(a, button)")?.focus();
    }, 0);
    return () => window.clearTimeout(timer);
  }, [shown, loading]);
  // An initialized host waits for the rest of its data, so the card does not flash steps it is about to tick.
  if (!shown) return null;
  const complete = ready && !requiredOpen(items).length;
  const step = (id: string) => items.find(item => item.id === id) as Step;
  const login = step(stepLogin);
  const states = harnesses.map(entry => ({ entry, state: harnessState(entry.connector, secrets, entry.login, entry.template) }));
  // The done Log in row stays open after the user acted in it while a harness still has no login (#2008).
  const keptOpen = loginKept && login.done && states.some(({ state }) => state === "none");
  const row = (id: string, children: ReactNode, { keepActions = false, glance }: { keepActions?: boolean; glance?: string } = {}) =>
    <StepRow step={step(id)} next={next === id} open={rows[id] ?? (id === next || (id === stepLogin && keptOpen))} keepActions={keepActions} glance={glance}
      onToggle={open => {
        if (id === stepLogin && !open) forgetLogin();
        setOpened(old => ({ next, rows: { ...(old.next === next ? old.rows : {}), [id]: open } }));
      }}>{children}</StepRow>;
  const glance = login.done ? states.map(({ entry, state }) => `${entry.connector.title || entry.connector.name} ${glanceWords[state] ?? "not logged in"}`).join(" · ") : undefined;
  const count = progress(items);
  // The count is of the required steps only (#1921), and says so.
  const badge = <span className="badge">{count.done} of {count.total} required</span>;
  const dismiss = <Button size="sm" onClick={() => set("showGetStarted", false)}>Dismiss</Button>;
  const left = items.filter(item => item.kind !== "required" && !item.done).length;
  const doneNote = <p className="get-started-complete" role="status">You are set up.{left ? ` ${left} more ${left === 1 ? "step is" : "steps are"} recommended or optional.` : ""}</p>;
  if (complete && !expanded && !keptOpen) return <section ref={card} className="panel get-started is-strip" aria-label="Get started">
    <div className="panel-heading"><h2>Get started</h2>{badge}{doneNote}<Button size="sm" aria-expanded={false} onClick={() => setExpanded(true)}>Show steps</Button>{dismiss}</div>
  </section>;
  return <section ref={card} className="panel get-started" aria-label="Get started">
    <div className="panel-heading"><h2>Get started</h2>{badge}{complete && <Button size="sm" aria-expanded onClick={() => { forgetLogin(); setExpanded(false); }}>Hide steps</Button>}{dismiss}</div>
    {complete && doneNote}
    <ol className="get-started-list">
      {row(stepInitialize, <div className="get-started-actions"><InitializePrompt onChanged={onChanged} /></div>)}
      {row(stepLogin, <div className="get-started-harnesses">{states.map(({ entry, state }) => {
        const { connector, login: identity } = entry;
        const title = connector.title || connector.name;
        const found = hostLoginFor(hostLogins, connector);
        // A login found on this host is offered beside a separate one, neither preselected (#1878).
        const choosing = !!found && hostChoiceOffered(entry, hostLogins) && !separate[connector.name];
        const badge = state === "logged-in" ? <span className="state-badge tone-ok get-started-harness-state"><span className="state-dot" aria-hidden="true" />Logged in</span>
          : state === "token" ? <span className="state-badge tone-ok get-started-harness-state"><span className="state-dot" aria-hidden="true" />Token</span>
          : state === "unknown" ? <span className="state-badge tone-unknown get-started-harness-state"><span className="state-dot" aria-hidden="true" />Unknown</span>
          : null;
        // The step's main action is a bordered button; a harness already logged in keeps Log in again small.
        const again = identity?.state === loginLoggedIn && !identity.session;
        return <div className="get-started-harness" key={connector.name} role="group" aria-label={title}>
          <span className="get-started-harness-name">{title}{badge && <> {badge}</>}</span>
          {usesHostLogin(entry) || choosing ? <HostLoginChoice connector={connector.name} title={title} login={found} using={usesHostLogin(entry)} path={identity?.hostPath} warning={hostWarning} onChanged={onChanged}
              onChosen={keepLogin}
              onSeparate={() => setSeparate(value => ({ ...value, [connector.name]: true }))} />
            : <div className="get-started-actions">
              {identity ? <LoginButton connector={connector.name} title={title} volume={identity.volume} state={identity.state} running={!!identity.session} method={identity.method || undefined} size={again ? "sm" : "md"} returnTo={homeLink()} onStarted={() => { keepLogin(); onChanged(); }} /> : <span className="description">{initialized ? "uses a token" : "after Initialize"}</span>}
              <a className="text-link" href={identitiesLink(connector.name)} aria-label={`Use a token for ${title}`}>Use a token</a>
            </div>}
        </div>;
      })}</div>, { keepActions: true, glance })}
      {row(stepGit, <div className="get-started-actions">{git ? <a className={buttonClass({})} href={newIdentityLink(git.name, undefined, undefined, homePath)}>New {git.title || git.name} identity</a> : <a className={buttonClass({})} href={identitiesLink()}>Identities</a>}</div>)}
      {row(stepMajordomo, <div className="get-started-actions"><a className={buttonClass({})} href={majordomoLink(homePath)}>Enable majordomo</a></div>)}
      {row(stepAgent, <div className="get-started-actions"><a className={buttonClass({})} href={newAgentLink()}>New agent</a></div>)}
    </ol>
  </section>;
}
