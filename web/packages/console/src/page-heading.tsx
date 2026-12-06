import { createContext, useContext, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { buttonClass } from "@kukeon/ui";
import { headingAction, type HeadingRoute } from "./heading-action.mjs";
import { routeHref } from "./router";

// The two places a page puts into its heading (#1952): the back link above the title and the actions beside it.
// PageHeading provides them; a page fills them with HeadingActions, whatever it renders below the heading.
type Slots = { back: HTMLElement | null; actions: HTMLElement | null };
type SlotSetters = { setBack: (element: HTMLElement | null) => void; setActions: (element: HTMLElement | null) => void };
const SlotsContext = createContext<Slots>({ back: null, actions: null });
const SettersContext = createContext<SlotSetters | undefined>(undefined);

export function HeadingSlotsProvider({ children }: { children: ReactNode }) {
  const [back, setBack] = useState<HTMLElement | null>(null);
  const [actions, setActions] = useState<HTMLElement | null>(null);
  const [setters] = useState<SlotSetters>(() => ({ setBack, setActions }));
  return <SettersContext.Provider value={setters}><SlotsContext.Provider value={{ back, actions }}>{children}</SlotsContext.Provider></SettersContext.Provider>;
}

// HeadingActions puts a page's back link and header actions into the page heading: at most one primary action,
// secondary ones and the "More actions" menu. Without a heading (no provider, or a screen without one) they
// render in place.
export function HeadingActions({ back, children }: { back?: ReactNode; children?: ReactNode }) {
  const slots = useContext(SlotsContext);
  const backLink = back && (slots.back ? createPortal(back, slots.back) : <div className="page-heading-back">{back}</div>);
  const actions = children && (slots.actions ? createPortal(children, slots.actions) : <div className="page-heading-actions">{children}</div>);
  return <>{backLink}{actions}</>;
}

// PageHeading is every page's heading: the title and, on a list, its one New <kind> button, the page's one
// filled button, which heading-action.mjs names per view. A list shows its count beside its search (#1952),
// not here. An entity's page adds its back link and actions through HeadingActions.
export function PageHeading({ title, context, route }: { title?: string; context?: string; route: HeadingRoute }) {
  const action = headingAction(route);
  const setters = useContext(SettersContext);
  return <div className="page-heading">
    <div className="page-heading-back" ref={setters?.setBack} />
    <div className="page-heading-row">
      <div className="page-heading-title">
        <h1 tabIndex={-1}>{title}</h1>
        {context && <p className="page-context mono-id">{context}</p>}
      </div>
      <div className="page-heading-actions" ref={setters?.setActions}>
        {action && <a className={buttonClass({ variant: "primary", className: "page-heading-action" })} href={routeHref(action.route)}>{action.label}</a>}
      </div>
    </div>
  </div>;
}
