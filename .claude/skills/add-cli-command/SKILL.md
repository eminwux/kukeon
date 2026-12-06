---
name: add-cli-command
description: Add a kuke CLI command or subcommand (cmd/kuke/<verb>/…) the way the existing ones are built — a kukeonv1.Client resolved through MockControllerKey, flags bound through cmd/config DefineKV variables, shell completion from cmd/config, and tests with kukeonv1.FakeClient in the _test package. Use when adding or reshaping a kuke verb. For a new API kind behind the command, use add-api-kind first.
---

# Add a kuke command

The rules are in `cmd/kuke/TESTING.md` (mocking and tests, then autocomplete). The reference command is
`cmd/kuke/delete/cell`. Operator-visible behaviour (exit codes, side effects, idempotency, errors) belongs in
`docs/cli-use-cases.md`.

1. **Package.** One package per command: `cmd/kuke/<verb>/<kind>/<kind>.go` with an exported
   `New<Kind>Cmd() *cobra.Command`, added to its parent's `cmd.AddCommand(…)` (for a new verb, to
   `rootCmd` in `cmd/kuke/kuke.go`). Copy the Apache 2.0 + SPDX header from a sibling file.

2. **Client.** Declare the context key in the implementation file, exported so the tests can reach it:

   ```go
   // MockControllerKey is used to inject a mock kukeonv1.Client via context in tests.
   type MockControllerKey struct{}

   func resolveClient(cmd *cobra.Command) (kukeonv1.Client, error) {
       if mockClient, ok := cmd.Context().Value(MockControllerKey{}).(kukeonv1.Client); ok {
           return mockClient, nil
       }
       return kukeshared.DaemonClientFromCmd(cmd)
   }
   ```

   Workload verbs (`apply`, `create`, `run`, `attach`, `delete`, `kill`) use `DaemonClientFromCmd`, which always
   dials kukeond. Only read and maintenance verbs that support `--no-daemon` / `--run-path` use
   `kukeshared.ClientFromCmd` (see its comment in `cmd/kuke/shared/controller.go`). `Close()` the client when done.

3. **Flags.** Each flag has a variable in `cmd/config/env.go` built with
   `DefineKV("KUKE_<VERB>_<KIND>_<FLAG>", "kuke/<verb>/<kind>/<flag>", "<default>")`. Bind the flag with
   `viper.BindPFlag(config.X.ViperKey, cmd.Flags().Lookup("<flag>"))` and read it with
   `viper.GetString(config.X.ViperKey)`, falling back to `config.X.ValueOrDefault()`.

4. **Completion.** Register the existing functions from `cmd/config/autocomplete.go`
   (`cmd.ValidArgsFunction = config.CompleteCellNames`,
   `cmd.RegisterFlagCompletionFunc("realm", config.CompleteRealmNames)`, …) after the flags are defined. A new
   completion function goes in `cmd/config/autocomplete.go`, with its test in `cmd/config/autocomplete_test.go`.

5. **Tests.** In `<kind>_test.go` with `package <kind>_test`: a fake that embeds `kukeonv1.FakeClient` and
   overrides only the methods the command calls (every other method returns `kukeonv1.ErrUnexpectedCall`), a
   context with a logger (`types.CtxLogger`) and the fake under `<kind>.MockControllerKey{}`, then
   `cmd.SetArgs(…)` and `cmd.Execute()`. `cmd/kuke/delete/cell/cell_test.go` shows the whole shape.

6. **Docs.** Add or update the page under `docs/site/cli/` (and its entry in `mkdocs.yml`), and the workflow in
   `docs/cli-use-cases.md`.

7. Run the `run-unit-tests` and `lint-fix` skills.
