# Composing a Harness application

Start from [the offline desktop](../examples/minimal/main.go) for a small
native window or use the full Desktop and Node SDKs for persisted projects,
managed accounts, tools and remote peers. Both paths accept scoped modules.
Choose the imports in the product's assembly package. A runtime switch alone
does not remove a dependency from the build.

## Minimal desktop

```sh
unset GOROOT
export GOTOOLCHAIN=go1.27.3 CGO_ENABLED=0 GOFLAGS=-mod=readonly
go test ./examples/minimal ./sdk/runtime/loop ./internal/kernel
go run ./cmd/harness check --profile minimal ./examples/minimal
go run ./examples/minimal
```

The example registers one local echo model, a loop named `local` and a view
named `chat`. It needs no server, account, persisted profile or native model
assets. The echo provider runs synchronously. Run slow providers off the UI
thread and marshal UI updates back to the owning window.

Use `shell.Run` on the main thread for a standalone application. For an
embedded view use `shell.Mount`, render `Window.View` and call `Window.Close`.
An empty root selects an empty surface. A named root must resolve to a
`shell.View`. Hold durable state in the module or window. A MyGo element
belongs to its current build pass.

## Module lifecycle

1. Declare stable IDs and `Requires` in each product's module list. The
   kernel rejects duplicate IDs, missing dependencies and cycles. Independent
   modules retain declaration order.
2. In `Register`, use `kernel.Provide[T]` for a named value, `kernel.Handle[I,O]`
   for one responder or `kernel.On[T]` for a scoped listener. A contribution
   is unique by type and name. Listener priority runs high to low. Return
   registration errors to the kernel.
3. In `Validate`, check the complete frozen registry. Use `kernel.Lookup[T]`
   and `kernel.Names[T]`. Only after all checks pass does `Boot` start work
   in dependency order. Acquire resources there and immediately register
   cleanup with `Scope.Defer`. Use `Scope.Context()` for worker lifetimes.
4. Use `kernel.Request[I,O]` for a typed response. Use `Kit.Events().Emit` for
   facts. Listeners run synchronously. Use `kernel.Isolate()` only for optional
   observers. Keep authorization on the direct request path.
5. Call `Kit.Close` outside callbacks. Shutdown cancels workers, drains
   registered handlers and listeners, then releases resources in reverse
   dependency order. Startup errors trigger the same cleanup. Release
   consumers before the providers they depend on.

A product can register the same service at different scopes. For example,
this handler can be called with `kernel.Request[string,string](ctx, k,
"label", id)` from a page binding.

```go
func labels() kernel.Module {
    return kernel.Module{
        ID: "labels",
        Register: func(s *kernel.Scope) error {
            return kernel.Handle(s, "label", func(ctx context.Context, id string) (string, error) {
                return strings.ToUpper(id), nil
            })
        },
    }
}
```

- `kernel.Start(ctx, labels())` creates a standalone kit.
- `desktop.WindowModules(labels())` registers the service for each live
  Desktop window. Page and metric bindings receive `WindowContext.Kit`.
  Allocate mutable state inside the module callbacks to isolate windows.
- `api.Service(labels())` from `sdk/native/node/api` registers a service in
  `Assembly.Modules` on one Node profile. Domain events share that profile's
  bus. Native modules can also implement `Depends() []string`,
  `RegisterModule(*kernel.Scope) error`, `ValidateModule(*kernel.Kit) error`
  and `BootModule(*kernel.Scope) error`. Existing `OpenModuleService`
  implementations keep their lifecycle. Topic and command ownership must be
  unique. Private discussion completion stays with its owning module.

## Runtime choice

Choose one runtime per session. Use `runtime.Module(id, factory)` to install
an implementation and `runtime.Lookup(k, id)` from a dependent module's
`Boot` or later. A successful turn ends with a `runtime.Done` event.
Cancel the request context to interrupt a turn. The kit closes the runtime.

| Package under `sdk/runtime` | Owner of history and tool calls | Integration |
| --- | --- | --- |
| [loop](../sdk/runtime/loop/loop.go) | In-memory loop | Register models, prompts and tools explicitly |
| [native](../sdk/runtime/native/README.md) | Existing Node | Use an authenticated caller and existing session UUID |
| [acp](../sdk/runtime/acp/README.md) | External ACP agent | Supply an owned stream and explicit permission callback |

The local loop has no default model. Register `loop.Model`, `loop.Prompt`
and `loop.Tool` with the kernel. Prompt and tool names sort lexically. A
tool's registration name must match its definition. The host must authorize
each call. The loop checks for JSON objects and repeated call IDs within a
turn. Each tool validates its specific argument schema before side effects.
The default limit is 16 model steps. History lives until `Forget` or `Close`.
Completed tool results survive an interrupted follow-up step. Keep separate
authorization domains in separate kits.

The full Desktop continues to use its native conversation engine with
durable admission, approvals, recovery, delegation and existing model
providers. The standalone ACP runtime and the existing ACP model integration
serve different entry points. Installing both on a single turn would
duplicate orchestration.

