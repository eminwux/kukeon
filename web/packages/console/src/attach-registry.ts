import { terminalKey } from "./system-notices.mjs";

// The terminals this browser has attached (#1787), counted per container across its tabs' sessions in
// this page. System notices are shown only for them, and their own attach and detach are not news.
const sessions = new Map<string, number>();

// registerAttach records one attach session to the container's terminal and returns its release.
export function registerAttach(scope: string[], container: string): () => void {
  const key = terminalKey(scope, container);
  sessions.set(key, (sessions.get(key) ?? 0) + 1);
  let released = false;
  return () => {
    if (released) return;
    released = true;
    const left = (sessions.get(key) ?? 1) - 1;
    if (left > 0) sessions.set(key, left);
    else sessions.delete(key);
  };
}

export function attachedTerminals(): ReadonlyMap<string, number> {
  return new Map(sessions);
}
