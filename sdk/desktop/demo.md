# Desktop demo workspaces

`desktop.Run` accepts `--demo` for a live Desktop with its own persistent Node
profile and native Desktop preferences. It keeps the product's regular assembly
and UI. Unlike `--demo`, `--preview` shows the built-in preview without opening a
Node and does not call product seed code. Demo skips the automatic first-run
model guide; the model settings page remains available.

Register optional synthetic data using `desktop.Options.DemoSeed`:

```go
options.DemoSeed = func(ctx context.Context, workspace desktop.DemoWorkspace) error {
    return seedExample(ctx, workspace.Node, workspace.ProjectRoot)
}
```

The distinct, stable `options.Identity.ID` selects a workspace under
`os.UserConfigDir()/sailry-harness-demos/product-<id>`. An omitted ID selects the
Harness workspace, so embedding products should supply their own ID. The
workspace provides `Root`, `ProfileDir` (the isolated Node data directory),
`ProjectRoot` (where demo project folders belong), and `Node` (the running
local `*sdk/native/node.Node`).

The Node owns its profile lock before `DemoSeed` runs, and the Desktop connects
only after the seed returns successfully. Harness records completion once; the
next launch shows the same data and the user's edits without running the seed
again. A seed error aborts startup with the error visible and leaves the
workspace unmarked, so the next launch can retry. Make any partial writes safe
to retry. With no seed, no completion marker is written. The workspace is not
deleted at exit.

`--demo` rejects `--data-dir`, `--relay`, `--preview` and acceptance options. It
does not migrate or reuse the real profile, start a network listener, warm MCP
servers, check for updates, or send telemetry. Seed callbacks are trusted Go
code, not an OS sandbox: use synthetic data only, do not import profiles or
credentials, and complete all seed work before returning.
