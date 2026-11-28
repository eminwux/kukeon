import type { Row } from "./inventory";
import type { ToastInput } from "./notifications";

export type CellSnapshot = {
  name: string; state: string; outOfSync: boolean; outOfSyncReason: string; startedAt: string; killed: boolean;
  terminals: Map<string, { attachers: number; own: number }>;
};
export const attachNoticeTtlMs: number;
export const outOfSyncNoticeTtlMs: number;
export const stoppingNoticeTtlMs: number;
export function attachedNotice(attached: number): string;
export function detachedNotice(attached: number): string;
export function outOfSyncNotice(reason?: string): string;
export function stoppingLine(action: string, cell?: string): string;
export function cellKey(scope: string[]): string;
export function terminalKey(scope: string[], container: string): string;
export function snapshotCells(rows: Row[], own: ReadonlyMap<string, number>): Map<string, CellSnapshot>;
export function diffNotices(prev: Map<string, CellSnapshot>, next: Map<string, CellSnapshot>): ToastInput[];
