import type { ReactNode } from "react";
import { stateTone, type StatusTone } from "./status.js";
import { Icon, type IconName } from "./icons.js";

// Tabular figures (#1950): DataTable, FactList, Tile and count badges apply this one utility class.
export const tabularNums = "tabular-nums";

// DataTable: 32px rows, monospace and numeric cells, an optional selection column and a row-action slot. It
// stacks into labelled rows below 640px unless stack is false.
// className is added to the column's cells and header; a column without a label keeps its stacked cell unlabelled
// when label is "".
export type Column<T> = { key: string; header: ReactNode; label?: string; cell: (row: T) => ReactNode; kind?: "text" | "mono" | "numeric"; className?: string };
export function DataTable<T>({ label, columns, rows, rowKey, rowLabel, rowClass, selected, onSelect, actions, stack = true, className = "" }: {
  label: string;
  columns: Column<T>[];
  rows: T[];
  rowKey: (row: T) => string;
  // rowLabel names a row that needs a name of its own (a pinned row); rowClass marks it for the stylesheet.
  rowLabel?: (row: T) => string | undefined;
  rowClass?: (row: T) => string | undefined;
  // With selected and onSelect, the first column holds a checkbox per row and one for every row; each sits in a
  // label the size of a hit target.
  selected?: ReadonlySet<string>;
  onSelect?: (keys: Set<string>) => void;
  actions?: (row: T) => ReactNode;
  stack?: boolean;
  className?: string;
}) {
  const selectable = !!selected && !!onSelect;
  const keys = rows.map(rowKey);
  const all = selectable && keys.length > 0 && keys.every(key => selected.has(key));
  const toggle = (key: string, on: boolean) => { const next = new Set(selected); if (on) next.add(key); else next.delete(key); onSelect?.(next); };
  return <div className="table-scroll">
    <table className={`data-table ${tabularNums}${stack ? " stackable" : ""}${selectable ? " bulk-table" : ""} ${className}`.trim()} aria-label={label}>
      <thead><tr>
        {selectable && <th className="bulk-column"><label className="table-check"><input type="checkbox" aria-label="Select all rows" checked={all} onChange={event => onSelect(event.currentTarget.checked ? new Set([...selected, ...keys]) : new Set([...selected].filter(key => !keys.includes(key))))} /></label></th>}
        {columns.map(column => <th key={column.key} className={cellClass(column) || undefined}>{column.header}</th>)}
        {actions && <th><span className="sr-only">Actions</span></th>}
      </tr></thead>
      <tbody>{rows.map((row, i) => <tr key={keys[i]} aria-label={rowLabel?.(row)} className={rowClass?.(row)}>
        {selectable && <td className="bulk-column" data-label="Select"><label className="table-check"><input type="checkbox" aria-label={`Select row ${keys[i]}`} checked={selected.has(keys[i])} onChange={event => toggle(keys[i], event.currentTarget.checked)} /></label></td>}
        {columns.map(column => <td key={column.key} className={[column.kind === "mono" ? "mono-id" : "", cellClass(column)].filter(Boolean).join(" ") || undefined} data-label={column.label === "" ? undefined : column.label ?? (typeof column.header === "string" ? column.header : column.key)}>{column.cell(row)}</td>)}
        {actions && <td className="row-actions">{actions(row)}</td>}
      </tr>)}</tbody>
    </table>
  </div>;
}

function cellClass<T>(column: Column<T>): string {
  return [column.kind === "numeric" ? "is-numeric" : "", column.className ?? ""].filter(Boolean).join(" ");
}

// FactList: a resource's facts, term and value, replacing .details-grid.
export type Fact = { term: ReactNode; value: ReactNode; mono?: boolean };
export function FactList({ facts, className = "" }: { facts: Fact[]; className?: string }) {
  return <dl className={`fact-list ${tabularNums} ${className}`.trim()}>{facts.map((fact, i) => <div key={i} className="fact">
    <dt>{fact.term}</dt><dd className={fact.mono ? "mono-id" : undefined}>{fact.value}</dd>
  </div>)}</dl>;
}

// Tile: one metric, its label and an optional detail; a link when given href.
export function Tile({ label, value, detail, href }: { label: ReactNode; value: ReactNode; detail?: ReactNode; href?: string }) {
  const body = <><span className="tile-label">{label}</span><strong className={`tile-value ${tabularNums}`}>{value}</strong>{detail && <span className="tile-detail">{detail}</span>}</>;
  return href !== undefined ? <a className="tile" href={href}>{body}</a> : <div className="tile">{body}</div>;
}

// Badge: a state, never wrapping, with its tone from the state (stateTone) or given. With icon the glyph
// replaces the dot; role "status" makes it a polite live region and title carries the detail. Tag: a label on a
// resource. Count: a number beside a heading or in a list.
export type Tone = "success" | "neutral" | "warning" | "danger" | "info";
const toneClass: Record<Tone, StatusTone> = { success: "ok", neutral: "neutral", warning: "warning", danger: "error", info: "pending" };
export function Badge({ tone, state, icon, role, title, className = "", children }: { tone?: Tone; state?: string; icon?: IconName; role?: "status"; title?: string; className?: string; children?: ReactNode }) {
  return <span className={`state-badge badge-state tone-${tone ? toneClass[tone] : stateTone(state)}${icon ? " has-icon" : ""} ${className}`.trim()} role={role} title={title}>
    {icon ? <Icon name={icon} /> : <span className="state-dot" aria-hidden="true" />}{children ?? state ?? "Not reported"}
  </span>;
}
export function Tag({ children, title, className = "" }: { children: ReactNode; title?: string; className?: string }) {
  return <span className={`tag ${className}`.trim()} title={title}>{children}</span>;
}
export function Count({ value, label }: { value: number; label?: string }) {
  return <span className={`count ${tabularNums}`}>{value}{label && <span className="sr-only"> {label}</span>}</span>;
}

// Well: the one inset surface for machine output (logs, documents, command lines). It scrolls rather than
// widening the page, and takes keyboard focus so the scroll is reachable without a pointer.
export function Well({ label, children, className = "" }: { label: string; children: ReactNode; className?: string }) {
  return <div className={`well ${className}`.trim()} role="region" aria-label={label} tabIndex={0}>{children}</div>;
}
