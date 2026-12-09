import { currentRoutePath, routeHref } from "./router";
import { returnPath } from "./connectors.mjs";
import { manualSeed, newOptions, type ManualSeed, type NewOption } from "./new-entry.mjs";
import { newScopeViews, parentParam } from "./scope-route.mjs";
import { configRoute, newTeamRoute, sourcesRoute, teamsRoute } from "./teams.mjs";

export const kinds = ["realm", "space", "stack", "cell", "container"];
export const titles = ["Realms", "Spaces", "Stacks", "Cells"];
export const catalogTitles: Record<string, string> = { blueprints: "Blueprints", configs: "Configs", volumes: "Volumes", secrets: "Secrets" };
export type Route = { view: string; scope: string[]; parent: string[]; document: boolean; config?: string[]; manual?: ManualSeed; blueprint?: string[]; target?: string[]; edit?: boolean; action?: string; identity?: string[]; state?: string; sync?: string; connector?: string; section?: string; identityType?: string; extension?: string; extensionPath?: string; returnTo?: string };

// Home is the Workbench grid (#1635); the Overview, the first Manage page, lives at #/resources.
const HOME = (): Route => ({ view: "workbench", scope: [], parent: [], document: false });
export function homeLink(): string {
  return routeHref("/");
}
export function overviewLink(): string {
  return routeHref("/resources");
}

