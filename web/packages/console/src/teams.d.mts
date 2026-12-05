export const systemTeam: string;
export const refKinds: string[];
export const codeExists: string;
export const codeReserved: string;
export const codeInUse: string;
export const codeOutOfDate: string;
export const repositoryOrigin: string;
export const defaultsAPI: string;
export const newTeamRoute: string;
export const newSourceRoute: string;
export const inspectAPI: string;

export type TeamSummary = {
  name: string; realm: string; projectUrl?: string; projectRef?: string;
  roles: string[]; rolesInherited: boolean; harnesses: string[]; harnessesInherited: boolean;
  configs: string[]; system?: boolean;
};
export type FormSource = { alias: string; stored?: string; url?: string; refKind?: string; ref?: string; clonePath?: string; identity?: string };
export type FormTaskHarness = { schedule?: string; suspend: boolean | null };
export type FormTask = { name: string; schedule?: string; suspend: boolean | null; args?: string; harnesses?: Record<string, FormTaskHarness> };
export type FormRoleConnector = { name: string; enabled: boolean; identity?: string };
// FormHarnessConnector is a role's choice for a connector that authenticates a harness (#1790).
export type FormHarnessConnector = { name: string; set: boolean; method?: string; identity?: string; state?: string };
export type FormRole = { name: string; source: string; path: string; harnesses: string[] | null; initialPath?: string; image: string[]; tasks: { all: boolean; items: FormTask[] }; connectors?: FormRoleConnector[]; harnessConnectors?: FormHarnessConnector[] };
// FormHarness is an installed harness, by name (#1731).
export type FormHarness = { name: string };
export type FormConnector = { method?: string; identity?: string; state?: string };
export type TeamForm = {
  name: string; project?: FormSource; sources: FormSource[] | null;
  roles: { inherit: boolean; items: FormRole[] }; harnesses: { inherit: boolean; items: FormHarness[] };
  connectors: { inherit: boolean; items: Record<string, FormConnector> };
};
export type ViewSource = { alias: string; stored?: string; url: string; ref?: string; clonePath?: string; identity?: string; declared: boolean };
export type ViewRole = {
  name: string; source: string; path: string; harnesses: string[]; harnessesFrom: "role" | "team" | "defaults"; initialPath?: string; image: string[]; secrets: string[];
  allTasks: boolean; selected: { name: string; schedule?: string; suspend?: boolean; args?: string; harnesses?: Record<string, FormTaskHarness> }[];
};
export type ScheduleSpec = { cron: string; timezone?: string; concurrencyPolicy?: string; startingDeadlineSeconds?: number; suspend?: boolean };
export type ScheduleState = { lastScheduleTime?: string; nextScheduleTime?: string; lastCell?: string; activeCells?: string[]; skippedFires?: number; lastError?: string };
export type ViewTask = { role: string; task: string; harness?: string; config: string; scope: string[]; schedule?: ScheduleSpec; status?: ScheduleState };
// RoleConnectorView is one connector a Config of the team resolves (#1649): a row of kuke team connector list.
export type RoleConnectorView = {
  role: string; config: string; task?: string; connector: string; method?: string; state: string;
  identity?: string; origin?: string; required?: boolean; fill: string; setByTeam: boolean; warning?: string;
};
export type ViewConfig = { name: string; scope: string[]; role?: string; task?: string };
export type TeamDetail = {
  project?: ViewSource;
  sources: { inherited: boolean; items: ViewSource[] };
  roles: { inherited: boolean; items: ViewRole[] };
  harnesses: { inherited: boolean; items: FormHarness[] };
  connectors: { inherited: boolean; items: { name: string; method?: string; identity?: string }[]; roles?: RoleConnectorView[] };
  tasks: ViewTask[]; configs: ViewConfig[]; unresolved?: string;
};
export type TeamView = { summary: TeamSummary; document: string; view?: TeamDetail; form?: TeamForm; problem?: string };
export type PlannedTask = { name: string; config: string; schedule?: string; suspend?: boolean };
export type PlannedPair = { role: string; harness: string; config: string; image: string; components?: string[]; tasks?: PlannedTask[] };
export type PlannedSource = { name: string; url: string; ref: string; commit?: string };
export type Plan = {
  command: string; origin: { kind: string; detail?: string }; declaration: string;
  sources: PlannedSource[] | null; pairs: PlannedPair[] | null;
  create: string[] | null; rerender: string[] | null; prune: string[] | null;
  missingSecrets: string[] | null; createSecrets: string[] | null; notes: string[] | null;
  cells?: DeclaredCell[] | null;
};
// A cell a team's role declares, and what the apply would do (create, exists, taken) or did (created, exists,
// taken, failed) with it (#1888). detail says why for a taken name or a failure.
export type DeclaredCell = { name: string; role: string; harness: string; config: string; start?: boolean; action: string; started?: boolean; detail?: string };
// cellsError is the failure the CLI reports for declared cells the apply could not create or start (#1897).
export type TeamResult = { team: string; resources: number; pruned: string[]; missingSecrets: string[]; notes: string[]; warnings?: string[]; cells?: DeclaredCell[]; cellsError?: string };
// connectors, on a preview, is what each composed Config would resolve (#1745); connectorNotes names the ones
// that did not render.
export type TeamOutcome = { plan: Plan; result?: TeamResult; connectors?: RoleConnectorView[]; connectorNotes?: string[] };
// An update (#1849): its documents arrive masked, and its token applies exactly this preview.
export type UpdateVersion = { url: string; ref: string; commit: string };
export type UpdateSource = { name: string; before?: UpdateVersion; after?: UpdateVersion };
export type UpdateDocument = { kind: string; name: string; scope: string; action: string; before: string; after: string };
export type UpdateBlueprintUse = { blueprint: string; team: string; configs: string[] };
export type UpdatePreview = {
  team: string; token: Record<string, unknown>; sources: UpdateSource[]; sourcesRecorded: boolean;
  file: { recorded: boolean; used: boolean; found: boolean; edited?: "yes" | "no" | "unknown" };
  documents: UpdateDocument[]; sharedBlueprints: UpdateBlueprintUse[];
  commitsChanged: boolean; upToDate: boolean; missingSecrets: string[]; createSecrets: string[]; notes: string[];
  cells?: DeclaredCell[] | null;
};
export type CellUpdate = { cell: string; config: string; action: string };
export type UpdateResult = { result: TeamResult; cells: CellUpdate[] };
export type UpdateHeading = { title: string; note: string; recorded: boolean; versions: { name: string; commit: string; ref: string; url: string }[] };
export type Source = { name: string; url: string; branch?: string; tag?: string; commit?: string; identity?: string };
export type Selection = { name: string; source: string; path: string };
export type SourceUse = { team?: string; as: string; name: string };
export type StoredSource = Source & { usedBy: SourceUse[]; defaultRoles: Selection[] };
// defaultForm is the default roles and connector choices in the form's shape (#1746): what a team starts from
// when it stops inheriting them.
export type Sources = {
  sources: StoredSource[]; defaultRoles: Selection[]; defaultHarnesses: FormHarness[]; installedHarnesses: string[]; kukeVersion?: string;
  defaultForm?: { roles: FormRole[]; connectors: Record<string, FormConnector> };
};
export type OfferedTask = { name: string; schedule?: string; suspend?: boolean; args?: string };
export type OfferedRole = { name: string; path: string; harnesses: string[]; definitions?: Record<string, { source: string; path: string }>; tasks: OfferedTask[]; default: boolean };
export type OfferedHarness = { name: string; path: string; default: boolean };
export type SourceContents = { source: Source; commit?: string; roles: OfferedRole[]; harnesses: OfferedHarness[] };
export type SourceChange = { action: string; source: Source; usedBy: SourceUse[]; discovered?: SourceContents };
export type DefaultsChange = { action: string; inheriting: string[] };
export type DraftSource = { alias: string; stored: string; url: string; ref?: string; identity?: string; state: string; have?: string; contents?: SourceContents };
export type Draft = { origin: { kind: string; detail?: string }; name: string; form: TeamForm; declaration: string; sources: DraftSource[]; notes: string[] };
export type DeleteResult = { deleted: boolean; removed: { kind: string; name: string; action: string }[]; liveCells: string[]; keptVolumes: string[] };
export type SourceForm = { name: string; url: string; refKind: string; ref: string; identity: string; force?: boolean };

