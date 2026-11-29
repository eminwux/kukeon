import { useEffect, useRef } from "react";
import { apiFetch } from "@kukeon/api-client";
import { apiPath, homeLink } from "./routes";
import type { Doc } from "./inventory";
import { failLogin, markLoginSeen, type LoginRecord } from "./login-return";
import { loginOutcome, loginSessionEnded } from "./onboarding.mjs";

// The watcher of a login started from the Get started card (login-return.ts).
// While its cell screen is shown it reads the identity cell every second:
// - until the daemon lists the cell, the screen shows LoginStartPanel, and a
//   failed start (the identity list's startError) is shown in its place;
// - once listed, the cell screen takes over (its starting screen while the
//   cell is Pending, then the terminal);
// - when the cell ends — the harness login exited, the cell stopped and its
//   autoDelete removed it — onEnded gets what the login left on the identity.

export type LoginEnd = { kind: "logged-in" | "empty"; record: LoginRecord };

const pollMs = 1000;
// A cell that ends before it was ever ready may have failed to start: its
// startError is waited for this many reads before the login counts as quit.
const failureReads = 5;

async function readJSON(path: string): Promise<{ status: number; body?: unknown }> {
  const response = await apiFetch(path, { headers: { Accept: "application/json" } });
  return { status: response.status, body: response.ok ? await response.json().catch(() => undefined) : undefined };
}

export function useLoginSession(record: LoginRecord | undefined, onScreen: boolean, onListed: (doc: Doc) => void, onEnded: (end: LoginEnd) => void) {
  const current = useRef(record);
  current.current = record;
  const callbacks = useRef({ onListed, onEnded });
  callbacks.current = { onListed, onEnded };
  const key = record ? record.scope.join("\n") : "";
  const watching = !!record && onScreen && !record.error;
  useEffect(() => {
    if (!watching) return undefined;
    let stopped = false;
    let timer = 0;
    let wasReady = false;
    let waits = 0;
    const schedule = () => { if (!stopped) timer = window.setTimeout(() => void tick(), pollMs); };
    async function tick() {
      const watched = current.current;
      if (!watched) return;
      try {
        const cell = await readJSON(apiPath(watched.scope));
        if (stopped) return;
        // Any other failure is the daemon or the network: read again.
        if (cell.status !== 200 && cell.status !== 404) return schedule();
        const found = cell.status === 200 && !!cell.body;
        const doc = found ? cell.body as Doc : undefined;
        const state = doc?.status?.state;
        if (state === "Ready") wasReady = true;
        if (found && !watched.seen) {
          markLoginSeen();
          callbacks.current.onListed(doc!);
        }
        const seen = watched.seen || found;
        const ended = loginSessionEnded({ seen, found, state });
        if (!seen || ended) {
          const logins = await readJSON("/connectors/logins");
          if (stopped) return;
          const outcome = loginOutcome(Array.isArray(logins.body) ? logins.body : undefined, watched.connector, watched.volume);
          if (outcome.kind === "failed") return failLogin(outcome.message);
          if (ended && (wasReady || ++waits >= failureReads)) return callbacks.current.onEnded({ kind: outcome.kind, record: watched });
        }
      } catch {
        if (stopped) return;
      }
      schedule();
    }
    void tick();
    return () => { stopped = true; window.clearTimeout(timer); };
  }, [watching, key]);
}

// LoginStartPanel takes the cell screen's place while the login cell is not
// listed yet, and when it failed to start.
export function LoginStartPanel({ record }: { record: LoginRecord }) {
  return <section className="panel login-start" aria-label={`${record.title} login`}>
    <div className="panel-heading"><h2>Log in to {record.title}</h2></div>
    <div className="panel-body">
      {record.error
        ? <div className="error" role="alert"><strong>The login cell did not start</strong><p>{record.error}</p></div>
        : <p role="status">Creating the login cell…</p>}
      {record.error && <p><a className="document-action" href={homeLink()}>Back to Get started</a></p>}
    </div>
  </section>;
}
