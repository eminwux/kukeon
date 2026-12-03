import { useEffect, useRef, useState, type ReactNode } from "react";
import { LoginButton, identitiesLink, newIdentityLink } from "./connector-ui";
import { InitializePrompt } from "./initialize";
import { homeLink, newAgentLink } from "./routes";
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
// user menu turn it back on. The step to do next is marked, and after a login
// started here ends, the Workbench returns to the card with that step focused.

// keepActions keeps a done step's actions: the Log in step stays the place to log in to the other harness.
function StepRow({ step, next, keepActions = false, children }: { step: Step; next: boolean; keepActions?: boolean; children?: ReactNode }) {
  const tone = step.done ? "ok" : step.kind === "required" ? "pending" : "stopped";
  return <li className={`get-started-step${step.done ? " is-done" : ""}${next ? " is-next" : ""}`} data-step={step.id} aria-current={next ? "step" : undefined} aria-label={`${step.title}: ${stepState(step)}`}>
    <span className={`state-badge tone-${tone} get-started-state`}><span className="state-dot" aria-hidden="true" />{stepState(step)}</span>
    <div className="get-started-text"><strong>{step.title}</strong>{next && <span className="badge get-started-next">Next</span>}<p className="description">{step.description}</p></div>
    {(!step.done || keepActions) && children && <div className="get-started-actions">{children}</div>}
  </li>;
}

export function GetStarted({ onboarding, onOpenMajordomo, onChanged }: {
  onboarding: Onboarding;
  onOpenMajordomo: () => void;
  onChanged: () => void;
}) {
  const [settings, set] = useSettings();
  const active = settings.showGetStarted;
  const { items, ready, loading, teamsLoaded, harnesses, git, secrets, hostLogins, hostWarning } = onboarding;
  // Harnesses whose row the user switched to "Log in separately" (#1878).
  const [separate, setSeparate] = useState<Record<string, boolean>>({});
  const card = useRef<HTMLElement>(null);
  const initialized = items.find(item => item.id === stepInitialize)?.done ?? false;
  const shown = active && teamsLoaded && (!initialized || ready);
  const next = nextStep(items);
  // Back from a login started here: bring the next step into view and focus its first action. It runs
  // once the re-read data says which step is next, and after the route change has focused the page heading,
  // so the step keeps the focus.
  useEffect(() => {
    if (!shown || loading) return undefined;
    const timer = window.setTimeout(() => {
      if (!takeReturned()) return;
      const row = card.current?.querySelector<HTMLElement>(".get-started-step.is-next");
      row?.scrollIntoView({ block: "nearest" });
      row?.querySelector<HTMLElement>(".get-started-actions a, .get-started-actions button")?.focus();
    }, 0);
    return () => window.clearTimeout(timer);
  }, [shown, loading]);
  // An initialized host waits for the rest of its data, so the card does not flash steps it is about to tick.
  if (!shown) return null;
  const complete = ready && !requiredOpen(items).length;
  const step = (id: string) => items.find(item => item.id === id) as Step;
  const row = (id: string, children: ReactNode, keepActions = false) => <StepRow step={step(id)} next={next === id} keepActions={keepActions}>{children}</StepRow>;
  const count = progress(items);
  return <section ref={card} className="panel get-started" aria-label="Get started">
    <div className="panel-heading"><h2>Get started</h2><span className="badge">{count.done} of {count.total} done</span><button type="button" className="subtle-button" onClick={() => set("showGetStarted", false)}>Dismiss</button></div>
    <div className="panel-body">
      {complete && <p className="get-started-complete" role="status">You are set up. Recommended steps stay listed until you set them up or dismiss this card.</p>}
      <ol className="get-started-list">
        {row(stepInitialize, <InitializePrompt onChanged={onChanged} />)}
        {row(stepLogin, harnesses.map(entry => {
          const { connector, login, template } = entry;
          const title = connector.title || connector.name;
          const state = harnessState(connector, secrets, login, template);
          const found = hostLoginFor(hostLogins, connector);
          // A login found on this host is offered beside a separate one, neither preselected (#1878).
          const choosing = !!found && hostChoiceOffered(entry, hostLogins) && !separate[connector.name];
          return <div className="get-started-harness" key={connector.name} role="group" aria-label={title}>
            <span className="get-started-harness-name">{title}</span>
            {state === "logged-in" ? <span className="state-badge tone-ok get-started-harness-state"><span className="state-dot" aria-hidden="true" />Logged in</span>
              : state === "token" ? <span className="state-badge tone-ok get-started-harness-state"><span className="state-dot" aria-hidden="true" />Token</span>
              : state === "unknown" && <span className="state-badge tone-unknown get-started-harness-state"><span className="state-dot" aria-hidden="true" />Unknown</span>}
            {usesHostLogin(entry) || choosing ? <HostLoginChoice connector={connector.name} title={title} login={found} using={usesHostLogin(entry)} path={login?.hostPath} warning={hostWarning} onChanged={onChanged}
                onSeparate={() => setSeparate(value => ({ ...value, [connector.name]: true }))} />
              : <>
                {login ? <LoginButton connector={connector.name} title={title} volume={login.volume} state={login.state} running={!!login.session} method={login.method || undefined} returnTo={homeLink()} onStarted={onChanged} /> : <span className="description">{initialized ? "uses a token" : "after Initialize"}</span>}
                <a className="document-action" href={identitiesLink(connector.name)} aria-label={`Use a token for ${title}`}>Use a token</a>
              </>}
          </div>;
        }), true)}
        {row(stepGit, git ? <a className="document-action" href={newIdentityLink(git.name)}>New {git.title || git.name} identity</a> : <a className="document-action" href={identitiesLink()}>Identities</a>)}
        {row(stepMajordomo, <button type="button" onClick={onOpenMajordomo}>Enable majordomo</button>)}
        {row(stepAgent, <a className="header-action" href={newAgentLink()}>New agent</a>)}
      </ol>
    </div>
  </section>;
}
