import { Icon, Meter, MeterState, Sparkline } from "@kukeon/ui";
import { ALL_REALMS, usageTotals, type CellUsage, type StripItem } from "./usage.mjs";
import type { WorkbenchUsage } from "./use-usage";

// One item of the strip: the name, a meter against the host's capacity (none without one), the trend of the last
// 60 samples, the figure, and the icon and word of a warning or danger state (#2021).
function UsageStripItem({ name, item, trend, max }: { name: string; item: StripItem; trend: number[]; max?: number }) {
  return <span className="usage-strip-item" data-usage={name}>
    <span className="usage-strip-name">{name}</span>
    {max !== undefined && <Meter label={`${name}, ${ALL_REALMS.toLowerCase()}`} ratio={item.ratio} valueText={item.valueText} tone={item.severity} />}
    <Sparkline values={trend} max={max} tone={item.severity} />
    <span className="usage-strip-figure">{item.figure}</span>
    <MeterState tone={item.severity} />
  </span>;
}

// The usage strip above the Workbench grid (#2023): one row with the memory and CPU of everything kukeon runs,
// labelled All realms because it includes kuke-system and follows neither the grid's search nor its grouping.
// A failed refresh dims the last values. Nothing renders before the first response.
export function UsageStrip({ usage }: { usage: WorkbenchUsage }) {
  const totals = usageTotals(usage);
  if (!totals || (!totals.memory && !totals.cpu)) return null;
  return <section className={`usage-strip${usage.stale ? " is-stale" : ""}`} aria-label="Resource usage" title={usage.stale ? "The last usage refresh failed" : undefined}>
    <span className="usage-strip-label">{ALL_REALMS}</span>
    {totals.memory && <UsageStripItem name="Memory" item={totals.memory} trend={usage.memory} max={totals.memoryMax} />}
    {totals.cpu && <UsageStripItem name="CPU" item={totals.cpu} trend={usage.cpu} max={totals.cpuMax} />}
    {totals.note && <span className="usage-strip-note">{totals.note}</span>}
  </section>;
}

// A tile's figures on its scope line: the warning or danger mark of the cell's tightest container first, then
// "0.4 CPU · 312 MiB". The mark's tooltip and accessible name name the container and how full it is.
export function TileUsage({ usage, stale }: { usage: CellUsage; stale: boolean }) {
  return <span className={`cell-tile-usage${stale ? " is-stale" : ""}`}>
    {usage.mark && <span className={`cell-tile-usage-mark tone-${usage.mark.severity}`} role="img" aria-label={usage.mark.label} title={usage.mark.label}><Icon name="warning" /></span>}
    {usage.figure && <span className="cell-tile-usage-figure">{usage.figure}</span>}
  </span>;
}
