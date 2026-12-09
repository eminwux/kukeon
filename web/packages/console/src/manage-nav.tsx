import { catalogTitles, daemonLink, imagesLink, listLink, majordomoLink, overviewLink, sourcesLink, teamsLink, titles, type Route } from "./routes";
import { identitiesLink } from "./connector-ui";
import { newScopeViews } from "./scope-route.mjs";
import { routeHref } from "./router";
import { ExtensionNavLinks } from "./extensions";

// The Manage sidebar (#1635): one flat list of the resource and administration pages, in place of the
// horizontal row and its OPERATE and CONFIGURE groups. Every new kind adds one line here, not one link
// to a row that wraps.
export function ManageNav({ route }: { route: Route }) {
  const activeDepth = route.view === "resource" ? Math.min(route.scope.length - 1, 3) : titles.findIndex(title => title.toLowerCase() === route.view);
  const scoped = (depth: number) => ({ title: titles[depth], href: listLink(depth), active: activeDepth === depth || route.view === newScopeViews[depth] });
  const links = [
    { title: "Overview", href: overviewLink(), active: route.view === "dashboard" },
    scoped(0), scoped(1), scoped(2), scoped(3),
    ...Object.entries(catalogTitles).map(([kind, title]) => ({ title, href: routeHref(`/${kind}`), active: route.view === kind || (kind === "blueprints" && route.view === "new-blueprint") || (kind === "configs" && route.view === "new-config") || (kind === "volumes" && route.view === "new-volume") || (kind === "secrets" && route.view === "new-secret") })),
    { title: "Identities", href: identitiesLink(), active: route.view === "identities" },
    { title: "Teams", href: teamsLink(), active: route.view === "teams" || route.view === "new-team" },
    { title: "Majordomo", href: majordomoLink(), active: route.view === "majordomo" },
    { title: "Sources", href: sourcesLink(), active: route.view === "sources" || route.view === "new-source" },
    { title: "Images", href: imagesLink(), active: route.view === "images" },
    { title: "Daemon", href: daemonLink(), active: route.view === "daemon" || route.view === "daemon-logs" || route.view === "daemon-connectors" || route.view === "health" },
  ];
  return <nav className="manage-nav" aria-label="Manage navigation">
    <ul>{links.map(link => <li key={link.title}><a className="manage-link" href={link.href} aria-current={link.active ? "page" : undefined}>{link.title}</a></li>)}
      {/* The mounted extensions' Manage entries (#1754) follow the console's own. */}
      <ExtensionNavLinks section="manage" active={route.view === "extension" ? { id: route.extension ?? "", path: route.extensionPath ?? "" } : undefined} /></ul>
  </nav>;
}
