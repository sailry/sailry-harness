<p align="center">
  <img src="assets/branding/sailry.png" width="112" height="112" alt="Sailry 标志">
</p>

<h1 align="center">Sailry Harness</h1>

<p align="center">面向原生应用的开源纯 Go AI 智能体运行时、多 Bot 引擎与 SDK。</p>

<p align="center">
  <a href="#核心特点">核心特点</a> ·
  <a href="#对比传统方案">架构对比</a> ·
  <a href="#快速开始">快速开始</a> ·
  <a href="ARCHITECTURE.md">架构文档</a> ·
  <a href="sdk/plugins.md">插件 SDK</a> ·
  <a href="https://github.com/sailry/sailry-code">Sailry Code</a> ·
  <a href="README.md">English</a>
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-blue?style=flat-square" alt="Apache-2.0 许可证"></a>
  <a href="https://github.com/sailry/sailry-harness/releases/latest"><img src="https://img.shields.io/github/v/release/sailry/sailry-harness?style=flat-square&amp;color=6366f1" alt="最新版本"></a>
  <a href="https://github.com/sailry/sailry-harness/stargazers"><img src="https://img.shields.io/github/stars/sailry/sailry-harness?style=flat-square&amp;color=yellow" alt="GitHub Stars"></a>
  <a href="https://discord.gg/MCDktmDey"><img src="https://img.shields.io/badge/chat-Discord-5865F2?style=flat-square&amp;logo=discord&amp;logoColor=white" alt="Discord"></a>
  <a href="https://linux.do"><img src="https://img.shields.io/badge/社区-LINUX%20DO-1f2937?style=flat-square" alt="LINUX DO 社区"></a>
  <a href="https://awesomemygo.dev/apps/sailry"><img src="https://awesomemygo.dev/badge.svg" height="20" alt="已被 Awesome MyGo 收录"></a>
</p>

<p align="center">
  <img src="assets/readme/preview-zh.gif" width="100%" alt="Sailry Harness 动态预览：纯 Go 原生 GPU 桌面、多 Bot 群组协同、Bot 专属技能与端到端加密 P2P 移动端">
</p>

**Sailry Harness**（`github.com/sailry/sailry-harness`）提供共享的**纯 Go 智能体运行时、多 Bot 与群组编排、原生 GPU 桌面（零 Electron）与 Flutter 移动端底座、端到端加密 P2P 网络**，以及 Go、Flutter 和 QuickJS 插件公共 SDK。既可直接作为通用基础应用运行，也可作为企业与独立开发者的原生 AI 应用底座二次开发。

