# Inspect a Harness build

Run from a checkout with its Go toolchain. Use the same workspace, target, build
tags and Go version for both sides of a comparison. The build inspector leaves the
application stopped. They use `go list -mod=readonly -deps` for one Go package
or one main file. The Go toolchain can populate its normal dependency and build
caches.

```sh
unset GOROOT
export GOTOOLCHAIN=go1.27.3 CGO_ENABLED=0 GOFLAGS=-mod=readonly
go run ./cmd/harness why ./sdk/native/bot host-preset --deny
go run ./cmd/harness graph ./sdk/runtime/loop --json
go run ./cmd/harness check --profile minimal ./examples/minimal
go run ./cmd/harness check --profile minimal ./sdk/runtime/loop
go run ./cmd/harness size ./examples/minimal --json
```

Use `go build -o /tmp/harness ./cmd/harness` for direct exit codes and to inspect
another checkout from its working directory. A successful inspection returns 0.
A forbidden dependency returns 1. Usage and Go command failures return 2.
`go run` wraps nonzero exits. Every command accepts `--json`. The trace reader emits JSON Lines.

## Reading the results

- `why` prints a deterministic shortest import chain for each exact import
  path or alias. Without targets it checks all aliases. Add `--deny` to fail if
  any target is present. JSON represents a missing target as an empty array.
  Aliases are `remote`, `browser`, `computer`, `ocr`, `decision`, `speech`,
  `knowledge`, `knowledge-service`, `hooks`, `skills`, `connectors`, `models`, `host-preset`, `projects`
  and `bot`. The last two refer to Desktop pages. For the Bot Node implementation
  use `github.com/sailry/sailry-harness/modules/bot/node`.
- `graph` lists direct imports for every reachable package. Package totals
  include the root and standard library. `modulePackages` lists packages under
  Harness's `modules/` directory.
- `check` applies the minimal profile. It allows the kernel, runtime contracts,
  local loop and Go standard library. Desktop also allows the minimal Shell,
  theme, its protocol and portrait types, MyGo and their platform dependencies.
  An external product can supply its own main package. Check the loop separately
  to enforce its headless boundary. A violation includes an import chain.
- `size` builds with `-ldflags='-s -w'` in a temporary directory and removes the
  output after measuring its bytes. Executables and package archives are labeled
  separately. The result excludes native resources, signing and installer
  overhead. Import graphs alone cannot establish runtime registration, memory
  usage or retained linker symbols.

## Selecting a Node assembly

Use the module contracts from `sdk/native/node/api` to choose only Bot.

```go
import (
    "github.com/sailry/sailry-harness/sdk/native/bot"
    "github.com/sailry/sailry-harness/sdk/native/node/api"
)

var host = api.Assembly{Modules: []api.Module{bot.Module()}}
```

Pass this assembly to the host or desktop entry point. For an embedded Node,
`sdk/native/node/runtime` provides `Node`, `Options` and `StartWithOptions`.
The original `sdk/native/node` keeps the full preset for compatibility.
`sdk/native/node/harness.Assembly()` selects that preset explicitly. To configure
Bot once alongside the other preset modules, use `SupplementalModules()` from
`sdk/native/node/harness` or `sdk/desktop/harness`. On Desktop, register the
configured Bot before those modules and choose the default page explicitly.

Default staging includes Turso, Python and the computer helper. Desktop
adds microphone capture. The API capabilities can use configured providers
without bundling inference engines or weights. To opt into the legacy
libraries, apply matching tags to the profile command, build, staging and
sealing. For example, to enable both ONNX and llama.cpp:

```sh
local_tags=sailry_with_onnx,sailry_with_decision
go run -tags "$local_tags" ./cmd/harness modules --json
go build -tags "$local_tags" ./cmd/sailry-desktop ./cmd/sailry-host
go run -tags "$local_tags" ./native/fetch -bundle /tmp/fresh-bundle
go run -tags "$local_tags" ./native/fetch -seal /tmp/fresh-bundle
```

Explicit `-groups all` selects all applicable assets for the target.
Use `go run ./native/fetch -groups none` to skip staging or supply a
comma-separated subset of `onnx,speech,llama,helper,python,turso,capture`.
Speech includes ONNX. Windows libraries bring the required C++ runtime.
`-host` excludes speech and capture. Use a fresh bundle destination and pass
the same groups to `-seal`. Existing unselected files in the local cache and
bundle directory are preserved.

## Build an optional native preset

A product selects its Go imports and assembly first. The preset also supports
compile-time exclusions. Use one omission list for inspection, compilation,
native staging and sealing. No flags selects the default API capabilities.

