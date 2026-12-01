// The one New <kind> button of a list (docs/web-ui-design.md, Entity CRUDL guideline): its label and the route
// it opens, by the list's view. A list without a row has no button.
const actions = {
  cells: { label: "New cell", route: "/new" },
  blueprints: { label: "New blueprint", route: "/new-blueprint" },
  configs: { label: "New config", route: "/new-config" },
  volumes: { label: "New volume", route: "/new-volume" },
  secrets: { label: "New secret", route: "/new-secret" },
};

// headingAction is the button of the list a route shows; an entity's page, which has a scope, has none.
export function headingAction(route) {
  return route.scope.length ? undefined : Object.hasOwn(actions, route.view) ? actions[route.view] : undefined;
}
