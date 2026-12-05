import type { ReactNode } from "react";
import { Icon, type IconName } from "./icons.js";

// Tabs (#1950): underlined page tabs. Each tab is a link to its page, or a button when given onSelect; the
// current one carries aria-current="page".
export type Tab = { id: string; label: ReactNode; href?: string; current?: boolean; onSelect?: () => void };
export function Tabs({ label, tabs }: { label: string; tabs: Tab[] }) {
  return <nav className="tabs" aria-label={label}><ul>{tabs.map(tab => <li key={tab.id}>
    {tab.href !== undefined
      ? <a className="tab" href={tab.href} aria-current={tab.current ? "page" : undefined}>{tab.label}</a>
      : <button type="button" className="tab" aria-current={tab.current ? "page" : undefined} onClick={tab.onSelect}>{tab.label}</button>}
  </li>)}</ul></nav>;
}

// Segmented: one of a few modes, such as the view switch. The choices are toggle buttons in a labelled group.
export type SegmentedOption<T extends string> = { value: T; label: ReactNode; icon?: IconName; disabled?: boolean };
export function Segmented<T extends string>({ label, options, value, onChange }: { label: string; options: SegmentedOption<T>[]; value: T; onChange: (value: T) => void }) {
  return <div className="segmented" role="group" aria-label={label}>{options.map(option =>
    <button key={option.value} type="button" aria-pressed={option.value === value} disabled={option.disabled} onClick={() => onChange(option.value)}>
      {option.icon && <Icon name={option.icon} />}{option.label}
    </button>)}</div>;
}

// Stepper: a wizard's steps, each done, current or to do. A step with onSelect can be revisited.
export type Step = { label: ReactNode; state: "done" | "current" | "todo"; onSelect?: () => void };
export function Stepper({ label, steps }: { label: string; steps: Step[] }) {
  return <ol className="stepper" aria-label={label}>{steps.map((step, i) => {
    const text = <><span className="stepper-number" aria-hidden="true">{step.state === "done" ? "✓" : i + 1}</span><span>{step.label}</span><span className="sr-only">{step.state === "done" ? " (done)" : step.state === "todo" ? " (to do)" : ""}</span></>;
    return <li key={i} className={`stepper-step is-${step.state}`} aria-current={step.state === "current" ? "step" : undefined}>
      {step.onSelect && step.state !== "current" ? <button type="button" onClick={step.onSelect}>{text}</button> : <span className="stepper-label">{text}</span>}
    </li>;
  })}</ol>;
}

// Pagination: "26–33 of 33" and the previous and next pages, in tabular figures.
export function Pagination({ page, pageSize, total, onPage, label = "Pagination" }: { page: number; pageSize: number; total: number; onPage: (page: number) => void; label?: string }) {
  const pages = Math.max(1, Math.ceil(total / pageSize));
  const from = total ? page * pageSize + 1 : 0, to = Math.min(total, (page + 1) * pageSize);
  return <nav className="pagination tabular-nums" aria-label={label}>
    <span>{from}–{to} of {total}</span>
    <button type="button" className="button button-secondary button-sm" disabled={page <= 0} onClick={() => onPage(page - 1)}>Previous</button>
    <button type="button" className="button button-secondary button-sm" disabled={page >= pages - 1} onClick={() => onPage(page + 1)}>Next</button>
  </nav>;
}