export function readRoute(): Route {
  try {
    const raw = currentRoutePath();
    const [path, query] = raw.split("?");
    const params = new URLSearchParams(query);
    // The Workbench grid is home: #/, the empty hash, #/workspace without a cell scope and unparsable
    // hashes land on it.
    if (!path || path === "/" || path === "/workspace") return HOME();
    const parts = path.split("/").filter(Boolean).map(decodeURIComponent);
    // #/new is the New page (#1854), #/new/<option> one of its paths; anything else under it is the chooser.
    // A realm named "new" opens at #/resource/new.
    if (parts[0] === "new") return { view: "new", scope: [], parent: [], document: false, action: newOptions.find(option => option === parts[1] && parts.length === 2) };
    // #/new-cell is the full form: ?config=[scope…, name] opens it on that Config, ?manual={image, command,
    // name} opens its Manual form with those values.
    if (parts[0] === "new-cell") {
      let config: unknown;
      try { config = JSON.parse(params.get("config") ?? "null"); } catch { config = null; }
      return { view: "new-cell", scope: [], parent: [], document: false, config: Array.isArray(config) && config.every(value => typeof value === "string") ? config.slice(0, 4) : undefined, manual: manualSeed(params.get("manual")) };
    }
    // #/new-config?blueprint=[scope…, name] opens the blueprint's form.
    if (parts[0] === "new-config") {
      let blueprint: unknown;
      try { blueprint = JSON.parse(params.get("blueprint") ?? "null"); } catch { blueprint = null; }
      return { view: "new-config", scope: [], parent: [], document: false, blueprint: Array.isArray(blueprint) && blueprint.every(value => typeof value === "string") ? blueprint.slice(0, 4) : undefined };
    }
    // #/agents/new, the historical New agent page (#1692), opens the Standalone agent path.
    if (parts[0] === "agents" && parts[1] === "new" && parts.length === 2) return { view: "new", scope: [], parent: [], document: false, action: "standalone" };
    // #/new-blueprint opens a new Blueprint's document (#1855).
    if (parts[0] === "new-blueprint") return { view: "new-blueprint", scope: [], parent: [], document: false };
    // #/new-volume opens the New volume page (#1856).
    if (parts[0] === "new-volume") return { view: "new-volume", scope: [], parent: [], document: false };
    // #/new-secret opens the New secret page.
    if (parts[0] === "new-secret") return { view: "new-secret", scope: [], parent: [], document: false };
    // #/new-realm, #/new-space?parent=[realm] and #/new-stack?parent=[realm, space] open the create page of a
    // scope (#1857), with its parent prefilled.
    const newScopeDepth = newScopeViews.indexOf(parts[0]);
    if (newScopeDepth >= 0) return { view: parts[0], scope: [], parent: parentParam(params.get("parent"), newScopeDepth), document: false };
    // The identity routes (#1790): #/identities lists every identity, ?connector=<name> filters it, and with
    // ?scope=[realm, space, stack] it opens the Defaults tab on that scope (#1812);
    // #/identities/assignments is the Assignments tab; #/identities/new is the New identity wizard, which the
    // historical #/identities/<name>/new-identity?scope=[…] and …/new-login?scope=[…] open on that connector;
    // …/rotate-identity?identity=[realm, space?, stack?, name] is the rotate form.
    // #/identities/<name>/identity?identity=[…] and …/login?identity=[…] are the page of one Secret identity
    // and of one login identity (#1805): a connector can hold both under the same name and scope.
    // The connector catalog is the Daemon page's Connectors tab: #/daemon/connectors and
    // #/daemon/connectors/<name>. The historical #/connectors routes open the matching new page.
    if (parts[0] === "identities" || parts[0] === "connectors") {
      let target: unknown;
      try { target = JSON.parse(params.get("scope") ?? "null"); } catch { target = null; }
      let identity: unknown;
      try { identity = JSON.parse(params.get("identity") ?? "null"); } catch { identity = null; }
      const scope = Array.isArray(target) && target.every(value => typeof value === "string") ? target.slice(0, 3) : undefined;
      const action = parts[2] === "new-identity" || parts[2] === "rotate-identity" || (parts[0] === "identities" && (parts[2] === "new-login" || parts[2] === "identity" || parts[2] === "login")) ? parts[2] : undefined;
      // A connector opened on a scope with no action — the historical "Set a default" links,
      // #/identities?connector=<name>&scope=[…] and #/connectors/<name>?scope=[…] — is the Defaults tab (#1812).
      const identities = (connector: string | undefined, section?: string): Route => ({ view: "identities", scope: action && connector ? [connector] : [], parent: [], document: false, target: scope, action, identity: action && Array.isArray(identity) && identity.length >= 2 && identity.every(value => typeof value === "string") ? identity.slice(0, 4) : undefined, ...(connector && !action ? { connector } : {}), ...(section ? { section } : !action && connector && scope ? { section: "defaults" } : {}) });
      if (parts[0] === "connectors") {
        // #/connectors/<name>/new-identity, …/rotate-identity, and a connector page opened on a scope (the
        // historical "Set a default" link) are identity pages now; the rest is the catalog.
        if (parts[1] && (action || scope)) return identities(parts[1]);
        return { view: "daemon-connectors", scope: parts.slice(1, 2), parent: [], document: false };
      }
      if (parts[1] === "assignments" && !parts[2]) return identities(undefined, "assignments");
      // #/identities/defaults is the Defaults tab (#1812): ?scope=[…] the scope it opens on, ?connector= the
      // connector whose rows come first.
      if (parts[1] === "defaults" && !parts[2]) return identities(params.get("connector") || undefined, "defaults");
      // #/identities/new is the New identity wizard (#1812): ?connector= the connector it was opened on,
      // ?type=<connector>/<card> the type step 2 opens on, ?scope=[…] where the identity is stored.
      if (parts[1] === "new" && !parts[2]) {
        const connector = params.get("connector") || undefined;
        const identityType = params.get("type") || undefined;
        // ?return=<route path> is the page to go back to once the identity is created (#2008).
        const returnTo = returnPath(params.get("return"));
        return { view: "identities", scope: [], parent: [], document: false, target: scope, section: "new", ...(connector ? { connector } : {}), ...(identityType ? { identityType } : {}), ...(returnTo ? { returnTo } : {}) };
      }
      return identities(params.get("connector") || (action ? parts[1] : parts[1] || undefined));
    }
    // #/teams lists the stored teams; #/teams/<name> opens one team, #/teams/<name>/edit and
    // #/teams/<name>/export its Edit team and Export screens (#1644).
    if (parts[0] === "teams") return { view: "teams", scope: parts.slice(1, 2), parent: [], document: false, action: parts[1] && (parts[2] === "edit" || parts[2] === "export") ? parts[2] : undefined };
    // #/majordomo is the Majordomo page (#2004): its interactive Configs, their cells and Enable. It shadows the
    // historical short link to a realm named majordomo, which #/resource/majordomo keeps opening.
    // ?return=<route path> is the page Enable goes back to (#2008).
    if (parts[0] === "majordomo") { const returnTo = returnPath(params.get("return")); return { view: "majordomo", scope: [], parent: [], document: false, ...(returnTo ? { returnTo } : {}) }; }
    // #/new-team opens the New team wizard, like #/new-config: no team name is reserved.
    if (parts[0] === "new-team") return { view: "new-team", scope: [], parent: [], document: false };
    // #/sources lists the stored Sources; #/sources/<name> opens one, #/sources/<name>/edit its form (#1858).
    if (parts[0] === "sources") return { view: "sources", scope: parts.slice(1, 2), parent: [], document: false, action: parts[1] && parts[2] === "edit" ? "edit" : undefined };
    // #/new-source opens the New source page: no Source name is reserved.
    if (parts[0] === "new-source") return { view: "new-source", scope: [], parent: [], document: false };
    // The Daemon page's tabs: #/daemon (Status, the connectivity check), #/daemon/health (Health,
    // majordomo's sweep reports and schedule), #/daemon/logs and #/daemon/connectors (the connector catalog,
    // #1790). #/health is the historical Health route.
    if (parts[0] === "health") return { view: "health", scope: [], parent: [], document: false };
    if (parts[0] === "daemon" && parts[1] === "connectors") return { view: "daemon-connectors", scope: parts.slice(2, 3), parent: [], document: false };
    if (parts[0] === "daemon") return { view: parts[1] === "logs" ? "daemon-logs" : parts[1] === "health" ? "health" : "daemon", scope: [], parent: [], document: false };
    // #/ext/<extension id>/<path> is a console extension's route (#1754).
    if (parts[0] === "ext") return { view: "extension", scope: [], parent: [], document: false, extension: parts[1] ?? "", extensionPath: parts.slice(2).join("/") };
    // #/settings is the Settings page and its one section, Profile (#1745); #/settings/profile and any
    // other section open it too, so links from when General was a section of its own keep working.
    if (parts[0] === "settings") return { view: "settings", scope: [], parent: [], document: false };
    if (parts[0] === "workspace") return parts.length === 5 ? { view: "workspace", scope: parts.slice(1), parent: [], document: false } : HOME();
    if (path === "/resources" || path === "/administration" || path === "/dashboard") return { view: "dashboard", scope: [], parent: [], document: false };
    // #/images/<realm>/<image reference>; the reference is one encoded segment.
    if (parts[0] === "images") return { view: "images", scope: parts.slice(1, 3), parent: [], document: false };
    // #/<kind>/<scope…>/<name>?edit=1 opens a Secret with its Replace value form, and a Blueprint, a Config or
    // a Volume with its document editor.
    if (Object.keys(catalogTitles).includes(parts[0])) return { view: parts[0], scope: parts.slice(1, 6), parent: [], document: params.has("document"), edit: params.has("edit") };
    // #/resource/<scope…>?edit=1 opens a Realm, a Space or a Stack with its document editor.
    if (parts[0] === "resource") return { view: "resource", scope: parts.slice(1, 6), parent: [], document: params.has("document"), edit: params.has("edit") };
    if (titles.some(title => title.toLowerCase() === parts[0])) {
      const parent = parentParam(params.get("parent"), 4);
      // ?state= and ?sync= preselect the Cells table's State and Sync filters (#1635, #1817).
      const state = params.get("state") ?? undefined;
      const sync = params.get("sync") ?? undefined;
      return { view: parts[0], scope: [], parent, document: false, ...(state ? { state } : {}), ...(sync ? { sync } : {}) };
    }
    // Historical hierarchy bookmarks have no /resource prefix.
    return { view: "resource", scope: parts.slice(0, 5), parent: [], document: false };
  } catch { return HOME(); }
}