## Product assemblies

Use `sdk/native/node/api` for native contracts, `sdk/native/node/runtime` to
start a Node, and `sdk/native/node/harness` to select the bundled preset.
The original `sdk/native/node` remains available for existing applications.
Configure Bot once and add the remaining preset through
`SupplementalModules()` in the Desktop and Node preset packages. A Bot-only
application can import `sdk/desktop/bot` and `sdk/native/bot` directly.
Projects is optional. Register the intended landing page explicitly.

Use [welcome.Config](../sdk/desktop/welcome/welcome.go) with
`desktop.WithWelcome` to supply product headings, artwork, cards and
destinations. `controls.TrackModelSelection` gives a custom model overlay
the lifetime of its window and owner. The product retains pricing and
other domain-specific controls.

Use [headless](../sdk/host/headless/host.go) for an independent Host CLI
without the graphical tray. The regular `sdk/host` keeps tray support.
Check the final executable's imports too. A product terminal module can
bring its own GUI dependency. The full Node still uses storage, model
providers and network contracts. The opt-out fields `DisableHooks`,
`DisableConnectionManagement` and `DisableRuntimeManagement` control the
corresponding management routes. The legacy `DisableManagementRoutes`
disables all three. Route switches do not prune Go packages.

For [compile-time exclusions](../cmd/harness/README.md#build-an-optional-native-preset),
use the same omission list for the Go build and the native bundle. A disabled
implementation keeps its persisted records available to a future full build.
The default assembly retains all implementations.

### Account-managed models

Omit `modules/providers/desktop.Register` from a custom Desktop assembly to
hide provider settings. For the bundled preset, `sailry_no_providers` omits
provider configuration while the kernel retains model protocol execution.

In the Node account module, use `ConfigureManagedModels` to obtain the
[managed model host](../sdk/native/node/api/managed_models.go). Register a
runtime with `RegisterManagedModelRuntime` to resolve credentials per turn.
Call `SyncManagedProvider` with the same `SourceID` on sign-in and catalog
changes, then `RemoveManagedProvider` on sign-out. The composer receives
the account models automatically. A [custom picker](#replace-the-model-picker)
can use `ManagedSource` to identify them. Offer a settings action only when
`OpenSettings` is non-nil. Use `OnEmptyClick` for account sign-in.

For a package that needs application-level request signing, a trusted
Node assembly can set `ProviderTransport`. The wrapper receives the package
name, installed digest, optional turn ID and underlying transport for login,
renewal, account requests, discovery and inference. Return nil for unrelated
packages. Pin the trusted digest and validate the HTTPS origin, route and
method on each request before signing. Keep signing keys outside the plugin.

The Node currently bundles two offline snapshots derived from models.dev.
The [catalog](../internal/node/providers/bundled_catalog.go) supplies display
and capability defaults. The [protocol layer](../internal/node/agent/model/catalog.go)
uses a smaller table for request limits and reasoning options. Both remain
available without the provider settings module. Supply a display name for
account models to override the catalog label. An account can also supply a
custom model implementation.

Compaction and the per-session child limit are user preferences on the
selected host. Both controls live under Settings → Conversation → Execution,
including in builds without provider settings. A plugin-managed child limit
remains read-only.

## Verify the result

Compare [source sites and actual event registrations](../cmd/harness/README.md#inspect-event-routes)
with `harness event`. Use [turn tracing](../cmd/harness/README.md#trace-a-turn)
for per-step ownership, timing and failures.

Use [the build inspector](../cmd/harness/README.md) for import chains,
static graphs, allowlist checks, binary measurements and native staging
groups. For runtime diagnostics, `Kit.Inspect()` returns module IDs,
dependencies, listener names and contributed contracts in startup order.
It omits registered values and event payloads. Keep registration names free
of user content and secrets.

```sh
go run ./cmd/harness why ./sdk/runtime/native remote --deny
go run ./cmd/harness graph ./sdk/runtime/loop --json
go run ./cmd/harness size ./examples/minimal
go test -count=1 ./internal/archcheck ./cmd/harness
go test -bench=BenchmarkPresetToolLookup ./internal/assembly/host
```

Run the check against the product's actual main package in its own workspace
before distribution. Pin compatible SDK revisions before building without
local workspace replacements. Binary size excludes staged libraries,
models, helpers and profile data.

## Change the selected modules

Use [the assembly generator](../cmd/harness/README.md#generate-a-product-assembly)
for explicit compile-time imports. Validate independent builds and product
upgrades with the [offline SDK check](../tools/sdk-check/README.md).

For a catalog already compiled into a process, `kernel.Select` resolves
the named roots and their dependencies. A zero-value `kernel.Manager`
can replace a running assembly with `Apply(ctx, catalog, roots...)`.
Use a long-lived context and keep each manager within one authorization
domain. Factories must support two instances during the handover. Keep
exclusive resources such as database locks in a shared parent scope.

Failed startup leaves the current assembly in place. After a successful
swap the manager cancels the previous context, waits for callbacks using
the old kit, then releases its resources. An error with `applied == true`
reports a retirement failure. Do not retain a kit outside `Use` or call
`Apply` or `Close` inside its callback. Close the manager at shutdown.
Changing compile-time exclusions still requires a new build.

## Replace the model picker

Use `desktop.WithModelPicker` in the product's Desktop assembly. Return true
after drawing the body or return false without drawing to delegate to the
existing picker. Register `desktop.WithModelPickerHooks` separately for
catalog transforms, locked choices and account transitions. A custom body
owns its header, footer and empty state. It can keep the standard body on
placements where those hooks already provide the desired experience.

```go
picker := desktop.WithModelPicker(func(c *ui.Context, v desktop.ModelPickerView) bool {
    if v.Placement != "composer" || v.Choose == nil || len(v.Models) == 0 ||
        len(v.Roles)+len(v.Teams) != 0 || v.None != "" {
        return false
    }
    for _, model := range v.Models {
        if len(model.Efforts)+len(model.SpeedOptions) != 0 || model.Locked {
            return false
        }
    }
    for _, model := range v.Models {
        controls.Secondary(c.Key(model.ID), model.Name).FillWidth().OnClick(func() {
            v.Choose(model.ID, "", true)
        })
    }
    return true
})
```

Pass `picker` to `desktop.Assemble` with the product's other modules. The
last registration wins and nil restores the defaults. The window owns the
trigger and popover. A mounted conversation can also use `SetModelControl`
to change the trigger. The global renderer runs before the mount's own
model list. A choice with `close=true` completes the caller's current step.
For a member editor this can return to the containing controls.

Keep the view and its callbacks in the current UI pass. Use the context to
cancel background work and submit choices through the current view on the
UI thread. Choices must be in the offered catalog and match the original
model kind, lock, effort and speed settings. Use the separate role and team
commands for recipients. Test for nil before offering optional actions.
The registered picker is scoped to a window and cancellation follows page,
draft and account changes.

Forms and dialogs using `controls.ModelSelect` participate automatically.
Use `MenuOptions.SetModelPicker` for a product menu, or
`controls.RenderModelPicker` for a custom tab sharing a parent open flag.
Both accept lazy model data. Return to the existing product UI on fallback.
For a standalone control host, own a `controls.ModelSelectionWindow` per
window, set its `Renderer`, bracket each frame with `BeginFrame` and
`FinishFrame`, and call `Cancel` on window close.

See [product identity](branding.md) for display names, the quit prompt,
localized menu labels and export branding.

## Supply inference through a native Node module

A trusted module implementing `sdk/native/node/api.Module` can also implement
any of the following interfaces from the same package. Add the module to
the product's Node assembly. Registration is scoped to that Node. It does
not install a runtime, download weights or grant network access on behalf
of the user.

| Contract | Consumer | Host behavior |
| --- | --- | --- |
| `OCRPageProvider` | Image reads, blank PDF pages, knowledge extraction and `OCRHost` | Decode locally and send one authorized RGB page at a time. Change the revision when recognition changes to invalidate cached extraction. |
| `TranscriptionProvider` | `SpeechHost.Transcribe` | Check the calling module and audio window before authorization. Pass 16 kHz mono samples. This does not change the desktop microphone or synthesis path. |
| `EmbeddingProvider` | Knowledge indexing and queries | Override one registered embedding ID. The provider identity, tokenizer, revision and dimension distinguish vector spaces. Keep the existing model selection. |
| `DecisionProvider` | Typed decision requests | Match the requested or selected model ID. Return probabilities for the original options. The host validates results and retains control of permissions. |

Keep one active implementation per contract. If an application offers
several accounts, register one module that selects an account for each
capability. Check the user's policy before every transfer, separately for
background indexing and interactive use. Never switch accounts after a
denial or send data to another endpoint on failure. Only provide safe
diagnostics to the host. Honor cancellation and support concurrent calls.

The default preset supports [configured AI capabilities](ai-capabilities.md)
and keeps microphone capture separate from local inference. It ships no
ONNX, sherpa-onnx or llama.cpp runtime. Use `sailry_with_onnx` or
`sailry_with_decision` to opt into the corresponding legacy engine during
both [compilation and packaging](../cmd/harness/README.md#build-an-optional-native-preset).

An unpinned knowledge collection can use its owner's configured embedding
model with an explicit dimension and background authorization. Changing
the user, provider revision, model, adapter options or dimension invalidates
the corresponding vector space. Keyword searches never invoke the encoder.

Third-party script packages declaring `requires_modules` depend on a module already
assembled by the product. They cannot register these Go interfaces or
supply an arbitrary native library URL through that field.

See [route inspection](../cmd/harness/README.md#inspect-event-routes) for
the distinction between source candidates and startup registrations.
