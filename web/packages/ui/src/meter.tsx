import type { ReactNode } from "react";
import { Icon } from "./icons.js";

// Meter and Sparkline (#2021): a value against a limit, and the recent trend of a value. The fill carries the
// tone, the unfilled track is the dark step of the same tone, and the warning and danger tones also show an
// icon and a word, so a state is never colour alone. Figures beside them stay in the text colours.
export type MeterTone = "normal" | "warning" | "danger";

// The word of a tone: none for normal.
export function meterToneLabel(tone: MeterTone): string {
  return tone === "danger" ? "At limit" : tone === "warning" ? "Near limit" : "";
}

// Meter draws ratio (0 is empty, 1 is full) as a bar. The bar stops at full; valueText says the real value
// ("312 MiB of 1 GiB, 30%"). Without a ratio (a value still being measured) it draws the empty track, hidden
// from assistive technology, since the text beside it says why. size "mini" is the 4px bar of a summary line.
export function Meter({ label, ratio, valueText, tone = "normal", size = "md" }: { label: string; ratio?: number; valueText?: string; tone?: MeterTone; size?: "md" | "mini" }) {
  const className = `meter meter-${size} tone-${tone}`;
  if (ratio === undefined || !Number.isFinite(ratio)) return <span className={`${className} is-empty`} aria-hidden="true"><span className="meter-fill" /></span>;
  const percent = Math.min(100, Math.max(0, ratio * 100));
  return <span className={className} role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(percent)} aria-valuetext={valueText}
    title={valueText ? `${label}: ${valueText}` : label}>
    <span className="meter-fill" style={{ width: `${percent}%` }} />
  </span>;
}

// MeterState is the icon and word of a warning or danger tone, nothing for normal.
export function MeterState({ tone }: { tone: MeterTone }) {
  const word = meterToneLabel(tone);
  return word ? <span className={`meter-state tone-${tone}`}><Icon name="warning" />{word}</span> : null;
}

// Sparkline draws values left to right, oldest first, scaled from 0 to max (by default the largest value).
// It is decorative unless given a label: the figure beside it is the value.
export function Sparkline({ values, max, tone = "normal", label }: { values: number[]; max?: number; tone?: MeterTone; label?: string }) {
  const top = Math.max(max ?? 0, ...values.filter(Number.isFinite), 0);
  const points = values.length < 2 ? "" : values.map((value, i) => {
    const y = top > 0 ? 1 - Math.min(Math.max(value, 0), top) / top : 1;
    return `${(i / (values.length - 1)).toFixed(4)},${y.toFixed(4)}`;
  }).join(" ");
  return <svg className={`sparkline tone-${tone}`} viewBox="0 0 1 1" preserveAspectRatio="none" focusable="false"
    {...label ? { role: "img", "aria-label": label } : { "aria-hidden": true }}>
    {points && <polyline points={points} vectorEffect="non-scaling-stroke" />}
  </svg>;
}

// UsageMeter (#2030) is the one "label, bar, amounts, tone, optional trend" row, in three sizes:
//   row    the Cgroup section's Usage row: name, bar (or the note in its place), trend slot, figure and state word,
//          in the columns of the section's grid.
//   strip  the Workbench strip's item: name, bar, trend, figure, state word, inline.
//   fact   a Status row fact on the cell page: the figure and state word, the bar under it and the amounts under that.
//          Its label is the fact's term, so it names the meter only.
// figure is the one primary figure; amounts the second line ("1.63 of 2 GiB", "No limit · peak 16.9 GiB"). With no
// ratio there is no bar, unless track draws the empty one (a limit is set but the value is still being measured).
// stale dims the bar and mutes the figure: the last values of a read that failed.
export type UsageMeterSize = "row" | "fact" | "strip";
export function UsageMeter({ label, meterLabel, ratio, figure, amounts, valueText, tone = "normal", trend, trendMax, size = "row", stale = false, track = false, note, className = "" }: {
  label: string;
  // The meter's accessible name, when it differs from label ("Memory, all realms").
  meterLabel?: string;
  ratio?: number;
  figure: ReactNode;
  amounts?: ReactNode;
  valueText?: string;
  tone?: MeterTone;
  trend?: number[];
  trendMax?: number;
  size?: UsageMeterSize;
  stale?: boolean;
  track?: boolean;
  // row only: what the bar's slot says when there is no bar ("No limit").
  note?: ReactNode;
  className?: string;
}) {
  const bar = ratio !== undefined ? <Meter label={meterLabel ?? label} ratio={ratio} valueText={valueText} tone={tone} /> : track ? <Meter label={meterLabel ?? label} /> : null;
  const sparkline = trend && <Sparkline values={trend} max={trendMax} tone={tone} />;
  const classes = (base: string) => [base, className, stale ? "is-stale" : ""].filter(Boolean).join(" ");
  if (size === "strip") return <span className={classes("usage-strip-item")} data-usage={label}>
    <span className="usage-strip-name">{label}</span>
    {bar}
    {sparkline}
    <span className="usage-strip-figure">{figure}</span>
    <MeterState tone={tone} />
  </span>;
  if (size === "fact") return <span className={classes("usage-fact")} data-usage={label}>
    <span className="usage-fact-figure">{figure}<MeterState tone={tone} /></span>
    {bar}
    {sparkline}
    {amounts != null && amounts !== "" && <span className="usage-fact-amounts">{amounts}</span>}
  </span>;
  return <div className={classes("usage-row")} data-usage={label}>
    <span className="usage-name">{label}</span>
    <span className="usage-bar">{bar ?? (note ? <span className="usage-note">{note}</span> : null)}</span>
    <span className="usage-trend">{sparkline}</span>
    <span className="usage-figure">{figure}{ratio !== undefined && <MeterState tone={tone} />}</span>
  </div>;
}
