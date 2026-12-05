import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { Button } from "./button.js";
import { Icon } from "./icons.js";

// Notice (#1950): an info, warning or danger message in the page, with an optional action. A danger notice
// is an alert; the others are announced politely.
export function Notice({ tone = "info", title, action, children }: { tone?: "info" | "warning" | "danger"; title?: ReactNode; action?: ReactNode; children?: ReactNode }) {
  return <div className={`notice notice-${tone}`} role={tone === "danger" ? "alert" : "status"}>
    <Icon name={tone === "info" ? "info" : "warning"} />
    <div className="notice-body">{title && <p className="notice-title">{title}</p>}{children}</div>
    {action && <div className="notice-action">{action}</div>}
  </div>;
}

// CollectionState: what a list shows instead of rows (loading, empty, no results for the filter, or failed),
// with the action that moves on from it (create the first one, clear the filter, retry).
export type CollectionStateKind = "loading" | "empty" | "no-results" | "failed";
export function CollectionState({ state, noun, detail, action }: { state: CollectionStateKind; noun: string; detail?: ReactNode; action?: ReactNode }) {
  const title = state === "loading" ? `Loading ${noun}…` : state === "empty" ? `No ${noun} yet` : state === "no-results" ? `No ${noun} match` : `Couldn't load ${noun}`;
  return <div className={`collection-state is-${state}`} role={state === "failed" ? "alert" : "status"} aria-busy={state === "loading" || undefined}>
    <p className="collection-state-title">{title}</p>
    {detail && <p className="collection-state-detail">{detail}</p>}
    {action && state !== "loading" && <div className="collection-state-action">{action}</div>}
  </div>;
}

// Toast: a short-lived message in the toast stack, with a dismiss button.
export function Toast({ tone = "info", title, children, onDismiss }: { tone?: "success" | "info" | "warning" | "danger"; title?: ReactNode; children: ReactNode; onDismiss: () => void }) {
  return <div className={`toast ui-toast ${tone === "danger" ? "error" : tone}`} role={tone === "danger" ? "alert" : "status"}>
    <span className="toast-icon" aria-hidden="true" />
    <div className="toast-body">{title && <p className="toast-title">{title}</p>}<p>{children}</p></div>
    <Button icon="remove" label="Dismiss" size="sm" className="toast-close" onClick={onDismiss} />
  </div>;
}

// Dialog: a modal <dialog>, opened with showModal so focus is trapped and Escape closes it. The footer holds
// the actions, the primary one last.
export function Dialog({ open, title, onClose, children, actions }: { open: boolean; title: string; onClose: () => void; children: ReactNode; actions?: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => {
    const dialog = ref.current;
    if (!dialog) return;
    if (open && !dialog.open) dialog.showModal();
    if (!open && dialog.open) dialog.close();
  }, [open]);
  return <dialog ref={ref} className="ui-dialog" aria-labelledby={id} onClose={() => { if (open) onClose(); }}>
    <div className="ui-dialog-heading"><h2 id={id}>{title}</h2><Button icon="remove" label="Close" size="sm" onClick={onClose} /></div>
    <div className="ui-dialog-body">{children}</div>
    {actions && <div className="ui-dialog-actions">{actions}</div>}
  </dialog>;
}

// Menu: a button that opens a list of actions. Arrow keys move between them, Escape and a click outside
// close it and return focus to the button.
export type MenuItem = { label: string; onSelect: () => void; danger?: boolean; disabled?: boolean };
export function Menu({ label, items, children }: { label: string; items: MenuItem[]; children?: ReactNode }) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const id = useId();
  const itemsOf = () => [...root.current?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]:not(:disabled)') ?? []];
  const close = (refocus: boolean) => { setOpen(false); if (refocus) trigger.current?.focus(); };
  useEffect(() => {
    if (!open) return;
    itemsOf()[0]?.focus();
    const outside = (event: PointerEvent) => { if (!root.current?.contains(event.target as Node)) close(false); };
    document.addEventListener("pointerdown", outside);
    return () => document.removeEventListener("pointerdown", outside);
  }, [open]);
  const onKeyDown = (event: KeyboardEvent) => {
    const list = itemsOf(), at = list.indexOf(document.activeElement as HTMLButtonElement);
    if (event.key === "Escape") { event.preventDefault(); close(true); }
    else if (event.key === "ArrowDown" || event.key === "ArrowUp") { event.preventDefault(); list[(at + (event.key === "ArrowDown" ? 1 : list.length - 1)) % list.length]?.focus(); }
    else if (event.key === "Home" || event.key === "End") { event.preventDefault(); list[event.key === "Home" ? 0 : list.length - 1]?.focus(); }
    else if (event.key === "Tab") close(false);
  };
  return <div className="menu" ref={root} onKeyDown={open ? onKeyDown : undefined}>
    <button ref={trigger} type="button" className="button button-secondary button-md" aria-haspopup="menu" aria-expanded={open} aria-controls={open ? id : undefined} onClick={() => setOpen(!open)}>{children ?? label}</button>
    {open && <ul className="menu-list" id={id} role="menu" aria-label={label}>{items.map(item => <li key={item.label} role="none">
      <button type="button" role="menuitem" tabIndex={-1} className={item.danger ? "is-danger" : undefined} disabled={item.disabled} onClick={() => { close(true); item.onSelect(); }}>{item.label}</button>
    </li>)}</ul>}
  </div>;
}
