---
name: add-api-kind
description: Add a new kukeon API kind (a document kind kuke apply and the daemon understand) through every layer — the v1beta1 type, apischeme conversion, the modelhub type, the apply parser, the controller and runner, the kukeonv1 RPC client and FakeClient, the daemon service and the in-process client. Use when a feature needs a new kind, or a new field that crosses those layers. For the CLI verbs on top, use add-cli-command afterwards.
---

# Add an API kind

The layers are described in `docs/site/architecture/overview.md` and versioning in
`docs/site/architecture/api-versioning.md`. Follow an existing kind end to end; `Volume` is a small, complete
one. Grep for `KindVolume`, `VolumeDoc` and `intmodel.Volume` to see every place a kind touches.

1. **External type** — `pkg/api/model/v1beta1/`: the `Kind…` constant in `consts.go` and the `<Kind>Doc`,
   metadata, spec and status types in `<kind>.go`. This is the API users write; keep it stable.

2. **Internal type** — `internal/modelhub/<kind>.go`: what the controller works with. It is not the external
   type; nothing outside `apischeme` converts between the two.

3. **Conversion** — `internal/apischeme/<kind>.go`: `Convert<Kind>DocToInternal`, `Normalize<Kind>` (defaults the
   version and converts) and `Convert<Kind>ToExternal` or `Build<Kind>ExternalFromInternal`. Test round trips in
   `<kind>_test.go`.

4. **Parsing** — `internal/apply/parser/parser.go`: decode the kind into its `…Doc` field and add it to the
   validation and the list of kinds the parser accepts.

5. **Controller** — `internal/controller/<kind>.go` (`Create<Kind>`, `Get<Kind>`, `List<Kind>s`,
   `Delete<Kind>` on `*Exec`), the `case v1beta1.Kind<Kind>` in `internal/controller/apply.go`, and the apply
   order in `internal/controller/documents.go`. Storage under `/opt/kukeon` goes through the runner interface in
   `internal/controller/runner/runner.go` (`Write<Kind>` …, implemented in `runner/<kind>.go`); add the method to
   the test fakes that implement that interface (`git grep 'func (.*) WriteVolume'` finds them).

6. **RPC** — `pkg/api/kukeonv1`: the methods on the `Client` interface (`client.go`), the `…Args`, `…Reply` and
   `…Result` types (`types.go`), the `UnixClient` calls (`rpcclient.go`), and a `FakeClient` method returning
   `ErrUnexpectedCall` (`fake.go`), or every CLI test fake stops compiling.

7. **Both sides of the client** — `internal/client/local/local.go` (the in-process client over the controller,
   which the daemon also uses) and `internal/daemon/rpcservice.go` (the `KukeonV1Service` methods that call it).

8. **Clients on top** — the `kuke` verbs (`add-cli-command` skill), and the web UI in `internal/webserver` and
   `web/` when the kind shows there (`web/AGENTS.md`).

9. **Docs** — a concept page under `docs/site/concepts/` and the `kuke apply` reference.

The daemon reads the new kind, so the PR's test plan needs `make dev-init` with the daemon-parity tail
(`AGENTS.md`). Then run the `run-unit-tests` and `lint-fix` skills.
