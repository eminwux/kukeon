export type HarnessOrigin = { source: string; path: string; commit: string; kukeVersion: string };
export type HarnessMisfit = { config: string; reason: string };
export type HarnessUpdate = { name: string; before: Partial<HarnessOrigin> | null; after: Partial<HarnessOrigin> | null; users: string[]; misfits: HarnessMisfit[]; written: boolean };

export function harnessOrigin(doc: { metadata?: unknown } | undefined): HarnessOrigin | null;
export function shortCommit(commit: string | undefined): string;
export function outOfDate(origin: HarnessOrigin | null, running: string | undefined): boolean;
export function harnessUpdateAPI(name: string, preview?: boolean): string;
export function harnessUpdateBody(ref: string | undefined): { ref?: string };
export const editRefusal: string;
export function deleteRefusal(configs: string[] | undefined): string;
export function defaultTogglable(name: string | undefined): boolean;
export function inheritingHarnessTeams(teams: { name: string; harnessesInherited?: boolean }[] | undefined): string[];
export function updateSummary(result: Partial<HarnessUpdate> | undefined): string;
export function outOfSyncNote(result: Partial<HarnessUpdate> | undefined): string;
