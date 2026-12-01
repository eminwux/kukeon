// The document New blueprint starts from. The browser does not parse YAML: the metadata is a block of text it
// wrote itself, replaced as a whole when the name or the scope changes.

const coordinates = ["realm", "space", "stack"];

// Values are quoted, so that one like "true" or "1" stays a string.
function metadataBlock(name, scope) {
  const lines = [`  name: ${JSON.stringify(name)}`];
  scope.forEach((value, i) => lines.push(`  ${coordinates[i]}: ${JSON.stringify(value)}`));
  return `metadata:\n${lines.join("\n")}\n`;
}

// newBlueprintDocument is a minimal CellBlueprint with that name, in the [realm, space, stack] scope.
export function newBlueprintDocument(name, scope) {
  return `apiVersion: v1beta1
kind: CellBlueprint
${metadataBlock(name, scope)}spec:
  cell:
    containers:
      - id: main
        image: docker.io/library/debian:stable-slim
        command: sleep
        args:
          - infinity
`;
}

// hasTarget is true while the document still carries the metadata written for that name and scope.
export function hasTarget(text, { name, scope }) {
  return text.includes(metadataBlock(name, scope));
}

// retarget moves the document to another name and scope and keeps every other edit. A document whose metadata
// was edited by hand is returned as it is: it decides its own name and scope.
export function retarget(text, from, to) {
  return text.replace(metadataBlock(from.name, from.scope), () => metadataBlock(to.name, to.scope));
}
