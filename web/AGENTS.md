# web/

The npm workspace of the web UI that `kuke serve` embeds. The root
[`AGENTS.md`](../AGENTS.md) still applies; this file adds the rules for this
tree. The full guide is [`docs/web-ui-development.md`](../docs/web-ui-development.md).

## Layout

- `packages/api-client` (`@kukeon/api-client`): the transport, API requests and
  the attach/exec WebSockets.
- `packages/ui` (`@kukeon/ui`): React primitives (icons, row actions,
  disclosures, state badges, focus helpers).
- `packages/console` (`@kukeon/console`): the console itself, as a React
  component.
- `apps/local`: the app `kuke serve` embeds, and the Playwright tests in
  `apps/local/tests/`.

## Rebuild and commit `internal/webui/dist`

The built console is committed, so Go and Docker builds need no Node.js. After
any change to source or dependencies here, run `make web-ui` from the repository
root and commit the whole `internal/webui/dist` change, removed hashed files
included. Never edit `dist` by hand. CI's `make web-ui-check` fails when the
committed bundle doesn't match the source.

## Test

Run from the repository root:

- `make web-ui-unit`: type checks, stylelint and the Node unit tests of every
  package. Needs `node_modules` (`make web-ui`, or `npm ci` here).
- `make web-ui-test`: the Playwright suite against the packaged `./kuke`. It
  does not rebuild `dist`, so run `make web-ui` first after a source change.
  Install Chromium once with `cd web/apps/local && npx playwright install chromium`.
- `GOWORK=off go test ./internal/webui`: the embedded assets.

## Entities and screenshots

- A change to a list, create, edit or delete flow in `packages/console` follows
  [`docs/web-ui-design.md` § Entity CRUDL guideline](../docs/web-ui-design.md#entity-crudl-guideline),
  and updates that section when it changes a rule.
- A change to a UI flow regenerates the fake-data screenshots of that flow only,
  `make docs-screenshots SHOTS="<name> …"` (or the `docs-screenshots` skill),
  and commits the changed PNGs. A full run is done only in a kukeon `dev` role
  cell.
- The eight live shots (`workbench.png`, the four `cell-terminal-*.png`,
  `new-agent.png`, `replay.png` and `shared-attach.png`) are never regenerated
  that way. If a change affects them, say so in the PR, and retake them with
  the skill's live procedure on a host with a running kukeond.