```sh
go build -o /tmp/harness ./cmd/harness
omit=remote,browser,computer,decision,speech
/tmp/harness modules --omit "$omit" --json
tags=$(/tmp/harness modules --omit "$omit" --tags)
/tmp/harness doctor --omit "$omit" ./cmd/sailry-desktop
go build -tags "$tags" -o /tmp/desktop ./cmd/sailry-desktop
go run ./native/fetch -omit "$omit" -bundle /tmp/fresh-bundle
go run ./native/fetch -omit "$omit" -seal /tmp/fresh-bundle
```

Use `--host` on `modules` and `doctor` and `-host` on both fetch calls
for a Host bundle. Pass any required build artifacts to the staging command.
Each exclusion emits a `sailry_no_<name>` Go tag with hyphens replaced by
underscores, e.g. `--omit provider-status` emits `sailry_no_provider_status`.
For other build constraints,
combine them with the generated tags in one `-tags` argument. Use `--omit all`
to remove every bundled module from both Harness presets. The resulting
native preset still includes a Node. Omitting Bot leaves the desktop default
page unset so the product can choose its own landing page. For an in-memory application, start from `examples/minimal`
and skip native staging entirely.

| Option | Removed from cooperating presets | Kept for compatibility or independent features |
| --- | --- | --- |
| bot | Bot workspace, default page and Node module | Explicit product workspaces |
| brief | Brief generation tools | Other file tools |
| files | Native file tools | Product file browsers and file protocols |
| market | Marketplace workspace | Plugin installation APIs |
| media | AI capabilities settings page and vision, image and video registrations | Other independently registered AI capabilities |
| memory | Memory settings, tools and project memory registration | Existing records and cache management |
| provider-status | Usage and provider status controls and Node module | Model transports |
| reminders | Reminders workspace and Node module | Stored reminders |
| runtime | Runtime settings page | Node runtime |
| scheduled-tasks | Scheduled tasks workspace and Node module | Stored tasks |
| statistics | Usage page and composer metrics | Usage records |
| teams | Team settings page | Stored team records |
| web-search | Web search settings and Node module | Other HTTP tools |
| remote | Peer transport, PIN exchange, connection page and remote setup routes | Local routing, SSH file operations and peer records |
| browser | Chrome automation and external browser service | Document HTML WebView |
| computer | Computer driver and helper | Local files and previews |
| connectors | Connector login, renewal and execution | Ordinary MCP, independent plugin HTTP and provider credentials |
| decision | Decision capability and optional llama runtime | Direct authorization checks |
| device | Host monitoring, system details and process controls | Device identity, pairing, SSH, remote routing and computer automation |
| hooks | Script runner and settings commands | Stored configuration, approvals |
| knowledge | Index worker, retrieval and knowledge tools | Existing data, keyword search and file catalog |
| ocr | OCR capability and optional local driver | PDF rendering and text extraction |
| onnx | ONNX Runtime, local embedding, local OCR and sherpa-onnx | API capabilities, capture, saved model choices and knowledge collections |
| providers | Model configuration UI | Core model protocols, account-managed models and provider contracts |
| skills | Skill resolution, execution and prompt contributions | Stored settings and plugin contracts |
| speech | Speech capabilities, local recognizer and capture library | Other media playback |
| terminal | Terminal implementation in products supporting this tag | SSH file browsing and historical records |

`modules` lists permitted options, independent of which modules a particular
product imports. `doctor` checks the selected entry for known excluded
implementation paths and measures a temporary build when the check passes.
Use `why --omit ...` with imports specific to a custom product as well.
Shared packages can contain both optional and required code. Run the
corresponding disabled-feature tests to verify behavior. The native Node
keeps Turso for persistence and Python for plugins. Excluding ONNX also
excludes the local OCR and speech implementations. The direct
`sailry_no_onnx` tag overrides `sailry_with_onnx`. Pass `-omit onnx`
to both staging and sealing to exclude those libraries in a tagged build.
Restoring OCR or speech through `modules add` preserves ONNX exclusions.
A product that imports its own inference implementation must audit that
entry separately. The exclusions do not delete previously installed models.
A remote-disabled build cannot serve as a remote endpoint.

## Inspect event routes

Use source inspection before launching the product. It resolves Go symbols and
constant names from the selected production dependency graph. This can populate
the Go export cache. Dynamic names and third-party dispatch wrappers may be
absent. An emit site alone does not establish delivery.

```sh
/tmp/harness event source ./cmd/sailry-desktop --name work.delivery.queued
/tmp/harness event source ./cmd/sailry-desktop --omit remote --json
```

To inspect startup registrations, point `SAILRY_EVENT_DIR` at a fresh directory
when starting the app or a test fixture. The default leaves diagnostics off.
The following example runs an offline Node with its normal test prerequisites.

