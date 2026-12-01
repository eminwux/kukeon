// The create pages of Realms, Spaces and Stacks (#1857), by depth: their views, their routes and the parent
// a route prefills. No DOM, no network — unit-tested with node --test.
const kinds = ["realm", "space", "stack"];

// The view of each create page, which is also its route's first segment.
export const newScopeViews = kinds.map(kind => `new-${kind}`);

// parentParam reads a ?parent=[realm, …] value, at most limit names deep. Malformed JSON throws, which
// readRoute answers with home.
export function parentParam(value, limit) {
  const parent = JSON.parse(value ?? "[]");
  return Array.isArray(parent) && parent.every(name => typeof name === "string") ? parent.slice(0, limit) : [];
}

// newScopeRoute is the route of a create page; parent prefills as many levels as the kind has above it.
export function newScopeRoute(depth, parent = []) {
  const prefill = parent.slice(0, depth);
  return `/${newScopeViews[depth]}` + (prefill.length ? `?parent=${encodeURIComponent(JSON.stringify(prefill))}` : "");
}