// The cell terminal keeps its historical #/workspace/<realm>/<space>/<stack>/<cell> route.
export function workspaceLink(scope: string[]): string {
  return routeHref("/workspace/" + scope.map(encodeURIComponent).join("/"));
}
export function newLink(option?: NewOption): string {
  return routeHref("/new" + (option ? `/${option}` : ""));
}
export function newCellLink(config?: string[]): string {
  return routeHref("/new-cell" + (config?.length ? `?config=${encodeURIComponent(JSON.stringify(config))}` : ""));
}
// manualCellLink opens the Manual form with a Shell's values (#1854).
export function manualCellLink(seed: ManualSeed): string {
  return routeHref(`/new-cell?manual=${encodeURIComponent(JSON.stringify(seed))}`);
}
export function newConfigLink(blueprint?: string[]): string {
  return routeHref("/new-config" + (blueprint?.length ? `?blueprint=${encodeURIComponent(JSON.stringify(blueprint))}` : ""));
}
export function newAgentLink(): string {
  return newLink("standalone");
}
// catalogPageLink opens a catalog document's page; edit opens a Secret's Replace value form or a Blueprint's,
// Config's or Volume's document editor.
export function catalogPageLink(kind: string, scope: string[], options: { document?: boolean; edit?: boolean } = {}): string {
  return routeHref(`/${kind}/` + scope.map(encodeURIComponent).join("/") + (options.document ? "?document=1" : options.edit ? "?edit=1" : ""));
}
export function settingsLink(): string {
  return routeHref("/settings");
}
// majordomoLink opens the Majordomo page; returnTo, a route path, is where Enable goes once majordomo starts.
export function majordomoLink(returnTo?: string): string {
  return routeHref("/majordomo" + (returnPath(returnTo) ? `?return=${encodeURIComponent(returnTo!)}` : ""));
}
export function healthLink(): string {
  return routeHref("/daemon/health");
}
export function daemonLink(section?: "logs" | "connectors"): string {
  return routeHref("/daemon" + (section ? `/${section}` : ""));
}
export function imagesLink(realm?: string, ref?: string): string {
  return routeHref("/images" + [realm, ref].filter((value): value is string => !!value).map(value => "/" + encodeURIComponent(value)).join(""));
}
// resourceLink opens a resource's page; edit opens a Realm's, Space's or Stack's document editor.
export function resourceLink(scope: string[], document = false, edit = false): string {
  return routeHref("/resource/" + scope.map(encodeURIComponent).join("/") + (document ? "?document=1" : edit ? "?edit=1" : ""));
}
export function listLink(depth: number, parent: string[] = [], state?: string): string {
  const query = [parent.length ? `parent=${encodeURIComponent(JSON.stringify(parent))}` : "", state ? `state=${encodeURIComponent(state)}` : ""].filter(Boolean).join("&");
  return routeHref(`/${titles[depth].toLowerCase()}` + (query ? `?${query}` : ""));
}
export function teamsLink(name?: string, section?: "edit" | "export"): string {
  return routeHref(teamsRoute(name, section));
}
export function newTeamLink(): string {
  return routeHref(newTeamRoute);
}
export function sourcesLink(name?: string, section?: "edit"): string {
  return routeHref(sourcesRoute(name, section));
}
// configPageLink opens a Config's page from its scope and name.
export function configPageLink(scope: string[], name: string): string {
  return routeHref(configRoute(scope, name));
}
// apiPath is the API path of a resource, relative to the transport's apiBase.
export function apiPath(scope: string[]): string {
  return "/" + scope.map((name, i) => `${kinds[i]}s/${encodeURIComponent(name)}`).join("/");
}
