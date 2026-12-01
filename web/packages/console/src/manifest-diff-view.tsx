import { useMemo, useState, type ReactNode } from "react";
import { compact, diffLines, expandFold, hasChanges, type DiffRow, type DisplayRow } from "./manifest-diff.mjs";

// The two-column diff of two YAML documents: cell drift (#1768) and a team's Update (#1849) both show it. What
// the columns are is the caller's, in their headings.

const sideMark = { left: "-", right: "+" } as const;

export type ManifestDiff = { rows: DisplayRow[]; changed: boolean; full: boolean; setFull: (full: boolean) => void; unfold: (index: number) => void };

// useManifestDiff compares two documents and keeps which folds are open. It is apart from the view so that a
// caller that hides the view, as cell drift does, shows it again as it was.
export function useManifestDiff(left: string, right: string): ManifestDiff {
  const [full, setFull] = useState(false);
  const [expanded, setExpanded] = useState<{ source: DisplayRow[]; rows: DisplayRow[] } | null>(null);
  const allRows = useMemo(() => diffLines(left, right), [left, right]);
  const compactRows = useMemo(() => compact(allRows), [allRows]);
  // A fold opened by a click stays open until the diff itself changes.
  const rows = full ? allRows : expanded?.source === compactRows ? expanded.rows : compactRows;
  return {
    rows, changed: hasChanges(allRows), full, setFull,
    unfold: index => setExpanded({ source: compactRows, rows: expandFold(rows, index) }),
  };
}

function DiffCell({ row, side }: { row: DiffRow; side: "left" | "right" }) {
  const text = side === "left" ? row.left : row.right;
  const no = side === "left" ? row.leftNo : row.rightNo;
  const marked = row.kind === "changed" || row.kind === (side === "left" ? "removed" : "added");
  if (text === undefined) return <div className={`drift-cell drift-${side} drift-empty`} aria-hidden="true" />;
  return <div className={`drift-cell drift-${side}${marked ? ` drift-${side === "left" ? "removed" : "added"}` : ""}`}>
    <span className="drift-no" aria-hidden="true">{no}</span>
    <span className="drift-mark">{marked ? sideMark[side] : " "}</span>
    <code>{text}</code>
  </div>;
}

// ManifestDiffToolbar is a line about the diff and the switch that unfolds all of it.
export function ManifestDiffToolbar({ diff, children }: { diff: ManifestDiff; children?: ReactNode }) {
  return <div className="drift-toolbar">
    <p className="drift-outcome">{children}</p>
    <button type="button" role="switch" aria-checked={diff.full} onClick={() => diff.setFull(!diff.full)}>
      <span className="switch-track" aria-hidden="true"><span className="switch-thumb" /></span>
      <span>Full manifest</span>
    </button>
  </div>;
}

// ManifestDiffGrid is the two columns. Without rows it is their headings alone.
export function ManifestDiffGrid({ left, right, label = "Manifest diff", rows = [], unfold }: { left: ReactNode; right: ReactNode; label?: string; rows?: DisplayRow[]; unfold?: (index: number) => void }) {
  return <div className="drift-grid" role="group" aria-label={label}>
    <div className="drift-head drift-left">{left}</div>
    <div className="drift-head drift-right">{right}</div>
    {rows.map((row, i) => row.kind === "fold"
      ? [<button type="button" className="drift-fold drift-left" key={`${i}-l`} onClick={() => unfold?.(i)}>{row.count} unchanged {row.count === 1 ? "line" : "lines"}</button>,
        <button type="button" className="drift-fold drift-right drift-fold-echo" key={`${i}-r`} tabIndex={-1} aria-hidden="true" onClick={() => unfold?.(i)}>{row.count} unchanged {row.count === 1 ? "line" : "lines"}</button>]
      : [<DiffCell row={row} side="left" key={`${i}-l`} />, <DiffCell row={row} side="right" key={`${i}-r`} />])}
  </div>;
}
