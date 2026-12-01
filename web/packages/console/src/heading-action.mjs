import { newIdentityRoute } from "./connectors.mjs";
import { newScopeRoute } from "./scope-route.mjs";
import { newSourceRoute, newTeamRoute } from "./teams.mjs";

// The one New <kind> button of a list (docs/web-ui-design.md, Entity CRUDL guideline): its label and the route
// it opens, by the list's view. A list without a row has no button.
const actions = {
  cells: { label: "New cell", route: "/new" },
  blueprints: { label: "New blueprint", route: "/new-blueprint" },
  configs: { label: "New config", route: "/new-config" },
  volumes: { label: "New volume", route: "/new-volume" },
  secrets: { label: "New secret", route: "/new-secret" },
  teams: { label: "New team", route: newTeamRoute },
  sources: { label: "New source", route: newSourceRoute },
};

// The scope lists, by depth. Their button prefills the parent the list is filtered to.
const scopeLists = ["realms", "spaces", "stacks"];

// headingAction is the button of the list a route shows; an entity's page, which has a scope, has none.
export function headingAction(route) {
  if (route.scope.length) return undefined;
  const depth = scopeLists.indexOf(route.view);
  if (depth >= 0) return { label: `New ${route.view.slice(0, -1)}`, route: newScopeRoute(depth, route.parent) };
  // The Identities list is one tab of its page: Assignments, Defaults and the wizard are sections of the same
  // view. Its button opens the wizard on the connector the list is filtered on.
  if (route.view === "identities") return route.section || route.action ? undefined : { label: "New identity", route: newIdentityRoute(route.connector) };
  return Object.hasOwn(actions, route.view) ? actions[route.view] : undefined;
}
