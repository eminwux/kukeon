export type CgroupValue = { state?: string; raw?: string; value?: number };
export type CgroupList = { state?: string; values?: string[] };
export type CgroupCPUMax = { state?: string; raw?: string; quotaMicros?: number; periodMicros?: number };
export type CgroupIOMax = { state?: string; entries?: { device: string; limits?: Record<string, string> }[] };
export type CgroupDeclared = { field: string; value?: number; source: string };
export type Formatted = { text: string; raw?: string };
export const UNLIMITED: string;
export const NOT_AVAILABLE: string;
export const UNREADABLE: string;
export const NOT_SET: string;
export function formatBytes(bytes: number): string;
export function formatCgroupValue(value: CgroupValue | undefined, kind?: "bytes" | "count" | "weight" | "usec"): Formatted;
export function formatCPUMax(cpuMax: CgroupCPUMax | undefined): Formatted;
export function formatCgroupList(list: CgroupList | undefined): string;
export function formatIOMax(io: CgroupIOMax | undefined): string[];
export function summarizeCgroup(detail: { exists?: boolean; ready?: boolean; live?: { memory?: { current?: CgroupValue; max?: CgroupValue }; pids?: { current?: CgroupValue } } } | undefined): string;
export function formatDeclared(entry: CgroupDeclared | undefined): { text: string; source: string };
export type UsageSeverity = "normal" | "warning" | "danger";
export type UsageSample = { usageUsec?: number; at: number };
export type Usage = { previous?: UsageSample; cores?: number; memory: number[]; cpu: number[] };
export type UsageRow =
  | { kind: "meter"; ratio: number; severity: UsageSeverity; percent: string; amounts: string; figure: string; valueText: string }
  | { kind: "figure"; figure: string; note: string }
  | { kind: "measuring"; figure: string; limited: boolean; note?: string }
  | { kind: "unset"; figure: string };
export const MEASURING: string;
export const NO_LIMIT: string;
export const NO_PROCESSES: string;
export const trendLength: number;
export const minRateIntervalMs: number;
export function usageRatio(value: number | undefined, limit: number | undefined): number | undefined;
export function usageSeverity(ratio: number | undefined): UsageSeverity;
export function formatPercent(ratio: number): string;
export function formatCores(cores: number): string;
export function cpuLimitCores(cpuMax: CgroupCPUMax | undefined): number | undefined;
export function cpuRate(previous: UsageSample | undefined, next: UsageSample | undefined): number | undefined;
export function emptyUsage(): Usage;
export function advanceUsage(usage: Usage, detail: { exists?: boolean; live?: { memory?: { current?: CgroupValue }; cpu?: { usageUsec?: CgroupValue } } } | undefined, at: number): Usage;
export function memoryUsageRow(memory: { current?: CgroupValue; max?: CgroupValue } | undefined): UsageRow;
export function cpuUsageRow(cpu: { max?: CgroupCPUMax; usageUsec?: CgroupValue } | undefined, cores: number | undefined): UsageRow;
export function formatBytesOf(value: number, limit: number): string;
export function pidsUsageRow(pids: { current?: CgroupValue; max?: CgroupValue } | undefined): UsageRow;
export function memoryPeak(memory: { peak?: CgroupValue } | undefined): string | undefined;
export function oomKills(memory: { oomKill?: CgroupValue } | undefined): number | undefined;
export function hasNoProcesses(detail: { exists?: boolean; live?: { populated?: CgroupValue } } | undefined): boolean;
