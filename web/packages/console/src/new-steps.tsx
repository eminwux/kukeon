import { useId, type ReactNode } from "react";
import { newLink } from "./routes";

// The step frame every path of the New page (#1854) uses: the step bar, the step's fields, and one action
// row with Back, then Next or Create. A step opens once every step before it is ready, so an answer that
// stops being valid brings its step back. The answers live in NewPage: stepping never clears them.
// The last step may hold options between its fields and the action row (#1901). They sit outside the step's
// form, so a form of their own, such as a new identity's, never submits the step: Create names the form.

export type Step = { title: string; ready: boolean; content: ReactNode };

export function StepFrame({ label, intro, steps, step, onStep, pending, pendingLabel = "Creating…", onCreate, options, actions, children }: {
  label: string;
  intro: ReactNode;
  steps: Step[];
  step: number;
  onStep: (step: number) => void;
  pending: boolean;
  pendingLabel?: string;
  onCreate: () => void;
  // Shown between the last step's fields and Create.
  options?: ReactNode;
  // Shown next to Create, on the last step.
  actions?: ReactNode;
  // Shown below the action row on every step: failures, notes and the link to the full form.
  children?: ReactNode;
}) {
  const blocked = steps.findIndex(item => !item.ready);
  const open = blocked < 0 ? steps.length - 1 : blocked;
  const current = Math.min(step, open);
  const last = current === steps.length - 1;
  const form = useId();
  return <section className="panel new-path" aria-label={label}>
    <div className="panel-heading"><h2>{label}</h2><span className="badge">Step {current + 1} of {steps.length}</span></div>
    <div className="panel-body creation-form">
      <p className="description">{intro}</p>
      <ol className="wizard-steps" aria-label="Steps">{steps.map((item, i) => <li key={item.title}><button type="button" className="text-button" aria-current={i === current ? "step" : undefined} disabled={pending || i > open} onClick={() => onStep(i)}>{i + 1}. {item.title}</button></li>)}</ol>
      <form id={form} className="new-path-form" onSubmit={event => {
        event.preventDefault();
        if (pending || !steps[current].ready) return;
        if (last) onCreate(); else onStep(current + 1);
      }}>
        {steps[current].content}
      </form>
      {last && options}
      <div className="form-actions">
        {current > 0 ? <button type="button" disabled={pending} onClick={() => onStep(current - 1)}>Back</button> : <a className="document-action" href={newLink()}>Back</a>}
        <button type="submit" form={form} className="primary-action" disabled={pending || !steps[current].ready}>{!last ? "Next" : pending ? pendingLabel : "Create"}</button>
        {last && actions}
      </div>
      {children}
    </div>
  </section>;
}

// ChoiceCards picks one value from a short list, as the harness cards of #1692 do.
export function ChoiceCards({ legend, name, options, value, disabled, onChange }: {
  legend: string;
  name: string;
  options: { value: string; title: string; detail?: ReactNode; badge?: ReactNode; missing?: boolean }[];
  value: string;
  disabled: boolean;
  onChange: (value: string) => void;
}) {
  return <fieldset className="agent-harnesses" disabled={disabled}>
    <legend>{legend}</legend>
    <div className="agent-cards">{options.map(option => {
      const selected = !option.missing && option.value === value;
      return <label key={option.value} className={`agent-card panel${selected ? " is-selected" : ""}${option.missing ? " is-missing" : ""}`}>
        <input type="radio" name={name} value={option.value} checked={selected} disabled={option.missing} onChange={() => onChange(option.value)} />
        <strong>{option.title}</strong>
        {option.detail && <span className="description mono-id">{option.detail}</span>}
        {option.badge}
      </label>;
    })}</div>
  </fieldset>;
}
