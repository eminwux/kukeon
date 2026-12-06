import { useId, type ReactNode } from "react";
import { ScopePath } from "./status.js";

// PageHeader (#1950): the title, its scope path, an optional back link and at most one primary action.
export function PageHeader({ title, scope, back, action, children }: {
  title: string;
  scope?: string[];
  back?: { href: string; label: string };
  // The page's one primary action; secondary actions go in a Toolbar.
  action?: ReactNode;
  children?: ReactNode;
}) {
  return <header className="page-header">
    {back && <a className="page-header-back" href={back.href}>← {back.label}</a>}
    <div className="page-header-row">
      <div className="page-header-title"><h1 title={title} tabIndex={-1}>{title}</h1>{scope && scope.length > 0 && <ScopePath parts={scope} />}</div>
      {action && <div className="page-header-action">{action}</div>}
    </div>
    {children}
  </header>;
}

// Section replaces .panel: a titled surface with optional actions in its heading row. It is the region its title
// names, or label when the region needs a longer name than the heading.
export function Section({ title, label, level = 2, actions, children, className = "" }: { title: string; label?: string; level?: 2 | 3; actions?: ReactNode; children: ReactNode; className?: string }) {
  const id = useId();
  const Heading = level === 3 ? "h3" : "h2";
  return <section className={`section ${className}`.trim()} {...label ? { "aria-label": label } : { "aria-labelledby": id }}>
    <div className="section-heading"><Heading id={id}>{title}</Heading>{actions && <div className="section-actions">{actions}</div>}</div>
    <div className="section-body">{children}</div>
  </section>;
}

// Toolbar: a labelled group of controls in a row that wraps on narrow screens. Each control keeps its own Tab
// stop, so it is a group rather than an ARIA toolbar.
export function Toolbar({ label, children }: { label: string; children: ReactNode }) {
  return <div className="ui-toolbar" role="group" aria-label={label}>{children}</div>;
}
