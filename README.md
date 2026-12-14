<p align="center">
  <img src="assets/branding/sailry.png" width="112" height="112" alt="Sailry logo">
</p>

<h1 align="center">Sailry Harness</h1>

<p align="center">An open-source, pure-Go AI agent runtime, multi-Bot engine, and native app SDK.</p>

<p align="center">
  <a href="#highlights">Highlights</a> ·
  <a href="#why-sailry-harness">Why Sailry</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="ARCHITECTURE.md">Architecture</a> ·
  <a href="sdk/plugins.md">Plugin SDK</a> ·
  <a href="https://github.com/sailry/sailry-code">Sailry Code</a> ·
  <a href="README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-blue?style=flat-square" alt="Apache-2.0 License"></a>
  <a href="https://github.com/sailry/sailry-harness/releases/latest"><img src="https://img.shields.io/github/v/release/sailry/sailry-harness?style=flat-square&amp;color=6366f1" alt="Latest Release"></a>
  <a href="https://github.com/sailry/sailry-harness/stargazers"><img src="https://img.shields.io/github/stars/sailry/sailry-harness?style=flat-square&amp;color=yellow" alt="GitHub Stars"></a>
  <a href="https://discord.gg/MCDktmDey"><img src="https://img.shields.io/badge/chat-Discord-5865F2?style=flat-square&amp;logo=discord&amp;logoColor=white" alt="Discord"></a>
  <a href="https://awesomemygo.dev/apps/sailry"><img src="https://awesomemygo.dev/badge.svg" height="20" alt="Listed on Awesome MyGo"></a>
</p>

<p align="center">
  <img src="assets/readme/preview.gif" width="100%" alt="Sailry Harness animated preview: pure-Go native GPU desktop, multi-Bot group orchestration, per-Bot skills, and encrypted P2P mobile control">
</p>

**Sailry Harness** (`github.com/sailry/sailry-harness`) provides the shared **pure-Go agent runtime, multi-Bot & Group orchestration, native GPU desktop (zero Electron) and Flutter mobile foundations, encrypted P2P networking**, and public Go, Flutter, and QuickJS plugin SDKs. It runs standalone as a base app or powers downstream AI products.

