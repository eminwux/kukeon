import { useId, type ReactNode } from "react";
import { Button, Radio, Stepper, buttonClass } from "@kukeon/ui";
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
  // The steps as a Stepper (#1953): done before the current one, to do after it. An open step can be revisited.
  return <section className="wizard new-path" aria-label={label}>
    <p className="description">{intro}</p>
    <Stepper label="Steps" steps={steps.map((item, i) => ({ label: item.title, state: i === current ? "current" : i < current ? "done" : "todo", onSelect: pending || i > open ? undefined : () => onStep(i) }))} />
    <div className="wizard-heading"><h2>{steps[current].title}</h2></div>
    <div className="wizard-body creation-form">
      <form id={form} className="new-path-form" onSubmit={event => {
        event.preventDefault();
        if (pending || !steps[current].ready) return;
        if (last) onCreate(); else onStep(current + 1);
      }}>
        {steps[current].content}
      </form>
      {last && options}
      {/* Next or Create (primary) leads, Back (secondary) follows, one size (#1953). */}
      <div className="form-actions wizard-actions">
        <Button type="submit" form={form} variant="primary" disabled={!steps[current].ready || (pending && !last)} busy={pending && last}>{!last ? "Next" : pending ? pendingLabel : "Create"}</Button>
        {last && actions}
        {current > 0 ? <Button disabled={pending} onClick={() => onStep(current - 1)}>Back</Button> : <a className={buttonClass({})} href={newLink()}>Back</a>}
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
  return <fieldset className="agent-harnesses choice-list" disabled={disabled}>
    <legend>{legend}</legend>
    <div className="agent-cards">{options.map(option => {
      const selected = !option.missing && option.value === value;
      return <Radio key={option.value} className={`agent-card${selected ? " is-selected" : ""}${option.missing ? " is-missing" : ""}`} name={name} value={option.value} checked={selected} disabled={option.missing} onChange={() => onChange(option.value)}
        label={<><strong>{option.title}</strong>{option.badge}</>} hint={option.detail && <span className="mono-id">{option.detail}</span>} />;
    })}</div>
  </fieldset>;
}
