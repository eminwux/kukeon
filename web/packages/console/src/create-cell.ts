import { apiFetch } from "@kukeon/api-client";
import type { Doc } from "./inventory";
import { apiPath } from "./routes";

// The create request of the New page's Team agent and Shell paths (#1854).

export type CreateFailure = { code: string; message: string; unconfirmed: boolean };

// postCell creates a cell. It throws a CreateFailure; `unconfirmed` says the cell may exist all the same:
// no answer came, or the server could not say how the daemon's request ended.
export async function postCell(path: string, payload: unknown): Promise<Doc> {
  const unconfirmed = (code: string, message: string): CreateFailure => ({ code, message: `The creation outcome could not be confirmed. Refresh the Cell inventory before retrying. ${message}`.trim(), unconfirmed: true });
  let response: Response;
  let body: { error?: { code?: string; message?: string } } & Partial<Doc>;
  try {
    response = await apiFetch(path, { method: "POST", headers: { "Content-Type": "application/json", Accept: "application/json" }, body: JSON.stringify(payload) });
  } catch (error) { throw unconfirmed("unavailable", error instanceof Error ? error.message : ""); }
  try { body = await response.json(); } catch { body = {}; }
  if (response.ok && body.metadata) return body as Doc;
  const code = body.error?.code ?? "http_error";
  const message = body.error?.message ?? `Request failed (HTTP ${response.status})`;
  if (response.ok || code === "unavailable" || response.status >= 500) throw unconfirmed(code, message);
  throw { code, message, unconfirmed: false } satisfies CreateFailure;
}

export async function readCell(scope: string[]): Promise<Doc | undefined> {
  try {
    const response = await apiFetch(apiPath(scope), { headers: { Accept: "application/json" } });
    return response.ok ? await response.json() as Doc : undefined;
  } catch { return undefined; }
}

export const readInterval = 1000;
const maxMisses = 10;

// settledCell reads a cell until it leaves Pending. kukeond pulls the images inside the create request and
// finishes it when the web server has stopped waiting (creationTimeout in internal/webserver/server.go),
// so a cell that was seen Pending still tells how its creation ended. Undefined after ten failed reads in
// a row.
export async function settledCell(scope: string[]): Promise<Doc | undefined> {
  for (let misses = 0; misses < maxMisses;) {
    const cell = await readCell(scope);
    if (cell && cell.status?.state !== "Pending") return cell;
    misses = cell ? 0 : misses + 1;
    await new Promise(resolve => window.setTimeout(resolve, readInterval));
  }
  return undefined;
}
