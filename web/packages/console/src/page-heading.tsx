import { headingAction } from "./heading-action.mjs";
import { routeHref } from "./router";

// PageHeading is every page's heading: the title, and on a list its count and its one New <kind> button, which
// heading-action.mjs names per view.
export function PageHeading({ title, context, count, route }: { title?: string; context?: string; count?: number; route: { view: string; scope: string[]; parent?: string[] } }) {
  const action = headingAction(route);
  return <div className="page-heading">
    <h1 tabIndex={-1}>{title}</h1>
    {count !== undefined && <span className="badge page-heading-count">{count}<span className="sr-only"> in total</span></span>}
    {context && <p className="page-context mono-id">{context}</p>}
    {action && <a className="header-action page-heading-action" href={routeHref(action.route)}>{action.label}</a>}
  </div>;
}
