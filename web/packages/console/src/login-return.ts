import { useSyncExternalStore } from "react";
import type { SecretRef } from "./connectors.mjs";

// The login the user is watching: a login started from the Get started card,
// the Identities page or New agent opens its identity cell's screen at once,
// also while the cell is still being created, and returns to the page it was
// started from (returnTo) when the login ends. One login at a time, in memory
// only: a reload forgets it and leaves the user on the cell screen.

export type LoginRecord = {
  scope: string[];
  connector: string;
  title: string;
  volume: Partial<SecretRef>;
  // returnTo is the route href the login was started from.
  returnTo: string;
  // seen: the cell was listed by the daemon. Until then it is being created,
  // and its absence is no sign the login ended.
  seen: boolean;
  // error: why the cell failed to start; the screen shows it and stays.
  error?: string;
};

let record: LoginRecord | undefined;
// returned is set when a login ended and took the user back to the page it
// started from: the Get started card focuses its next step once.
let returned = false;
const listeners = new Set<() => void>();
function emit() { for (const listener of listeners) listener(); }
function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

export function recordLogin(next: Omit<LoginRecord, "seen" | "error">) {
  record = { ...next, seen: false };
  emit();
}
export function markLoginSeen() {
  if (!record || record.seen) return;
  record = { ...record, seen: true };
  emit();
}
export function failLogin(message: string) {
  if (!record) return;
  record = { ...record, error: message };
  emit();
}
// finishLogin forgets the login; returnedHome marks the trip back to the Workbench.
export function finishLogin(returnedHome = false) {
  record = undefined;
  returned = returnedHome;
  emit();
}
// markReturned marks a trip back to the Workbench from another flow started on the Get started card (#2008):
// the card focuses its next step once, as after a login.
export function markReturned() {
  returned = true;
}
// takeReturned reports, once, that the user just came back from a login.
export function takeReturned(): boolean {
  const value = returned;
  returned = false;
  return value;
}

export function useLoginRecord(): LoginRecord | undefined {
  return useSyncExternalStore(subscribe, () => record);
}