> [!TIP]
> - **想直接体验桌面端与手机端？** 下载基于 Harness 构建的开箱即用 AI 研发工作站 **[Sailry Code](https://github.com/sailry/sailry-code/releases)**（支持 macOS / Windows / Linux Host / iOS / Android）。
> - **想用纯 Go 构建自己的原生 AI 桌面/移动端产品？** 直接阅读下方 [快速开始](#快速开始) 与 [SDK 与扩展方式](#sdk-与扩展方式)。

## 为什么选择 Sailry Harness？

<a id="对比传统方案"></a>

| 维度 | Sailry Harness（纯 Go 原生） | 传统 Electron AI 桌面端 | 纯终端 CLI Coding Agent |
| :--- | :--- | :--- | :--- |
| **桌面运行时与占用** | **纯 Go + MyGo 原生 GPU**（Metal / D3D11 / OpenGL），零 Electron / 零 Node.js | Chromium + Node.js 套壳，多开项目内存飙升 | 仅终端字符界面，缺少可视化工作台 |
| **多项目与多 Bot 协同** | 砍掉高心智负担的看板与收件箱，**群聊 `@Bot` 并行推进多项目**，每角色独立模型与私有 Skill | 多靠单窗口聊天或手动切工作区 | 需手动开多个 tmux/终端标签页管理 |
| **电脑操作（Computer Use）** | 右侧栏**实时窗口投屏**，支持滚轮缩放/平移与点击接管，不抢主视图 | 缺少原生低延迟右侧栏镜像 | 无法在终端内实时可视化观察桌面画面 |
| **远程与手机控电脑** | 内置 **libp2p 端到端加密 P2P**（6 位配对码 + 自动中继，免公网 IP/VPN）+ Flutter iOS/Android | 需额外配置内网穿透或云端中转 | 通常依赖 SSH 终端，手机操作体验差 |
| **二次开发与白标扩展** | 开放 **Go Desktop / Node / Flutter / QuickJS 原生插件 SDK**，支持自定义欢迎页、登录插槽、托管模型与私有市场源 | 闭源或强耦合前端构建链 | 扩展仅限文本命令与 Hook |

## 核心特点

- **纯 Go 原生 GPU 桌面（零 Electron / 零 Node.js）：** 基于 Go 与 [MyGo](https://github.com/egoist/mygo) 构建，启动快、内存占用低，零 WebView 与浏览器套壳负担。
- **多 Bot 群组运行时 + 专属技能 + Bot 市场：** 可复用的 Bot 与团队编排模块（`modules/bot`），支持按角色独立配置指令、预装与自定义安装的私有 Skill、并行子代理、群主统筹群聊，以及内置 Bot 市场一键安装。
- **右侧栏实时电脑画面投屏（Computer Use）：** 内置 `agent-desktop` 桌面自动化与右侧栏实时窗口镜像，AI 执行桌面操作时自动滑出，支持滚轮缩放、拖拽平移与点击交互。
- **可配置市场源与多语言默认路由：** 统一 `MarketSourceRegistry` 管理插件、技能、主题与助手市场源，中文环境默认路由至 SkillHub、英文及海外默认 skills.sh，并支持通过代码回调或插件声明接入企业私有市场。
- **模型自由（BYOK）与托管模型扩展：** 自由接入主流服务商、OpenAI/Anthropic 兼容端点、Amazon Bedrock、Google Vertex AI 或插件协议；同时开放 `ConfigureManagedModels` 与 `WithModelPickerHooks` 供下游软件接入账号体系与托管模型。
- **端到端加密 P2P 与移动端底座：** 基于 libp2p 的 Link v2 加密直连，支持 6 位配对码与自动中继兜底（免公网 IP / 免 VPN）；自带系统托盘无界面 `Host` 服务与可复用的 [Flutter](apps/mobile/) iOS/Android 控制端包。
- **QuickJS 隔离原生 GUI 插件 & 下游 UI 插槽：** 轻量 QuickJS 沙箱插件（`agent-plugins`）直接渲染原生 GUI 控件（零 WebView）；同时提供 `WithWelcome`、`WithRailBottomSlot` 等桌面端插槽，方便下游产品定制欢迎界面与登录头像区。
- **本地优先存储与完整备份：** 内嵌 Turso 存储将凭据与会话历史留在用户自己的机器上，支持日志压缩轮转、一键存储清理/数据库压缩，以及包含模块数据库（`storage/modules/*.turso`）在内的完整快照备份与恢复。

## 架构概览

<p align="center">
  <img src="assets/readme/architecture.zh-CN.svg" width="100%" alt="桌面端与手机通过端到端加密的点对点链路连接 Host。Host 运行智能体、调用模型和工具，并在本机保存项目与凭据。">
</p>

- **[Node](internal/node/)** 运行智能体和工具、处理审批并保存凭据与会话历史。可内嵌于桌面端，也可作为无界面 Host 运行。

- **[Link v2](internal/link/)** 通过端到端加密的 libp2p 链路连接客户端与 Node，支持六位配对码和自动中继。

- **[Client](internal/client/)** 同步会话和工作区状态，支持断线恢复。桌面端使用 [MyGo](https://github.com/egoist/mygo)，移动端使用 [Flutter](apps/mobile/)。

组件归属、存储规则与模块依赖见[架构文档](ARCHITECTURE.md)。

## SDK 与扩展方式

下游产品使用 [`sdk/`](sdk/) 和 [`apps/mobile/`](apps/mobile/) 的公共包，不依赖 `internal/` 下的内部实现。

- **[Go 桌面 SDK](sdk/desktop/)**：装配原生桌面应用、页面、面板与设置。
- **[Go Node](sdk/native/node/) 与 [Host](sdk/host/)**：注册智能体工具、构建无界面 Host。
- **[Flutter 移动端](apps/mobile/)**：构建带产品专属界面的 Android 与 iOS 控制端。
- **[插件 SDK](sdk/plugins.md)**：通过 [agent-plugins](https://agent-plugins.org)、技能或 MCP 添加 JavaScript 界面和 Node 工具。

## 内置通用能力

基础应用使用可复用的[通用模块](modules/)，提供智能体工作模式、并行执行的 Bot、沙箱命令和工作区文件搜索。

还支持浏览器与桌面自动化、Office/PDF 及本地 OCR、HTML 预览、媒体生成、网络搜索、知识库、记忆、定时任务与本地听写。新配置默认不预装插件或主题。

<a id="安装"></a>

<a id="开发快速上手"></a>

## 快速开始

### 作为 Go 库接入

按[环境配置指南](CONTRIBUTING.md#setup)安装 Go 1.27.3 和当前平台的前置依赖，创建自己的模块并引入 Harness。

```sh
unset GOROOT
export GOTOOLCHAIN=go1.27.3 CGO_ENABLED=0
mkdir my-agent
cd my-agent
go mod init example.com/my-agent
go get github.com/sailry/sailry-harness@main
```

`@main` 使用当前预览版 SDK。使用已发布的 SDK 时，可改用 `@latest` 或固定到已发布的 SemVer 标签。Go 会将解析出的版本记录到项目的 `go.mod`。

将下面的最小 Host 入口保存为 `main.go`。示例使用公共 SDK 和 Harness 内置模块装配。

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

要启动 Host，先在 Harness 源码目录运行 `just native`，在 `.runtime/native/<goos>-<goarch>/` 准备原生 Turso 库。回到自己的项目，将环境变量设为该库的绝对路径：

```sh
export SAILRY_TURSO_LIB=/absolute/path/to/turso-library
go run . serve --data-dir "$PWD/.runtime/profiles/my-agent"
```

嵌入已有应用时，可通过 `host.RunContext` 控制退出。

原生桌面应用可使用 `sdk/desktop` 和可选的 `sdk/desktop/harness` 预设。公共扩展入口见 [SDK 概览](#sdk-与扩展方式)。

### 从源码运行

克隆仓库即可运行基础应用或参与 Harness 开发。

```sh
git clone https://github.com/sailry/sailry-harness.git
cd sailry-harness
just native
just desktop
```

- `just desktop dev` 使用独立的 `~/.sailry-harness-dev`，不使用默认的 `~/.sailry-harness`。
- `just host` 启动无界面 Host；`just check` 运行项目检查。
- 与 Code 联调时，在 Code 仓库的本地 `go.work` 中引用 Harness 工作树，不提交该文件。

Harness API 仍处于早期预览阶段。今后的 [Harness 发行版本](https://github.com/sailry/sailry-harness/releases)仅包含库的 SemVer 标签和发行说明，不提供 Desktop、Host、Android 或 iOS 二进制包，也不提供应用更新。[Sailry Code](https://github.com/sailry/sailry-code/releases) 是独立产品，有自己的下载和更新渠道。

## 下游产品与生态仓库

- **[Sailry Code](https://github.com/sailry/sailry-code)**：基于 Harness 的纯 Go AI 研发工作站与多 Bot 协同工作台，提供跨项目任务卡片、文件与 Git worktree、集成终端、数据库和 SSH。
- **[Sailry Plugins](https://github.com/sailry/sailry-plugins)**：可选运行时插件。
- **[Sailry Themes](https://github.com/sailry/sailry-themes)**：官方亮色和暗色主题。

## 文档索引

- **开发文档**：[架构](ARCHITECTURE.md) · [贡献指南](CONTRIBUTING.md) · [工程规范](AGENTS.md) · [安全策略](SECURITY.md)
- **运行时指南**：[模型配置](docs/models.md) · [远程主机](docs/hosts.md) · [项目与会话](docs/projects.md) · [中继部署](docs/relays.zh-CN.md)

## 遥测、社区与许可证

### 隐私

程序默认发送匿名错误报告和功能计数，不包含会话、文件、凭据、路径或自定义名称。可在**设置 › 通用 › 诊断与隐私**中关闭，也可设置 `SAILRY_TELEMETRY=off` 或 `DO_NOT_TRACK=1`。公开模型评分源自 [ModelDial](third_party_licenses/modeldial.md)。

### 社区

[Discord](https://discord.gg/MCDktmDey) · [GitHub Issues](https://github.com/sailry/sailry-harness/issues)

<p align="center">
  <img src="assets/readme/wechat.png" width="160" alt="Sailry 交流群微信二维码">
</p>

### 许可证

[Apache-2.0](LICENSE) · [商标](TRADEMARKS.md) · [第三方声明](NOTICE) · [第三方许可证](third_party_licenses/)

[![贡献者](https://contrib.rocks/image?repo=sailry/sailry-harness)](https://github.com/sailry/sailry-harness/graphs/contributors)