```sh
export SAILRY_EVENT_DIR=$(mktemp -d)
go test -count=1 ./sdk/runtime/native -run '^TestNativeNodeIntegration$'
/tmp/harness event --scope node --name work.delivery.queued
/tmp/harness event --kind event --json
```

Each started Node or standalone kit writes a separate private JSON snapshot.
A directory query keeps the files separate. Pass a single file as the last
argument to isolate a run. Filter by exact `--name`, `--module`, `--scope`
or `--kind` (event, request, service, command, topic, wake or provider). Each owner
includes its module prerequisites in boot order. Broadcast listeners appear
in dispatch order with priority, isolation and contract. Legacy direct
subscriptions may omit an owner. Unmatched queries return 1.

Use `event source ./cmd/my-host --kind provider` to find concrete types that
implement both a native Node module and an inference provider. The source
query lists candidates, including types the product may leave unassembled.
Only constant module IDs can be resolved statically. Compare with
`event --scope node --kind provider` on a startup snapshot to see assembled
declarations. Both accept `--name` with `OCRPageProvider`,
`TranscriptionProvider`, `EmbeddingProvider` or `DecisionProvider`.
A declaration does not establish model installation, authorization or
readiness. Built-in inference alone produces no native provider declaration.

Use `kit.Registry("window")` or `kit.Events().Listeners()` for a fresh
in-process view after dynamic registration or removal. Snapshots contain
registration metadata only. Choose stable, non-sensitive IDs and listener
names. They do not include payloads, credentials or service values.

## Trace a turn

Wrap a runtime call with `runtime.TraceTurn` and supply a JSON Lines sink.
Use an opaque diagnostic ID. Serialize writes if concurrent turns share a
writer. The observer runs synchronously and should return promptly.

```go
enc := json.NewEncoder(w)
err := runtime.TraceTurn(ctx, backend, "local", "sample-1", request, emit,
    func(step runtime.Step) {
        if err := enc.Encode(step); err != nil {
            log.Print(err)
        }
    })
```

Read it with `harness trace --turn sample-1 trace.jsonl`. The local loop
reports model choice, prompt providers, tool catalog, model calls, authorization
and execution. External runtimes report turn and delivery timings at the
adapter boundary. Durations include nested work. The trace omits user input,
tool arguments, model output and error text.

## Generate a product assembly

Build the CLI from this checkout and run the following in a product module
that already resolves Harness through Go. Keep the manifest in source control.

```sh
harness modules init
harness modules add bot projects
harness modules remove computer
harness modules list --json
harness modules generate
harness modules generate --check
go build -tags="$(harness modules list --tags)" ./assembly/...
```

Initialization writes an empty selection in `harness.modules.json` and
declares two example modules. Add your own descriptors under `modules`.
Each descriptor needs an `id` and one or more of `desktop`, `host` and
`kernel`. Use a Go symbol such as `example.org/app/chat.Register` or a
zero-argument factory such as `example.org/app/chat.New()`. Handle product
configuration inside the factory. Put prerequisite IDs in `requires` and
keep the runtime module's requirements in sync. Only use trusted manifests.

Each populated target has its own package with a `Modules()` function.
Import only the desired targets from the product entry points. The CLI
does not edit the entry points or install dependencies. Removing a root
keeps shared prerequisites. Adding or removing a native option updates
the build profile. Use the same tags for the application and its tests.

The generated `assembly/harness.lock.json` records the resolved SDK version,
manifest digest, ordered modules, tags and native groups. A local replacement
needs a separate source revision or archive checksum for reproducibility.
Use `generate --check` in CI to catch stale files and compile the generated
packages to check factory signatures.

## Check the running assembly

Use a single startup snapshot from the product and the staged native bundle
for the same target platform. Replace the sample paths and entry point.

```sh
harness doctor --manifest harness.modules.json --registry capture/events.json \
  --require module:bot --require event:work.delivery.queued \
  --bundle ./staged-native ./cmd/product
```

The checks include dependency order, route ownership, selected modules,
required registrations and sealed native file sizes and digests. Use
`--host` for the host resource plan. A registration snapshot shows which
handlers were available at startup. To inspect actual delivery and native
turn timing, set `SAILRY_TRACE_DIR` before launch.

```sh
export SAILRY_TRACE_DIR="$(mktemp -d)"
go test -count=1 ./sdk/runtime/native -run '^TestNativeNodeIntegration$'
harness trace --list
harness trace --turn "$TURN_ID"
harness event history --name work.delivery.queued
```

Choose a turn ID from the list. Delivery history depends on which events
the workload emitted. Each listener record includes order, owner when
available, isolation, elapsed time and failure status. Native publish
timing ends at feed publication. It excludes painting and client receipt.
Tracing writes private JSON Lines files synchronously. Leave it disabled
for routine operation and remove captures when finished.
