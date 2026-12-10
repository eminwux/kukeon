import type { CgroupCPUMax, CgroupValue, UsageSeverity } from "./cgroup-format.js";

export type UsageScope = { kind?: string; realm?: string; space?: string; stack?: string; cell?: string };
export type UsageContainer = { container: string; memoryCurrent?: CgroupValue; memoryMax?: CgroupValue };
export type UsageCellReading = {
  scope: UsageScope;
  cgroupPath?: string;
  exists: boolean;
  memoryCurrent?: CgroupValue;
  memoryMax?: CgroupValue;
  cpuUsageUsec?: CgroupValue;
  cpuMax?: CgroupCPUMax;
  tightest?: UsageContainer;
};
export type UsageTotalReading = { cgroupPath?: string; exists: boolean; memoryCurrent?: CgroupValue; cpuUsageUsec?: CgroupValue };
export type UsageSummary = {
  readAt: string;
  host: { cpus?: number; memoryBytes?: number; source: string; cpusSource?: string; memorySource?: string };
  total: UsageTotalReading;
  realms?: (UsageTotalReading & { name: string })[];
  cells?: UsageCellReading[];
};
export type UsageSummaryState = { previous?: UsageSummary; current?: UsageSummary; cores?: number; memory: number[]; cpu: number[] };
export type StripItem = { figure: string; severity: UsageSeverity; ratio?: number; valueText?: string; measuring?: boolean };
export type UsageTotals = { memory?: StripItem; memoryMax?: number; cpu?: StripItem; cpuMax?: number; note: string };
export type UsageMark = { severity: Exclude<UsageSeverity, "normal">; ratio: number; label: string };
export type CellUsage = { memory?: number; cores?: number; figure: string; mark?: UsageMark };

export const ALL_REALMS: string;
export function readAtMs(summary: { readAt?: unknown } | undefined): number | undefined;
export function usageCellKey(scope: UsageScope | undefined): string;
export function emptyUsageSummary(): UsageSummaryState;
export function advanceUsageSummary(state: UsageSummaryState, summary: UsageSummary): UsageSummaryState;
export function usageTotals(state: UsageSummaryState): UsageTotals | undefined;
export function hostNote(source: string | undefined): string;
export function tightestMark(tightest: UsageContainer | undefined): UsageMark | undefined;
export function cellFigure(usage?: { cores?: number; memory?: number }): string;
export function cellUsage(state: UsageSummaryState): Map<string, CellUsage>;