export function teamsRoute(name?: string, section?: "edit" | "export"): string;
export function sourcesRoute(name?: string, section?: "edit"): string;
export function teamsAPI(name?: string, action?: string): string;
export function exportAPI(name: string, options?: { hostFields?: boolean; explicit?: boolean }): string;
export function sourcesAPI(name?: string, action?: string): string;
export function refOf(source: unknown): { kind: string; value: string };
export function refLabel(source: unknown): string;
export function withRef<T extends Record<string, unknown>>(out: T, kind: string | undefined, value: string | undefined): T;
export function refErrors(kind: string | undefined, value: string | undefined): string[];
export function validName(value: string | undefined): boolean;
export function editPayload(name: string, declaration: string): { name: string; declaration: string };
export function needsForce(failure: unknown): boolean;
export function planSections(plan: Plan | undefined): { key: string; title: string; items: string[] }[];
export function originLabel(origin: unknown): string;
export function taskLabel(task: unknown): string;
export function pairRows(plan: Plan | undefined): { key: string; role: string; harness: string; config: string; image: string; components: string[]; tasks: string[] }[];
export function sourceItems(contents: unknown): { roles: OfferedRole[]; harnesses: OfferedHarness[] };
export function toggledDefaults(current: Sources | undefined, kind: "role" | "harness", item: { name: string; source?: string; path?: string }, on: boolean): { roles?: string[]; harnesses?: string[] };
export function isDefault(current: Sources | undefined, kind: "role" | "harness", source: string, path: string): boolean;
export function roleHarnessesCell(role: ViewRole | undefined): { names: string; from: string };
export function isDefaultHarness(current: Sources | undefined, name: string): boolean;
export function isInstalledHarness(current: Sources | undefined, name: string): boolean;
export function sourcePayload(form: Partial<SourceForm>): Record<string, unknown>;
export function sourceFormOf(source: Source): SourceForm;
export function sourceErrors(form: Partial<SourceForm>): string[];
export function usesLabel(use: SourceUse): string;
export function sourceTeams(source: { usedBy: SourceUse[] } | undefined): string[];
export function usedByDefaults(source: { usedBy: SourceUse[] } | undefined): boolean;
export function usedByHarnesses(source: { usedBy: SourceUse[] } | undefined): string[];
export function offersLabel(change: SourceChange | undefined): string;
export function searchSources(sources: StoredSource[], query: string): StoredSource[];
export function searchTeams(teams: TeamSummary[], query: string): TeamSummary[];
export function projectLabel(url: string | undefined): string;
export function inheritingNote(change: DefaultsChange | undefined): string;
export function deleteSummary(result: DeleteResult | undefined): { removed: string[]; liveCells: string[]; keptVolumes: string[] };
export function teamConfigs(configs: unknown, team: string): { name: string; scope: string[] }[];
export function listOrigin(list: { inherited?: boolean } | undefined): string;
export function configRoute(scope: string[], name: string): string;
export function repositoryFromSource(source: unknown): { name: string; url: string; branch: string; ref: string };
export function updateState(preview: UpdatePreview | undefined): "up-to-date" | "commits" | "cells" | "choice" | "changes";
export function updateHeadings(preview: UpdatePreview | undefined): { left: UpdateHeading; right: UpdateHeading };
export function documentLabel(doc: UpdateDocument): string;
export function blueprintUseLabel(use: UpdateBlueprintUse): string;
export function cellUpdateLabel(cell: CellUpdate): string;
export function declaredCellLabel(cell: DeclaredCell): string;
export function declaredCellsFailed(cells: DeclaredCell[] | null | undefined): DeclaredCell[];
export function projectRefChanged(team: TeamView | undefined, outcome: TeamOutcome | undefined): boolean;
export function sourceAddress(url: string | undefined): string;
export function roleConnectors(rows: RoleConnectorView[] | undefined, role: string): { rows: boolean; count: number; needs: string[] };
export function connectorsDigest(rows: RoleConnectorView[] | undefined): { text: string; needs: boolean };
export function sourcesDigest(view: TeamDetail | undefined): string;
export type ConfigLink = { name: string; scope?: string[] };
export function teamConfigLinks(summary: TeamSummary, view: TeamDetail | undefined): { byRole: Record<string, ConfigLink[]>; other: ConfigLink[] };
export function taskState(task: ViewTask): { label: string; tone: string };