> [!TIP]
> - **Want the ready-to-use desktop & mobile app?** Download **[Sailry Code](https://github.com/sailry/sailry-code/releases)** (macOS / Windows / Linux Host / iOS / Android).
> - **Building your own native AI desktop/mobile app in Go?** Jump to [Quick start](#quick-start) and [SDKs and extension points](#sdks-and-extension-points).

## Why Sailry Harness?

| Capability | Sailry Harness (Pure Go Native) | Electron AI IDEs | CLI-Only Coding Agents |
| :--- | :--- | :--- | :--- |
| **Desktop Runtime & Footprint** | **Pure Go + MyGo native GPU** (Metal / D3D11 / OpenGL), zero Electron / Node.js | Chromium + Node.js shell with heavy RAM usage | Terminal-only, no visual workbench |
| **Multi-Project & Multi-Bot** | No noisy boards or inboxes — coordinate **parallel `@Bot` squads** with per-role models & private skills | Single-window chat or manual workspace switching | Manual tmux / terminal tab juggling |
| **Live Computer Use** | **Right-sidebar live window mirror** with wheel zoom, pan, and click-through control | No native low-latency live window mirror | No visual desktop mirror in terminal |
| **Remote & Mobile Control** | **E2E encrypted libp2p P2P** (6-digit pairing + relay fallback, no public IP/VPN) + Flutter iOS/Android | Requires manual tunneling or cloud proxy | SSH-only, awkward on mobile |
| **SDK & White-Label Seams** | Public **Go Desktop / Node / Flutter / QuickJS GUI plugin SDKs** with custom welcome, rail slots, managed models & custom market sources | Closed-source or tightly coupled web bundle | Text commands and shell hooks only |

## Highlights

- **Pure Go + Native GPU Desktop (Zero Electron / Zero Node.js):** Built on Go and [MyGo](https://github.com/egoist/mygo) for fast startup, low memory footprint, and smooth native rendering without WebView or browser-shell overhead.
- **Multi-Bot & Group Runtime + Per-Bot Skills + Bot Market:** Reusable Bot and Squad orchestration (`modules/bot`) with dedicated per-role instructions, preinstalled and user-installed private skills, parallel subagents, coordinator-led group chats, and one-click Bot Market installation.
- **Right-Sidebar Live Computer Use Mirror:** Powered by `agent-desktop`, automatically opening a live window mirror in the right sidebar during desktop actions with wheel zoom, pan, and click-through interaction.
- **Configurable Market Sources & Locale Routing:** Unified `MarketSourceRegistry` for plugins, skills, themes, and bots—automatically routing Chinese locales to SkillHub and global locales to skills.sh, with code callbacks and plugin declarations for private enterprise catalogs.
- **Model Freedom (BYOK) & Managed Model Seams:** Connect mainstream providers, OpenAI/Anthropic-compatible endpoints, Amazon Bedrock, Google Vertex AI, or plugin protocols—plus `ConfigureManagedModels` and `WithModelPickerHooks` for downstream account-backed model catalogs.
- **Encrypted P2P Networking & Mobile Foundation:** End-to-end encrypted libp2p Link v2 with 6-digit pairing and automatic relay fallback (no public IP or VPN), headless `Host` daemon with system tray, and reusable [Flutter](apps/mobile/) iOS/Android controller packages.
- **QuickJS-Isolated Native GUI Plugins & UI Slots:** Sandboxed JavaScript plugins (`agent-plugins`) render native GUI controls with zero WebView, alongside `WithWelcome` and `WithRailBottomSlot` desktop extension seams.
- **Local-First Storage & Full Profile Backup:** Embedded Turso storage keeps credentials and history on your own machines, with gzip log rotation, storage cleanup & compaction, and full profile backup/restore including module databases (`storage/modules/*.turso`).

## Architecture

<p align="center">
  <img src="assets/readme/architecture.svg" width="100%" alt="Desktop and mobile clients connect to a Host over encrypted peer-to-peer links. The Host runs agents, calls models and tools, and keeps projects and credentials on its machine.">
</p>

- **[Node](internal/node/)** runs agents and tools, enforces approvals, and stores credentials and session history. It runs inside Desktop or as a headless Host.

- **[Link v2](internal/link/)** connects clients and Nodes over end-to-end encrypted libp2p links, with six-digit pairing and automatic relay fallback.

- **[Client](internal/client/)** keeps session and workspace state in sync and recovers after disconnects. Desktop uses [MyGo](https://github.com/egoist/mygo); mobile uses [Flutter](apps/mobile/).

See the [architecture guide](ARCHITECTURE.md) for ownership boundaries, storage, and module dependencies.

## SDKs and extension points

Downstream products use the public [`sdk/`](sdk/) and [`apps/mobile/`](apps/mobile/) packages. Packages under `internal/` are not public APIs.

- [Modular applications](docs/modules.md) covers the minimal GUI, interchangeable runtimes, lifecycle and dependency checks.
- **[Go Desktop](sdk/desktop/):** assemble native desktop apps, pages, panels, and settings.
- **[Go Node](sdk/native/node/) and [Host](sdk/host/):** register agent tools and assemble a headless Host.
- **[Flutter mobile](apps/mobile/):** build Android and iOS controllers with product-specific views.
- **[Plugin SDK](sdk/plugins.md):** add JavaScript views and Node tools with [agent-plugins](https://agent-plugins.org), skills, or MCP.

## Built-in general capabilities

The base app assembles reusable [modules](modules/) for agent work modes, Bots that work in parallel, sandboxed commands, and workspace file search. A new profile starts with an empty Bot and squad catalog. Create a Bot in Settings or install Explore or Research from Templates.

It also includes browser and desktop automation, Office/PDF and local OCR, HTML previews, media generation, web search, knowledge collections, memory, scheduled tasks, and local dictation. New profiles have no preinstalled plugins or themes.

<a id="install"></a>

## Quick start

### Use as a Go library

Install Go 1.27.3 and the platform prerequisites described in [Setup](CONTRIBUTING.md#setup). Create a module and add Harness as a dependency.

```sh
unset GOROOT
export GOTOOLCHAIN=go1.27.3 CGO_ENABLED=0
mkdir my-agent
cd my-agent
go mod init example.com/my-agent
go get github.com/sailry/sailry-harness@main
```

`@main` selects the current preview SDK. For a released SDK, use `@latest` or pin a published SemVer tag. Go records the resolved version in your `go.mod`.

Save this minimal Host entry point as `main.go`. It uses the public SDK and the built-in Harness module assembly.

```go
package main

import (
	"log"
	"os"

	"github.com/sailry/sailry-harness/sdk/host"
	"github.com/sailry/sailry-harness/sdk/native/node"
	"github.com/sailry/sailry-harness/sdk/product"
)

func main() {
	code, err := host.Run(os.Args[1:], host.Options{
		Identity: product.Desktop{
			ID:             "my-agent",
			Version:        "0.1.0",
			DefaultProfile: "~/.my-agent",
		},
		Assembly: node.HarnessAssembly(),
	})
	if err != nil {
		log.Fatal(err)
	}
	os.Exit(code)
}
```

```sh
go mod tidy
go run . --help
```

To start the Host, run `just native` in a Harness checkout to prepare the Turso library under `.runtime/native/<goos>-<goarch>/`. Set its absolute path in your own project:

```sh
export SAILRY_TURSO_LIB=/absolute/path/to/turso-library
go run . serve --data-dir "$PWD/.runtime/profiles/my-agent"
```

Use `host.RunContext` to control shutdown from an existing application.

For a native desktop app, use `sdk/desktop` with the optional `sdk/desktop/harness` preset. The [SDK overview](#sdks-and-extension-points) lists the public extension points.

### Run from source

Clone the repository to run the base app or develop Harness itself.

```sh
git clone https://github.com/sailry/sailry-harness.git
cd sailry-harness
just native
just desktop
```

- `just desktop dev` uses the isolated `~/.sailry-harness-dev` profile instead of `~/.sailry-harness`.
- `just host` starts a headless Host; `just check` runs the project checks.
- To test Harness changes in Code, use a gitignored `go.work` in your Code checkout that references the local Harness checkout.

Harness APIs are in early preview. New [Harness releases](https://github.com/sailry/sailry-harness/releases) consist of SemVer library tags and release notes, not Desktop, Host, Android or iOS binaries or app updates. [Sailry Code](https://github.com/sailry/sailry-code/releases) is a separate product with its own downloads and updates.

## Products and ecosystem

- **[Sailry Code](https://github.com/sailry/sailry-code):** the pure-Go AI coding workstation and multi-Bot team desk built on Harness, with cross-project task cards, Git and worktrees, integrated terminals, databases, and SSH.
- **[Sailry Plugins](https://github.com/sailry/sailry-plugins):** optional runtime plugins.
- **[Sailry Themes](https://github.com/sailry/sailry-themes):** official light and dark themes.

## Documentation

- **Development:** [Architecture](ARCHITECTURE.md) · [Contributing](CONTRIBUTING.md) · [Engineering rules](AGENTS.md) · [Security policy](SECURITY.md)
- **Runtime guides:** [Models](docs/models.md) · [Remote hosts](docs/hosts.md) · [Projects and sessions](docs/projects.md) · [Relays](docs/relays.md)

## Telemetry, community, and license

### Privacy

Anonymous error reports and feature counts are enabled by default. They do not include conversations, files, credentials, paths, or custom names. Disable them in **Settings → General → Diagnostics and privacy**, or set `SAILRY_TELEMETRY=off` or `DO_NOT_TRACK=1`. Public model benchmarks come from [ModelDial](third_party_licenses/modeldial.md).

### Community

[Discord](https://discord.gg/MCDktmDey) · [LINUX DO](https://linux.do) · [GitHub Issues](https://github.com/sailry/sailry-harness/issues)

<p align="center">
  <img src="assets/readme/wechat.png" width="160" alt="WeChat QR code for the Sailry community">
</p>

### License

Desktop and Mobile animal portraits come from [OneWorks Avatar](third_party_licenses/oneworks-avatar.md).

[Apache-2.0](LICENSE) · [Trademarks](TRADEMARKS.md) · [Third-party notices](NOTICE) · [Third-party licenses](third_party_licenses/)

[![Contributors](https://contrib.rocks/image?repo=sailry/sailry-harness)](https://github.com/sailry/sailry-harness/graphs/contributors)
