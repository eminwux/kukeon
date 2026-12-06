import { createContext, useContext, useId, type InputHTMLAttributes, type Ref, type ReactNode, type SelectHTMLAttributes, type TextareaHTMLAttributes } from "react";

// Form controls (#1950): one label, hint, error and required style. A Field gives its control an id, and
// points aria-describedby at the hint and the error, so Input, Select and Textarea inside it need no wiring.
type FieldState = { id: string; describedBy?: string; invalid: boolean; required: boolean };
const FieldContext = createContext<FieldState | undefined>(undefined);

export function Field({ label, hint, error, required = false, className = "", children }: {
  label: ReactNode;
  hint?: ReactNode;
  error?: ReactNode;
  required?: boolean;
  className?: string;
  children: ReactNode;
}) {
  const id = useId();
  const describedBy = [hint ? `${id}-hint` : "", error ? `${id}-error` : ""].filter(Boolean).join(" ") || undefined;
  return <div className={`field${error ? " is-invalid" : ""} ${className}`.trim()}>
    <label className="field-label" htmlFor={id}>{label}{required && <span className="field-required"> (required)</span>}</label>
    {hint && <p className="field-hint" id={`${id}-hint`}>{hint}</p>}
    <FieldContext.Provider value={{ id, describedBy, invalid: !!error, required }}>{children}</FieldContext.Provider>
    {error && <p className="field-error" id={`${id}-error`}>{error}</p>}
  </div>;
}

// The attributes a control inside a Field takes from it; its own props win.
function useFieldProps(props: { id?: string; required?: boolean; "aria-invalid"?: boolean | "true" | "false" | "grammar" | "spelling"; "aria-describedby"?: string }) {
  const field = useContext(FieldContext);
  return {
    id: props.id ?? field?.id,
    required: props.required ?? (field?.required || undefined),
    "aria-invalid": props["aria-invalid"] ?? (field?.invalid || undefined),
    "aria-describedby": props["aria-describedby"] ?? field?.describedBy,
  };
}

// ref reaches the <input> (React 19 passes it as a prop).
export function Input({ className = "", ...props }: InputHTMLAttributes<HTMLInputElement> & { ref?: Ref<HTMLInputElement> }) {
  return <input {...props} {...useFieldProps(props)} className={`input ${className}`.trim()} />;
}

export function Select({ className = "", children, ...props }: SelectHTMLAttributes<HTMLSelectElement>) {
  return <select {...props} {...useFieldProps(props)} className={`select ${className}`.trim()}>{children}</select>;
}

export function Textarea({ className = "", ...props }: TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return <textarea {...props} {...useFieldProps(props)} className={`textarea ${className}`.trim()} />;
}

// Checkbox and Radio carry their own label; the whole row is the hit target.
type ChoiceProps = Omit<InputHTMLAttributes<HTMLInputElement>, "type"> & { label: ReactNode; hint?: ReactNode };
function Choice({ type, label, hint, className = "", ...props }: ChoiceProps & { type: "checkbox" | "radio" }) {
  const id = useId();
  return <label className={`choice ${className}`.trim()}>
    <input {...props} type={type} aria-describedby={hint ? `${id}-hint` : props["aria-describedby"]} />
    <span className="choice-text"><span>{label}</span>{hint && <span className="field-hint" id={`${id}-hint`}>{hint}</span>}</span>
  </label>;
}
export function Checkbox(props: ChoiceProps) { return <Choice {...props} type="checkbox" />; }
export function Radio(props: ChoiceProps) { return <Choice {...props} type="radio" />; }

// Switch is an on/off setting that applies at once: a button with role="switch", as the Settings page has. Its
// label and optional hint lead the row; the control sits at the row's end (#1953).
export function Switch({ label, hint, checked, onChange, disabled = false, busy = false, className = "" }: {
  label: ReactNode;
  hint?: ReactNode;
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled?: boolean;
  busy?: boolean;
  className?: string;
}) {
  const id = useId();
  return <span className={`switch ${className}`.trim()}>
    <span className="switch-label"><span id={`${id}-label`}>{label}</span>{hint && <span className="field-hint" id={`${id}-hint`}>{hint}</span>}</span>
    <button type="button" role="switch" aria-checked={checked} aria-labelledby={`${id}-label`} aria-describedby={hint ? `${id}-hint` : undefined} aria-busy={busy || undefined} disabled={disabled || busy} onClick={() => onChange(!checked)}>
      <span className="switch-track" aria-hidden="true"><span className="switch-thumb" /></span>
      <span className="switch-text" aria-hidden="true">{checked ? "On" : "Off"}</span>
    </button>
  </span>;
}
