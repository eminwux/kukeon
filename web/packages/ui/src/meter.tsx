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
