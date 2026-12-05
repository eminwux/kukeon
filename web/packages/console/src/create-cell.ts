import { apiFetch } from "@kukeon/api-client";
import type { Doc } from "./inventory";
import { createdBy } from "./new-entry.mjs";
import { apiPath } from "./routes";

// The create request of the New page's Team agent and Shell paths (#1854).

export type CreateFailure = { code: string; message: string; unconfirmed: boolean };

// createFailureTitle heads a failed cell create. An unconfirmed one may have created the cell all the same,
// so its heading does not say the cell was not created (#1880).
export const createFailureTitle = (unconfirmed: boolean) => unconfirmed ? "Cell creation not confirmed" : "Cell not created";

// UnconfirmedCreate is the error the New Cell forms throw when a create got no confirmed outcome.
export class UnconfirmedCreate extends Error {}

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

// A cell being created: where it goes, and the ID of the create request (createRequestAnnotation).
export type Creation = { scope: string[]; request: string };

// newRequestId is a random ID. crypto.randomUUID is missing on a page served over plain HTTP.
export function newRequestId(): string {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), byte => byte.toString(16).padStart(2, "0")).join("");
}

// readCreated reads the cell a create request made. Undefined when the read fails, and when the cell there
// is not that request's: another client's cell can have the same name.
export async function readCreated({ scope, request }: Creation): Promise<Doc | undefined> {
  try {
    const response = await apiFetch(apiPath(scope), { headers: { Accept: "application/json" } });
    const cell = response.ok ? await response.json() as Doc : undefined;
    return createdBy(cell, request) ? cell : undefined;
  } catch { return undefined; }
}

export const readInterval = 1000;
const maxMisses = 10;

// settledCell reads the cell a create request made until it leaves Pending. kukeond pulls the images inside the create request and
// finishes it when the web server has stopped waiting (creationTimeout in internal/webserver/server.go),
// so a cell that was seen Pending still tells how its creation ended. Undefined after ten reads in a row
// without that cell.
export async function settledCell(creation: Creation): Promise<Doc | undefined> {
  for (let misses = 0; misses < maxMisses;) {
    const cell = await readCreated(creation);
    if (cell && cell.status?.state !== "Pending") return cell;
    misses = cell ? 0 : misses + 1;
    await new Promise(resolve => window.setTimeout(resolve, readInterval));
  }
  return undefined;
}

// A Config's or a cell's coordinates, as POST /shells and POST /agents return them.
export type Coordinates = { name: string; realm: string; space?: string; stack?: string; annotations?: Record<string, string> };
// ShellFailure is a failed Shell create (#1917). step and config: the Config was stored and that step failed.
export type ShellFailure = CreateFailure & { step?: string; config?: Coordinates };
export type CreatedShell = { config: Coordinates; cell: Doc };

// postShell stores a Shell's Config and creates and starts its first cell, in one request (POST /shells).
// It throws a ShellFailure; `unconfirmed` says, as for postCell, that the cell may exist all the same.
export async function postShell(payload: unknown): Promise<CreatedShell> {
  const unconfirmed = (failure: Partial<ShellFailure>, message: string): ShellFailure => ({ ...failure, code: failure.code ?? "unavailable", message: `The creation outcome could not be confirmed. Refresh the Cell inventory before retrying. ${message}`.trim(), unconfirmed: true });
  let response: Response;
  let body: { error?: Partial<ShellFailure> } & Partial<CreatedShell>;
  try {
    response = await apiFetch("/shells", { method: "POST", headers: { "Content-Type": "application/json", Accept: "application/json" }, body: JSON.stringify(payload) });
  } catch (error) { throw unconfirmed({}, error instanceof Error ? error.message : ""); }
  try { body = await response.json(); } catch { body = {}; }
  if (response.ok && body.config && body.cell?.metadata) return body as CreatedShell;
  const error = body.error ?? {};
  const message = error.message ?? `Request failed (HTTP ${response.status})`;
  if (response.ok || error.code === "unavailable" || response.status >= 500) throw unconfirmed(error, message);
  throw { ...error, code: error.code ?? "http_error", message, unconfirmed: false } satisfies ShellFailure;
}
