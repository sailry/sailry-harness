# Changelog

Release entries supply the corresponding GitHub Release notes. A version is
released only after its entry is here.

## [0.6.1](https://github.com/sailry/sailry-harness/releases/tag/v0.6.1)

- Open long conversations with a read-only preview while live history loads. Keep older turns behind the pagination cursor so a refresh does not insert empty rows.
- Let desktop users choose a conversation or a terminal for a directional split when the application registers both actions. Preserve text selection in drafts and restore focus when the chooser closes.
- Keep executor configuration sync working when a saved media model is missing or no longer supports its assigned purpose. Preserve the binding as unavailable without allowing it to run.
- Distinguish denied host monitoring from a disconnected host. Stop repeated probes after a refusal and retry on reconnect. Host information no longer includes the session list or activity projection.
- Coalesce reconnect attempts, respect relay retry delays and wait for systemd during WSL startup. Improve SSH, WSL and plugin HTTP diagnostics and cancel pending uploads after failed plugin checks.
- Register the local Edge connection and open Sailry Browser in Microsoft Edge Add-ons from Browser settings. Honor group model overrides and refresh the bundled model catalog.

## [0.5.3](https://github.com/sailry/sailry-harness/releases/tag/v0.5.3)

- Bundle Sailry Browser 1.3.2 for offline installation in Chrome and Edge. Register the local host from Browser settings. Share the current page or use separate background tabs with site permissions, screenshots and PDF export. External browser tools no longer require a debugging port.
- Recognize both store extension IDs, repair stale registrations and migrate the development launcher helper when setting up the packaged desktop app.
- Keep one current conversation per bot or group. Open older conversations as read-only history and deliver new messages to the current conversation.
- Preconnect to saved model providers on selection without sending an inference request. Align sidebar rows and clip native document previews to their panel corners.

## [0.5.2](https://github.com/sailry/sailry-harness/releases/tag/v0.5.2)

- Keep sharing active while a disconnected relay recovers. Retry promptly when a relay connection closes during registration.
- Honor short pairing rate-limit windows and retry a redemption once with its original request ID.
- Distinguish relay disconnects, registration failures, peer reconnects and pairing HTTP errors in diagnostics. Suppress repeated failures and omit addresses, tickets and pairing codes.

## [0.5.1](https://github.com/sailry/sailry-harness/releases/tag/v0.5.1)

- In ordinary conversations and long tasks, automatically allow pending tool calls once after 120 seconds, including SSH trust and unrestricted access. Select the recommended choice on timeout. Manual decisions and stops take precedence. Preserve the final reply and keep linked work awaiting input when a manual decision times out. Shorten long task hints.
- Run self-contained JavaScript bundles, embedded modules and blob workers in isolated HTML previews and thumbnails.
- Let users search large skill repositories and archives, select individual skills by display name and expand descriptions on demand.
- Use the current model's lowest supported reasoning effort for conversation summaries while preserving the regular turn setting.
- Let delegated tasks reference images from the parent turn, with worktree and attachment ownership checks.
- Extend connector account setup and support table sources in Feishu, Tencent Docs, DingTalk and WeCom. Expose contact approval checks for task routing.
- Reduce memory pressure in conversation history, document previews and model requests. Recover from early exits of the optional computer helper during startup.

## [0.5.0](https://github.com/sailry/sailry-harness/releases/tag/v0.5.0)

- Add long tasks to ordinary conversations. Remember the desktop preference across sessions, expose cancellable clock tools while a task is running, and use native Persistent support when the provider advertises it. Retire Goals.
- Share retry limits, backoff and diagnostics across interrupted and empty model responses. Refresh account credentials before resending and reconcile uncertain submissions without repeating completed work.
- Keep task routing, conversation handoffs and memory scoped to the originating Bot or group. Preserve assignment changes when reconciling older sessions.
- Install speech models from the composer, rank available download sources by latency and preserve partial downloads on failover. Keep finalized dictation separate from interim transcripts.
- Refresh desktop navigation, context panels and the marketplace. Release inactive views and subscriptions earlier, bound caches and distinguish incident reports from ordinary warnings.
- Update the default ChatGPT OAuth catalog version to `0.177.3` while keeping channel overrides.

## [0.4.22](https://github.com/sailry/sailry-harness/releases/tag/v0.4.22)

- Preserve exact decimal precision for high-precision fractional numbers (beyond 12 decimal places) in `run_tool_pipeline` `aggregate` formatting via `big.Rat.FloatPrec`, falling back to high-precision scientific notation for extreme exponents.

## [0.4.21](https://github.com/sailry/sailry-harness/releases/tag/v0.4.21)

- Add first-class `run_tool_pipeline` (Programmatic Tool Calling) with full argument and `parentSchema` validation, `AfterWithFeedback` propagation, unified panic/cleanup handling, and exact arbitrary-precision numeric comparisons and aggregations.
- Add first-class `manage_context` tool, live ephemeral `<runtime-meter>`, tighter explore soft-brake, 16K adaptive tool tiering, de-noised prompts, and deferred history `SearchLabels`.
- Upgrade file reading and editing to 24-bit (`<line>:<6-hex>`) content-hash anchors with revision preservation and lightweight post-edit diagnostics.
- Add self-repairing verification hooks (`Exit 2` blocking feedback and top-level `VerifyStop` gate), unified cross-session memory learning policy, Git worktree subagent isolation (`spawn_agent(isolate: true)`), Windows JobObject process hardening, and multi-turn/compaction/concurrency benchmarks and `-race` test suites.
- Support localized desktop product display names (`identity.Desktop.LocalizedNames`, `NameForLocale`, `DisplayProductName`), hide redundant single-provider pills in `ModelPickerPanel`, render managed providers as read-only across all locales, soften dashed empty boxes, export `Skeleton` helpers in `sdk/desktop/controls`, and suppress phantom `queue_halt_unsent` toasts.

## [0.4.20](https://github.com/sailry/sailry-harness/releases/tag/v0.4.20)

- Add adaptive color schemes and custom background image support in Appearance settings, align shell borders with window transparency, soften popover/overview shadows and light-mode selection tint, redesign Quota/Usage hover tiles, and unify `kit.Result` subtitle typography.
- Launch plugin subprocesses through `program.StartGroup` to suppress blank console windows on Windows.
- Preserve exported iOS C FFI symbols on Release strip (`STRIP_STYLE = non-global`), isolate per-slice Go build caches in `cmd/sailry-mobile/build.sh`, and externalize iOS pairing preflight origin via `Info.plist` `SailryPairingOrigin`.
- Expose `MediaOptionsHost` and `SpeechReferenceHost` in `sdk/native/node`, replace product-specific media workflows with generic `EditImagesWithOptions`, gate non-standard gateway fields to managed providers, isolate music vs TTS default routing, soft-bind optional sherpa-onnx offline TTS symbols, add `kit.PageWithWidth` / `NativePage.MaxWidth`, and harden custom plugin/theme market source isolation and same-origin preview header checks.

## [0.4.19](https://github.com/sailry/sailry-harness/releases/tag/v0.4.19)

- Replace hardcoded Bot and Plugin market category whitelists (`validBotMarketCategories` and `PluginCategory` enum lock) with format validation accepting any custom category string (up to 64 bytes, non-empty, no control characters).
- Extract Bot and Plugin market category filter chips dynamically from the active catalog items instead of static lists, with optional catalog-provided localized category labels (`BotCatalogListing.Categories`, `BotCatalogEntry.CategoryLabels`, `PluginCatalogEntry.CategoryLocales`), i18n lookup (`i18n.Lookup`), and humanized fallback labels.

## [0.4.18](https://github.com/sailry/sailry-harness/releases/tag/v0.4.18)

- Add a built-in, non-removable Default Group (`team:default`) to the Bot contact list that dynamically tracks all roles without pinning itself to the top.
- Add Bot sidebar right-click Pin/Unpin (persisted via `set_pinned` in `bot.json` with pinned-first ordering) and Add External Channel actions.
- Enable the Overview/Inspector button and card on unsent draft Bot and Group conversations so project members and context can be configured before the first message.
- Improve light-mode description text contrast across the Bot sidebar, inspector, and desktop theme tokens, refresh bundled model metadata, and update README documentation.

## [0.4.17](https://github.com/sailry/sailry-harness/releases/tag/v0.4.17)

- Upgrade `github.com/egoist/mygo` to `v0.11.1` and `vercel-labs/agent-desktop` to `v1.4.0`.
- Add the right-sidebar live Computer window mirror panel with auto-open on desktop actions, zoom/pan canvas, single-revolution action glow, click-through interaction, and enabled-by-default computer-use settings (`HiddenFromMenu: true`).
- Unify Market catalog sources via `MarketSourceRegistry` and `list_market_sources` (configurable official/custom plugin, skill, theme, and bot sources; locale-aware default skill source routing `zh*` to SkillHub and others to skills.sh; plugin manifest `market_sources`; single-source dropdown auto-hiding; fixed theme preview image rendering).
- Support per-Bot preinstalled and user-installed skills (`role_skills` `origin`/`enabled`/`source`, `set_role_skill_enabled`, `install_role_skill`, Bot editor skill install modal with live market search, and Market → Skills install target menu for Global vs Bot).
- Add downstream Desktop and Node extension seams: `desktop.WithWelcome`, `desktop.WithWelcomeModal`, `desktop.WithThemeSources`, `desktop.WithRailBottomSlot`, `desktop.WithModelPickerHooks`, `Assembly.ConfigureMarketSources`, and dynamic managed model providers (`Assembly.ConfigureManagedModels`, `ManagedProviderSpec`, `ManagedModelHost`, `ManagedModelRuntime`).

## [0.4.16](https://github.com/sailry/sailry-harness/releases/tag/v0.4.16)

- Optimize profile storage footprint and cleanup: tighten diagnostic log rotation to 5 MiB × 5 files with gzip compression and 14-day retention (with smooth legacy 10 MiB upgrade rotation), auto-expire `storage/backups/node-before-upgrade-*` copies after 7 days, sweep unused clean managed project worktrees on startup, and add the `clean_storage` command plus Settings › Data storage cleanup and database compaction (`PRAGMA wal_checkpoint(TRUNCATE)` with best-effort `VACUUM`).
- Improve MCP connection diagnostics and tool budgets: classify HTTP 405/401/403/3xx/5xx, network, TLS, protocol, and stdio startup failures into clear secret-safe errors, and raise the per-server MCP tool budget to 1024 tools / 4 MiB.
- Handle project instruction symlinks gracefully: safely resolve in-worktree `AGENTS.md`/`CLAUDE.md`/`GEMINI.md` symlinks and skip external/dangling symlinks or non-regular entries with a warning instead of aborting chat turns.
- Support percentage-based per-page (`WorkspaceSlots.DefaultDetailsRatio`) and per-tab (`panel.Resource.DefaultWidthRatio` / `panel.ModuleTab.DefaultWidthRatio`) right-sidebar default widths, defaulting Session and Bot right sidebars to 35% of the workspace area; unify reply status text to `textSize` (14px default) and `SidebarGroup` headers to `RowFont` (14px) + `SecondaryInk`.

## [0.4.15](https://github.com/sailry/sailry-harness/releases/tag/v0.4.15)

- Remove the default 200-step cap on main conversation turns (`Options.MaxModelSteps == 0` now allows unbounded main turns while preserving explicit positive caps and delegated subagent turn budgets).
- Prevent docked connection and plugin assistant drafts from borrowing a local project in `scopedConversation`, clear stale project/worktree state for resource and projectless assistant drafts, stop sending `Project` with `Config.Resource` or stale `Worktree` when `Project` is nil in `start_session`, and block project retargeting on plugin assistant drafts.

## [0.4.14](https://github.com/sailry/sailry-harness/releases/tag/v0.4.14)

- Normalize empty draft worktree path to the selected workspace path in `workflowConversationWorkspace` so async project menu workflows do not drop when the default worktree resolves mid-flight.

## [0.4.13](https://github.com/sailry/sailry-harness/releases/tag/v0.4.13)

- Restore hover-only disclosure chevron visibility on `SidebarProjectRow` to preserve accepted sidebar pixel parity.

## [0.4.12](https://github.com/sailry/sailry-harness/releases/tag/v0.4.12)

- Classify folder attachment selection rejections (`too_many`, `too_large`, `empty_directory`, `directory`, `special_source`, `changed`) as structured `attachmentSourceError` values with user-facing toasts and warning logs instead of reporting `desktop.files_upload_failed:internal` to Sentry, and normalize folder paths with `filepath.Clean` for Windows trailing slashes.

## [0.4.11](https://github.com/sailry/sailry-harness/releases/tag/v0.4.11)

- Fix `startupLocale` off-main-thread deadlock before `mygo.App.Run()` by resolving via `mygo/i18n.Locale()`.
- Reconcile stale deleted team/role selection on both local and remote `not_found` paths in composer `withComposerTeam`.
- Replace `TestMain` fast-sync hooks with `init()` to prevent `-tags integration` conflicts, settle `picker` UI transitions in `view_test.go`, and retry transient `notarytool` network timeouts in macOS packaging.

## [0.4.10](https://github.com/sailry/sailry-harness/releases/tag/v0.4.10)

- Support project `@Bot` multi-mentions with parallel multi-subagent delegation, persisted explicit `set_session_roles` state (`sessionExplicitRolesKey`), and scoped role-refresh validation resilient to unrelated broken roles.
- Improve Store, Engine, and Desktop UI performance with batched SQL queries, scoped wakeups, adaptive active-route task reconciliation, zero-alloc context meter caching, bounded session/markdown caches, and ACP inline error banner / compaction failure handling.
- Polish Desktop UI across composer, sidebar, dialogs, and controls, and fix production Sentry issues (`SAILRY-HARNESS-BR`: omit `apply_agents`/`apply_team` on fixed-roster sessions; `SAILRY-HARNESS-BP`: reconcile deleted team/role selection on `not_found`).
- Overhaul CI caching and test sharding (`go-cache` prefix restore-keys and rolling refresh, `-p 4` sharding, `archcheck` in `lint`, Android/CocoaPods caches) and expand fast realistic/acceptance test coverage.

## [0.4.9](https://github.com/sailry/sailry-harness/releases/tag/v0.4.9)

- Sanitize top-level `oneOf`, `allOf`, and `anyOf` combinators from Anthropic Messages tool `input_schema` definitions (merging branch properties and unconditional `allOf` required fields while preserving nested combinators and local engine validation).
- Add `ConversationSpec.ComposerAttachMenu` and `composer.Context.AttachMenu` so host pages can replace the direct-click `+` attach button with a custom popup menu, and extend `WorkspaceSlots.WideDetails` sizing and drag-resize support to scoped native right panels.

## [0.4.8](https://github.com/sailry/sailry-harness/releases/tag/v0.4.8)

- Provide default `Save as` and `Open` actions for `Services.OpenDocumentTab` and modal file previews, with cross-platform filename sanitization in `safePreviewBaseName`.
- Support `DemoToolCall` and appending turns to existing (including projectless/nullable-worktree) sessions in `SeedDemoSession`, with JSON validation on seeded tool arguments and results.

## [0.4.7](https://github.com/sailry/sailry-harness/releases/tag/v0.4.7)

- Retry composer `set_session_team` once on stale session or team `revision_conflict`, clear stale `TeamSelection` state on definite failure, and classify optimistic-concurrency composer `revision_conflict` rejections as expected warnings instead of Sentry errors.
- Include `DocumentFile` in Harness demo preview fixtures and format Go sources.

## [0.4.6](https://github.com/sailry/sailry-harness/releases/tag/v0.4.6)

- Add an embedded offline document previewer (`docviewer`) supporting 44 rich document formats (PDF, Word/Excel/PowerPoint, OFD, EPUB, email, mindmap, and more) with Sailry dark/light theme synchronization, strict CSP without inline scripts, unified delayed loading feedback, and third-party license notices.
- Expose reusable downstream document preview SDK primitives (`view.IsRichDocument`, `view.RichDocumentLimit`, `Services.DocumentView`, and `Services.OpenDocumentTab` with automatic modal dialog fallback on pages that own `WorkspaceSlots.Details`) while keeping `docviewer` isolated to `internal/desktop/live`.
- Harden external browser CDP multi-session cancellation and lifecycle (`newWindow`, `switchTo`, `switchToFrame`, `shared.rootInUse` cleanup, orphan Chrome cleanup) and built-in browser background-tab tracking and focus state synchronization.
- Improve Windows updater reliability (`Failure.Unwrap()`, backoff retries, hardened install log), fix Composer role/team model resolution and Bot/Group notices, reconcile worktree membership, and harden Settings website URL validation.

## [0.4.5](https://github.com/sailry/sailry-harness/releases/tag/v0.4.5)

- Automatically reconcile extra columns, changed table definitions/constraints, changed indexes, and corrupt or mismatched derived `knowledge.turso` databases during startup instead of blocking launch.
- Open dedicated background tabs in CDP attached mode, add a macOS AppleScript background tab backend as priority #2 after CDP, and show an inline connection hint alert with concise copy in Browser settings.
- Add ACP degeneration circuit breakers, runtime exploration-streak guidance, and whole-file `read_file` guidance.
- Render inactive subagent avatars in neutral gray, restore the `Chat` icon for Projects, add universal `WindowBinding.RailUnread` rail unread dots (eliminating ghost Bot/Projects dots), hoist sidebar dialogs to window overlays, and reuse the unified model picker for mounted profiles.

## [0.4.4](https://github.com/sailry/sailry-harness/releases/tag/v0.4.4)

- Enable the native external browser by default, attach directly to a running local Chrome/Edge/Brave/Arc via CDP (`DevToolsActivePort` / port `9222`) without disturbing user tabs or processes, and fall back to launching a visible local Chrome window with a shared persistent login profile.
- Replace external browser screenshot-driven interaction with a read-only CDP DOM `external_browser_snapshot` tool and element `ref` targeting across click/type/select/inspect actions, mark core CDP tools eager, and remove `external_browser_screenshot` from the external browser catalog.
- Restore Bot and Group header `+` New Session and History icon buttons, resolve live Bot/Group models on `/new` and wire hidden-picker model notices to the role/team editor, and restore the sidebar primary `+ New conversation` action.
- Show single-line session titles or normalized message previews (with ellipsis truncation, search matching, and right-aligned relative age) in docked conversation history pickers.

## [0.4.3](https://github.com/sailry/sailry-harness/releases/tag/v0.4.3)

- Allow DNS-resolved Fake-IP placeholders (`198.18.0.0/15`) for direct public hostname `web_fetch` requests while still rejecting literal private/reserved IP URLs.
- Unify mid-flight task guidance consumability across admission, `PendingGuidance`, and `TakeGuidance`, enable task policy guidance on initial and rebound project task turns, preserve lower task permissions when guidance is released, and prevent foreground-child turn livelocks.
- Automatically prune incompatible stored plugins during startup and backup restore instead of blocking launch.
- Route Bot and Group system notification clicks to `page:bot` and suppress Smart Permission approval alerts unless human review is required.
- Automatically defer non-core tool schemas on small context window models (`<= 16K`) while keeping core interactive and planning tools eager, and refresh bundled model metadata.

## [0.4.2](https://github.com/sailry/sailry-harness/releases/tag/v0.4.2)

- Harden Bot and Group model inheritance across credentialed providers, group-chat `spawn_agent` delegation, team session capture (skipping disabled inactive member providers), and session handoff (`ReadRoleContextWindowInTeam`, `RebindProjectTaskWorkSession`, plugin-mode switches).
- Fix `StartProjectTaskBound` preserving explicit `mode` on legacy Bot discussions, collapse interactive `@Lead @Member1 @Member2` multi-mentions to one coordinator turn while preserving sequential `QueueModuleTurn` opinions, refresh delivery rosters without bumping session revision, and remove product-specific field/tool coupling from Harness.
- Separate standard (`code`) and `flagship` workflows, stop unconditionally re-emitting unchanged `discussion_identity` into `<turn-context>` for better KV-cache reuse, and slim redundant Bot/squad prompt instructions.
- Unify Desktop dark-mode blue accent tokens and composer mention pills onto `LinkInk()` (`#82c1f1`) and fix composer `@`/`/` triggers and candidate keyboard navigation.

## [0.4.1](https://github.com/sailry/sailry-harness/releases/tag/v0.4.1)

- Include module databases (`storage/modules/*.turso`, both open and unopened on disk) in profile backup snapshots, archive validation, and restore integrity checks.
- Fix Bot and mounted conversation `/compact` routing, keep `/compact` available on `Profile`-scoped mounts, hide `/model` and `/reasoning` when model controls are hidden, and silence expected `read_turn`/`read_conversation_run` `revision_conflict` warnings.
- Harden agent compaction handoff parsing against embedded JSON examples inside rendered Markdown, prose-prefixed unfenced JSON, and numbered/localized Markdown headings, and include a bounded response preview in local compaction failure diagnostics.
- Raise `NativeModuleJSONLimit` to 1 MiB for large native module responses, add zero-PII `response_format` and `upstream_error_class` telemetry enums, fix the mobile bridge lint issue, and mark stable library releases as GitHub Latest.

## [0.4.0](https://github.com/sailry/sailry-harness/releases/tag/v0.4.0)

- Introduce Bots, Squads, inbox discussions, and market Bots discovery and installation across Node, Desktop, and Mobile, with standalone Host system tray controls and the macOS Permission Guide window.
- Redesign the Desktop model picker, context/quota/telemetry popovers, and Markdown/UI tokens (`LinkInk`, `DialogHeader`, `TitleGap`, single-line sidebar rows with `InlineDetail`, and optional `WindowContext.ProjectsEnabled` gating for Reminders, Scheduled Tasks, and Usage).
- Move interactive terminal PTYs and services cleanly into optional downstream product modules via `TerminalRuntimeBinding`, and expose fail-closed `CommandAuthorizer` / `AuthorizeCommand` in `sdk/native/node` for profile-scoped native module services.
- Harden agent turn execution and desktop runtime reliability: preserve queued-steer and child-handoff control signals across stage wrapping, fix tool-queue reader tracking, block live Node RPCs during Demo Mode, preserve remote host identity on unassigned drafts, and restore legacy Git inspection diagnostic classification.
- Optimize Mobile iOS rendering, gesture handling, background snapshot encoding, portrait QR pairing scanner, and silent task session visibility.

## [0.4.0-alpha.4](https://github.com/sailry/sailry-harness/releases/tag/v0.4.0-alpha.4)

- Unify Desktop highlight, mention, and link tokens onto `LinkInk()`, add declarative `RegisterLinkScheme` / `RegisterLinkSchemeWithPriority` support, and render `sailry-bot://` references as non-interactive avatar badges with description tooltips.
- Polish Bot and Group Desktop workspaces: remove recent-session clutter on project new-session pages, default-select the most recent project, display Bot model names beside overview titles, consolidate card actions into vertical overflow menus, add the inline Bot context ring popover with borderless tinted usage tiles, and unify sidebar waiting indicators to status dots.
- Make Markdown tables fill available container width and scroll internally when overflowing, remove background fills from dashed empty-state boxes, remove subtitles from shared `kit.DialogHeader` (and export `DialogHeader`/`DialogHeaderRow`/`DialogFooter` via `sdk/desktop/controls`), and unify row title-description spacing on `kit.TitleGap`.
- Fix `botdesktop` native module RPC envelope unwrapping and profile-scoped authorization, implement `moduleapi.CommandPolicies` (`RegisteredCommands`) and local-owner checks on `BotService`, and fix the invisible `terminal_take_control` primary button label.
- Lock the Android pairing QR scanner (`PairingScannerActivity` + `CaptureActivity`) to portrait orientation.

## [0.4.0-alpha.3](https://github.com/sailry/sailry-harness/releases/tag/v0.4.0-alpha.3)

- Reinforce ACP text-only tool protocol instructions and replay reminders so models emit Sailry XML tool calls instead of attempting unregistered native function calls on long histories.
- Require executor final reports to preserve live preview URLs, listening ports, running processes, and deliverable artifacts for seamless handoff.
- Optimize Mobile iOS rendering, gesture handling, and remote connection responsiveness: replace `ShaderMask` glass borders with `CustomPainter`, skip unnecessary card `BackdropFilter` and identity `ColorFilter` passes, isolate transport RTT updates onto `transportListenable`, offload large `seed_snapshot` encoding to a worker isolate, decouple `LiveTimeline` rebuilds, and eliminate `Slidable`/scroll gesture conflicts.
- Fix Mobile session and terminal filtering so dispatched project task sessions (`config.silent = true`) remain visible in the chat list while SSH terminals, agent tool PTYs, and unscoped shells are excluded.
- Extract `view.Visibility` into `sdk/desktop/view` so native workspace pages cleanly release Node observations when hidden while preserving window-scoped state across page switches.
- Resolve the `agy` CLI against the Node's captured login-shell `PATH` when reading provider account usage (and return `not_configured` when absent), fixing macOS GUI `.app` `read_provider_account_usage:unavailable` failures.

## [0.4.0-alpha.2](https://github.com/sailry/sailry-harness/releases/tag/v0.4.0-alpha.2)

- Redesign the Desktop model picker into a unified single-column panel with horizontal brand filtering, collapsible multi-channel rows, and a bottom segmented thinking-effort strip; remove deprecated model score polling.
- Redesign Desktop context, quota, TPS, and turn telemetry popovers with click-only triggers, neutral borders, consistent remaining-percentage semantics, and per-Bot merged telemetry aggregation.
- Fix multi-process ACP session routing so an uncloseable stale agent process never resumes an outdated in-memory session and overwrites later rework steps.
- Fix Bot direct-chat sessions pinning stale default models after a Bot profile changes, require settling open `update_plan` checklists with periodic staleness reminders, and keep session progress visible across follow-up turns.
- Reverse executor pairing direction (`PairingHost`) so Share displays this machine's code and Add connects via pairing code, streamline SSH host installation, and support unscoped local terminals with admin-checked outcome inspection.
- Fix iOS Xcode 16+ Debug Dylib entry-point crashes (`ENABLE_DEBUG_DYLIB = NO`), gate China Mainland wireless-data preflight cleanly, and surface detailed pairing diagnostics across Mobile locales.

## [0.4.0-alpha.1](https://github.com/sailry/sailry-harness/releases/tag/v0.4.0-alpha.1)

- Add Bots, Squads, inbox discussions, and market Bots catalog discovery and installation across Node, Desktop, and Mobile.
- Add standalone Host system tray controls and the macOS Permission Guide window with live TCC permission status polling and deep-link authorization.
- Surface release notes in Desktop update dialogs and updater feeds, add cursor-resumable batched Node event subscriptions, and improve mobile sync and transition responsiveness.
- Harden browser tab lifecycle, local skill source discovery, model diagnostic classification, and Node configuration logging based on 0.3.x telemetry.

## [0.3.3](https://github.com/sailry/sailry-harness/releases/tag/v0.3.3)

- Resume an interrupted legacy profile migration from the latest source databases when the old app wrote new data before installation. Users do not need to delete database logs, backups or migration files.

## [0.3.2](https://github.com/sailry/sailry-harness/releases/tag/v0.3.2)

- Fix a crash when a signed macOS application renders PDF pages for preview or OCR. PDF rendering no longer requires executable memory generated at runtime; application signing permissions are unchanged.

## [0.3.1](https://github.com/sailry/sailry-harness/releases/tag/v0.3.1)

- Fix Windows startup when adopting a stopped legacy profile. Migration retains exclusive ownership while renaming the profile, including when resuming a migration interrupted in 0.3.0.

## [0.3.0](https://github.com/sailry/sailry-harness/releases/tag/v0.3.0)

- Distribute Harness as a Go module. Harness tags provide source and release notes; downstream products own application packages and update feeds.
- To reinstall the last packaged Harness Host, pass `--version 0.2.13` to its installer. For Sailry Code Host, use the [Code installer](https://github.com/sailry/sailry-code/releases) with `--version 0.3.0` once its packages are published.
- Include session HTML documents and isolated interactive previews in the standard Host assembly. Existing Brief documents retain their revision history and original rendering resources; new documents do not require a plugin install.
- Enforce read-only execution for Plan and delegated reviewers. Apply a package's product and module requirements to official skill discovery, preview and installation as well as whole-package installs.
- Cancel recovered child runs with their parent, honor shared provider cooldowns, and keep unpreparable images as references. Verify that remote images still match the displayed content before opening, saving or copying them.
- Preserve file revision checks when reapplying patches, and prevent stale child results from replacing newer workspace revisions.
- Recheck project visibility before delivering a subscription's first snapshot. Deliver authorized terminal exit frames and keep conversation asset pages within the transport limit.
- Retain child guidance when a turn exhausts its budget. Load installed theme images off the UI thread and stop rendering workspace panes after they close.

## [0.2.13](https://github.com/sailry/sailry-harness/releases/tag/v0.2.13) — 2026-11-25

- Keep the Desktop responsive when a store write is slow, and save large tool results quickly.
- Show MCP tool calls by server and tool name on Desktop and Mobile.
- Keep native compaction history and replayed compaction items intact, end compaction when its retries run out, and classify provider failures by every error code they name.
- Keep ACP sessions consistent across processes, model switches and `/compact`, measure a corrected reply's context by its last prompt, and stop logging tool-call updates as invalid.
- Keep private Bedrock and Vertex AI endpoints, validate cloud endpoints when saved, and cache Vertex AI tokens without blocking or leaking them.
- Answer repeated concurrent reads in one reply by reference and point unknown tool names to `tool_search`.
- Fix the details panel and sidebar of main terminal panes, stop subagents from the keyboard, and fix session removal, child guidance and pricing edge cases.

## [0.2.12](https://github.com/sailry/sailry-harness/releases/tag/v0.2.12) — 2026-11-25

- Add Amazon Bedrock and Vertex AI model routes.
- Compact natively on routes that offer it and fall back to the Sailry summary when a route rejects or fails it. Native compaction waits out rate limits like other requests.
- Serve several conversations from one ACP agent process, queue requests beyond a package's declared concurrency, and keep agent sessions across process restarts. Repair or ask again for malformed ACP tool calls in the same session.
- Retry forbidden and quota failures from pooled gateways and report exhausted balances.
- List project terminals in the Desktop sidebar and open them as kept tabs. Drag header tabs to reorder them, and bind the details panel to the pane that opened it.
- Keep Stop available for subagents that outlive their reply, and stop running sessions before removing them.

## [0.2.11](https://github.com/sailry/sailry-harness/releases/tag/v0.2.11) — 2026-11-24

- Open Mobile with the last confirmed host and conversation views. Search indexed messages offline in the selected project, keep the last view during reconnects, and clear it when access ends.
- Unify Mobile host, project and workspace pickers, improve text contrast, and show reconnect status above the conversation without moving the transcript.
- Keep expanded tool calls visible as new calls arrive on Desktop. View and copy full tool tables.
- Open reasoning effort choices on click in the Desktop model picker and refresh stale model scores across aliases.
- Let full-permission file tools use absolute paths outside the worktree. Mixed patches retain workspace checkpoints and return revisions for later edits.
- Refine team role presets, add a UI design role, and keep delegated tools and task activity visible in the conversation.

## [0.2.10](https://github.com/sailry/sailry-harness/releases/tag/v0.2.10) — 2026-11-24

- Improve Anthropic-compatible gateway requests and discovery, use advertised thinking capabilities, and accept OpenAI endpoint URLs with or without a trailing operation.
- Resume queued turns and apply user guidance during streaming. Recover context-limit errors while preserving prompt cache reuse and reasoning settings.
- Run workspace, code index, connection, memory, browser, computer-use, and web-search tools in native modules, with corresponding Desktop settings.
- Group repeated tool calls, wrap long tool output, and keep timed-out foreground commands running in the background.
- Speed up Statistics and SSH browsing, refresh SSH listings in place, and recover stalled model connections sooner.

## [0.2.9](https://github.com/sailry/sailry-harness/releases/tag/v0.2.9) — 2026-11-23

- Open workspace text in the built-in editor with one click, including files without a recognized extension. Keep unsupported files selected in the file list and refresh file lists in place.
- Keep tool groups and command output collapsed until opened. Release unused tool details, conversation history, terminal frames, and plugin views. Reduce copying during streamed updates.
- Show context capacity, cache hits, and two rows of request details in the desktop context meter. The meter and Statistics calculate TPS over the full request and show time to first token separately.
- Add multi-selection to desktop session lists. Preserve mobile scroll position during conversation updates and restore session information after reconnecting.
- Let delegated turns inherit the parent session's available tools within the selected role and approval limits.
- Let downstream builds choose desktop modules, mobile pages, project resources, and the code index at build time. Relay packages are published through [Sailry Relay](https://github.com/sailry/sailry-relay/releases).

## [0.2.7](https://github.com/sailry/sailry-harness/releases/tag/v0.2.7) — 2026-11-22

- Keep sent messages in the correct queue or transcript while admission and history updates arrive, and resume queued inputs after stopping a turn.
- Bound recovery after HTTP 524, preserve cancellation and completed tool results, and release collected child tasks from active parent turns.
- Measure output throughput over complete requests, including time to first output. Preserve cache read and write coverage and request-level history diagnostics.
- Reduce long-session tool replay, code graph rebuild allocations and mobile history projection time. Handle large Git worktree inventories without losing records.

## [0.2.6](https://github.com/sailry/sailry-harness/releases/tag/v0.2.6) — 2026-11-21

- Reduce long-conversation allocation and switching stalls with bounded background
  preparation and linear text assembly. Refresh the asset inventory on canonical
  changes rather than streamed text or statistics. Remove the fixed 320 MiB Go
  heap ceiling that can force repeated collections in a larger Desktop and Node.
  Start plugin status observation without reading an unused full Node snapshot.
  Reopen at the latest page when there is no saved reading position. Skip
  replay-only text in history reads and compute statistics metadata once per turn.
- Send smaller conversation image previews over Link and prioritize visible
  tiles within the decoded card cache budget. Keep original images for full-size
  viewing, copying and saving. Send source references instead of repeating reply
  text in the Mobile bridge.
- Read Git ignore rules along changed paths instead of recursively scanning the
  repository for metadata notifications. Release the code reader between files
  and use native Git to list checkouts with per-worktree configuration.
- Put interface size and conversation font size in Settings > Appearance. Zoom
  through four levels, giving the conversation sidebar extra room where it fits.
  Beyond the largest view, increase conversation text and undo those steps first.
- Add focus-scoped conversation tabs and directional splits. Keep an explicitly
  retained tab visible even when it is alone. Highlight the focused split title
  with the primary color and enlarge or restore it from the header without
  discarding the layout or stopping tasks. Do not let a delayed session-open
  request override a more recent sidebar selection.
- Show at most five lines of a sent user message until expanded. Keep the full
  text available for copying and editing.
- Remember new-conversation team and model choices before the first send, including
  across restarts, without rewriting existing sessions or borrowing another Node's
  model configuration.
- Refuse to archive sessions with unfinished work, including through bulk actions.
  Switch all project lists between active and archived conversations from the
  sidebar sort menu without rebinding open tabs, split panes or their drafts.
- Refresh missing workspace files without repeated stale reads, preserve unsaved
  drafts, and inspect uncertain trash results without dispatching the mutation again.
  Keep the request identity of an uncertain send while its conversation is still
  loading. Distinguish unsupported attachment directories and special files from
  I/O failures.
- Render public HTTPS images and linked badges in Markdown documents without
  changing the HTML sandbox or Mermaid rendering. Fix linked-image layout crashes.
- Recover eligible missing-usage and HTTP/2 stream failures within the existing
  replay budget, without rerunning completed tools or inventing token usage.

## [0.2.5](https://github.com/sailry/sailry-harness/releases/tag/v0.2.5) — 2026-11-20

- Replace Iroh with libp2p for remote connections. Paired devices can move
  from a relay to an authenticated LAN connection. Upgrade the controller and
  Host together: existing Iroh addresses cannot dial libp2p peers. Pair again
  to refresh addresses and use a libp2p relay if one is needed.
- Keep queued messages editable while a turn runs. If its recipient is
  stopping, leave the message in the tray instead of sending it as guidance.
  Improve history loading, tool activity and terminal access on Desktop and Mobile.
- Preview delivered files and HTML documents from their cards, switch document
  versions without losing the current preview, and submit document form answers
  once. Desktop Markdown documents now render Mermaid diagrams.
- Export and import configuration from Data settings. Improve MCP startup and
  recovery, web search fallback and managed worktree diagnostics.
- Record which workspace operation failed without sending file contents or
  paths. With error reporting enabled, distinguish expected queue races from
  errors and retry transient delivery failures within a bounded retry budget.

## [0.2.4](https://github.com/sailry/sailry-harness/releases/tag/v0.2.4) — 2026-11-20

- Page conversation turns with their consumed guidance, recover earlier pages
  on scroll, and preserve a small scroll bookmark when releasing a transcript.
  Reuse unchanged model lists and scores and limit decoded transcript images.
- Fold completed conversation activity and group consecutive tool calls. Show
  readable tool errors and include fault codes and actionable details in model
  results. Display command output in the regular result style for any exit code.
- Preserve a running turn's configuration for guidance and capture current
  settings for queued messages. Retain the latest output of promoted commands
  and settle completed commands when storage temporarily refuses a write.
- Query code on demand by default and give each host a switch for persistent
  indexing. Batch checkpoints in the bundled Code Review plugin.
- Restore the community plugin catalog and browse skills by source with
  scrolling pagination. Save custom instructions through settings autosave.
- Show host connectivity in Mobile conversations and recover conversation,
  workspace and terminal observations after a connection drops.
- Improve native library discovery and validate existing database identity
  during startup. Preserve cached input details in usage aggregation.

Desktop, Host and Mobile use Link protocol 2. Upgrade connected components
together for history pages that include guidance across turn boundaries.

## [0.2.3](https://github.com/sailry/sailry-harness/releases/tag/v0.2.3) — 2026-11-19

- Reduce memory and CPU use in long conversations through paged history,
  visibility-scoped tool results and images, and reused transcript projections.
  Release detached histories, subscriptions and completed index batches.
- Cancel foreground work and child agents promptly, preserve durable stop
  receipts, and recover uncertain operations through their original requests.
- Route collaborative work by team responsibilities. Add six role presets with
  model guidance, refresh Code Review rules, and strengthen coding instructions.
- Add host-specific custom instructions to conversation settings. Refresh
  knowledge collection progress reliably after indexing and host switches.
- Restore tool execution sweeps, keep thinking indicators aligned with visible
  activity, reveal requested detail panes, and confirm application quits.
  Keep toast notifications informational.
- Measure token throughput from the first model output and show per-step
  throughput, time to first token and connection timing in conversation details.
- Refresh model features without losing configured choices. Correct keyless
  plugin channel status and grouping, refresh channel presets after package
  changes, and support Antigravity xhigh model variants.
- Recover Desktop and Mobile drafts, terminal operations and history actions
  without repeating writes, and retain host-scoped state across reconnects.

Desktop, Host and Mobile continue to use Link protocol 2.

## [0.2.1](https://github.com/sailry/sailry-harness/releases/tag/v0.2.1) — 2026-11-18

- Refresh available ChatGPT OAuth models and resolve sign-in status from the
  stored account. Keep prompt cache affinity for the same conversation and
  report cached tokens consistently across model protocols.
- Allow delegation in Collaborate mode when a single model is configured.
- Limit memory retained by code indexes, reconcile overlapping file changes,
  and keep code tool output within its configured budget.
- Match Git history against the requested file path.
- Keep usage reports stable when switching filters or grouping. Fill the
  activity heatmap to the card width and keep its latest date at the right edge.
- Align conversation image thumbnails, distinguish step states, and refine
  chart hover details.

Desktop, Host and Mobile continue to use Link protocol 2.

## [0.2.0](https://github.com/sailry/sailry-harness/releases/tag/v0.2.0) — 2026-11-18

This is the first stable release of Sailry's Go runtime, shared Client and Link
layers, and rebuilt Desktop and Mobile controllers.

### Changes

- Organize local and directly connected hosts through the initiating
  controller's unified resource directory. Keep projects, files, history and
  execution on their owning Node.
- Persist remote project, worktree and knowledge directory summaries for offline
  display and cold-start recovery. Preserve drafts and selection across reconnects;
  clear restricted projections after access revocation or connection removal.
- Configure each host's own models, credentials, plugins, plugin settings, KV
  data and hooks. Desktop settings follow the selected host and show its
  installed settings panels. Credentials renew on their owning Node, with
  same-account recovery for waiting tasks. Admitted tasks keep their captured
  credentials and package versions.
- Select the highest compatible plugin release on the execution Node. Add
  official version history, per-version release notes, compatible version
  switching and version pinning. Exclude withdrawn and unsupported releases
  from installation and ordinary update prompts.
- Preserve official plugin update sources and immutable published version
  mappings. Retain installed settings and enabled choices, and reject conflicting
  replacements without overwriting concurrent work.
- Load document images through their captured host and worktree file routes on
  Desktop and Mobile, with confined relative paths, bitmap and SVG support,
  offline caches and dependency refresh.
- Create conversations when their first message is accepted. Stage desktop
  attachments in the draft and send uploaded images with the conversation
  model when it supports vision. Fill model capabilities from the catalog
  when adding a model.
- Keep Files and Git scoped to their selected project and worktree across
  conversation changes. Support linked worktrees on Linux. Use the shared
  Client to classify conversation activity on Desktop and Mobile.
- Support custom API-key channel headers. Bundle model metadata for offline
  capability and reasoning controls, refresh missing datasets when opening model
  settings, and maintain the bundled snapshot through scheduled repository updates.
- Refine host navigation and platform icons, conversation tabs, split panes,
  queued messages, provider editors and Mobile model controls.
- Fix Windows startup compatibility checks and background Git console windows;
  enlarge the Windows application icon without changing the macOS icon.
- Keep conversation history reads available under concurrent writes by waiting
  for active storage checkpoints when opening a new read snapshot.

### Compatibility and distribution

Desktop, Host and Mobile use Link protocol 2; upgrade the communicating
components together. Plugin manifests and the Sailry extension remain version 1.
Existing Turso storage is validated in place; unsupported storage generations
are rejected without replacing the database. Archived databases and preview
`.sqlite` files are not automatically selected or converted.

Desktop packages are available for macOS and Windows, Host archives for macOS
and Linux, and Mobile builds for Android and iOS. iOS distribution uses
TestFlight. Linux Desktop is not included. Signed in-app Desktop update
installation is currently available on macOS; Windows provides installer and
portable packages.

## [0.2.0-alpha.2](https://github.com/sailry/sailry-harness/releases/tag/v0.2.0-alpha.2) — 2026-11-17

### Changes

- Use the initiating controller's unified directory for local and directly
  connected hosts. Keep entry and target identities separate through Desktop,
  Mobile, resource operations, subscriptions and request recovery.
- Keep projects and knowledge on their selected storage Node, with private or
  shared visibility independent of location. Aggregate knowledge retrieval and
  preserve source identity, citations and partial failures across hosts.
- Keep personal configuration authoritative on the controller and cache exact
  source IDs, revisions, settings and package digests separately for each user
  on execution hosts.
- Share execution credentials from the controller without copying renewal
  secrets. Refresh after one quarter of the actual token lifetime and resume an
  expired model step in its original turn after the same account is renewed.
- Commit personal plugin KV and local dispatch or session effects atomically,
  then reconcile only the personal writes through a durable outbox and source
  revision checks. Preserve conflicts and never replay scheduling or other effects.
- Add execution-host selection to independent reminders and scheduled tasks.
  Keep edits, controls, queue jobs and history on the resource's original host.
- Bind database files, SSH key files and SSH agents to their actual Node so
  cached configuration cannot resolve a path or credential on another machine.
- Group the official WorkBuddy package's regional channel choices under one
  brand while preserving their route and account identities.
- Classify paired mobile shells and controller Nodes from authenticated peer
  metadata, preserving stored history and direct trust while retiring identity
  merge, sponsorship and imported-directory access paths.
- Load saved Mobile hosts before refreshing remote directories, so an offline
  host does not block startup or access to other hosts.
- Preserve captured API keys for remote conversations after a channel changes
  its current key, while continuing to enforce revocation and expiry.
- Keep captured model authentication available after a plugin update or an
  unrelated settings change without bypassing disabled or removed packages.

### Compatibility

Desktop, Host and Mobile use Link protocol 2 and must be upgraded together.
The plugin manifest and extension remain version 1; packages using the new
multi-host methods require Sailry `0.2.0-alpha.2`. Data migration from
`0.2.0-alpha.1` is not supported.

## [0.2.0-alpha.1](https://github.com/sailry/sailry-harness/releases/tag/v0.2.0-alpha.1) — 2026-11-16

This prerelease is the first distribution of the Go rewrite. It includes Desktop
for macOS and Windows, Host for Linux and macOS, and Mobile for Android and iOS.
iOS builds are distributed through TestFlight. Linux Desktop is not included.

### Data compatibility

The release uses the existing `~/.sailry` profile location. On first launch,
recognized Rust databases, plugin packages and attachments are preserved under
`storage/rust-archive/` before the new SQLite storage is initialized. Rust sessions
and settings are not imported into the Go application. Node identity, controller
preferences, themes and project files remain in place.

### Changes

- Replace the Rust execution backend with the Go Node, shared Client and Link layers.
- Add desktop conversation tabs, split groups, independent project terminals and active/archived project session lists.
- Improve conversation scrolling, tool progress, image previews and toast visibility above dialogs.
- Restore OAuth callbacks, automatic model discovery and immediate model-picker refresh after channel changes.
- Fix hosted image generation compatibility and keep generated images in final outputs.
- Preserve Claude tool continuation with stable channel session identity and scoped thinking replay; retain canonical text and tool history when switching models.
- Read complete instruction files within actual model context capacity.
- Add an offline mobile demonstration host through pairing code `888888`, including an interactive simulated terminal.
- Refine mobile host selection, connection recovery, theme controls and terminal presentation.
- Expand desktop theme rendering and update the bundled themes.
- Set the desktop minimum window size to 1024 by 768.

### Distribution and updates

Desktop update catalogs and macOS update archives are signed and verified against
the bundled publisher keys. This alpha is available through the experience update
channel; stable-channel clients do not select prereleases. Windows installers and
portable archives are available from GitHub Releases; in-app installation is
currently supported on macOS only. Remote Host updates use the versioned Host
archives and installer checksums published with the release.

## [0.1.5](https://github.com/sailry/sailry-harness/releases/tag/v0.1.5) — 2026-11-08

- Replace Goose execution with Sailry's Agent loop and Rig provider integration
- Share MCP connections while isolating session cancellation, approvals and failures
- Keep device pairing reliable during concurrent storage writes
- Improve tool execution, Git pagination, file search and failure reporting
- Add pinned sessions and terminals, project and branch menus, and model scores
- Refine model controls, connector status, keyboard shortcuts and desktop updates
- Preserve mobile model features and refresh views when returning to the app
- Simplify browser element references and correct Windows browser layering and tab contrast
- Publish macOS and Windows Desktop, macOS and Linux Host, Android and iOS packages

Linux Desktop is not supported in this release.

## [0.1.4](https://github.com/sailry/sailry-harness/releases/tag/v0.1.4) — 2026-11-05

- Relicense Sailry under Apache-2.0 ([baacb30](https://github.com/sailry/sailry-harness/commit/baacb301f030fc26b45a91acdae7b8396a509eb1))
- Keep the install progress ring circular ([612bf4b](https://github.com/sailry/sailry-harness/commit/612bf4b33d012155cc52d44192309625a5085125))
- Name provider picker collection types ([8773406](https://github.com/sailry/sailry-harness/commit/87734064fb70fc9999e08ad67829cc6395cc2430))
- Compile macOS tests once and shard their runs ([96111c9](https://github.com/sailry/sailry-harness/commit/96111c96dc1d9dd58bf138921e80d3d16b3a8496))
- Include runtime parsers in shared test archives ([6dc39b5](https://github.com/sailry/sailry-harness/commit/6dc39b54bd9eca0f6d1e13abeaf8c2a1c8e07492))
- Keep automatic session read acknowledgements silent ([ad24107](https://github.com/sailry/sailry-harness/commit/ad241078e25b856cebdf4e322a63f79c1b56f9ae))
- Retry conflicting automatic read acknowledgements ([2ad8e3b](https://github.com/sailry/sailry-harness/commit/2ad8e3b4143f2414867594de30bf26af9aac6416))
- Require shared test shards for product readiness ([bc2cb20](https://github.com/sailry/sailry-harness/commit/bc2cb20afca6161311da974a244e7e8d0cd0b7b4))
- Bound file previews with incremental size accounting ([fc69e5c](https://github.com/sailry/sailry-harness/commit/fc69e5c18a184585151066f4eabefd345a428623))
- Settle cancelled delegated waiters before releasing ownership ([7891be6](https://github.com/sailry/sailry-harness/commit/7891be645b2a7009ceaeb78525622c4301d65570))
- Reuse verified Checks results for unchanged product inputs ([3431eaf](https://github.com/sailry/sailry-harness/commit/3431eaf77b0aea6bcda6edea41e362d08e016f06))
- Allow interrupted conversations to reuse attachments ([cafd54d](https://github.com/sailry/sailry-harness/commit/cafd54dfde3421ac0374d78ac77df2779174be3f))
- Prepare Sailry 0.1.4 ([45b1702](https://github.com/sailry/sailry-harness/commit/45b17024543a2caafba8651cab950f79fbd6df81))

[Full changelog](https://github.com/sailry/sailry-harness/compare/v0.1.3...v0.1.4)

## [0.1.3](https://github.com/sailry/sailry-harness/releases/tag/v0.1.3) — 2026-11-04

- Release browser resources when closing sidebar ([96b975d](https://github.com/sailry/sailry-harness/commit/96b975dcc6ef77441f97228c26f4fe6f7f70684f))
- Publish recent conversation history before statistics ([65fe5b4](https://github.com/sailry/sailry-harness/commit/65fe5b45f6ac4305af90ae8c6e29961556a197b3))
- Report controller presence from active subscriptions ([07d7b40](https://github.com/sailry/sailry-harness/commit/07d7b4076d29d55ede10ca236e8de95e17c70f9a))
- Keep steering responsive and merge compatible followups ([7a7e0bf](https://github.com/sailry/sailry-harness/commit/7a7e0bf805cb37e1b6c72fc65ce6fddfdbd779e8))
- Decide Link peer compatibility by protocol number ([e306c3b](https://github.com/sailry/sailry-harness/commit/e306c3bfa1e5826783d80fee3b3090e4096cbaaf))
- Time run startup stages and connect MCP servers concurrently ([2045f7a](https://github.com/sailry/sailry-harness/commit/2045f7a4bdf53de032b7f2f7f172998021706ebb))
- Measure model latency as time to first token ([6a03774](https://github.com/sailry/sailry-harness/commit/6a037747452fbeeae5b2b975f28b1a8eea2b77a7))
- Update statistics plugin minimum version ([98d452f](https://github.com/sailry/sailry-harness/commit/98d452fa0cd2d2a8f62c7e9e437c76e4f10c4e30))
- Return edited regions and leaner tool results to the model ([4a866c7](https://github.com/sailry/sailry-harness/commit/4a866c7c708b6144da33d05da458cb020c868e4b))
- Update plugins for files 0.1.22 ([e1c4d1c](https://github.com/sailry/sailry-harness/commit/e1c4d1cc4f6a78d52d330f86337b88f3c8c19399))
- Qualify guidance commands in request persistence ([651a534](https://github.com/sailry/sailry-harness/commit/651a534e66a2efe9824a7b67a4d9db71aa9d5b4f))
- Cut code index per-query reconcile overhead without skipping validation ([efdd8ad](https://github.com/sailry/sailry-harness/commit/efdd8adc229c5d5bcc452cadc827338cc069339a))
- Fix guidance merge and stop edge cases from review ([42ef95f](https://github.com/sailry/sailry-harness/commit/42ef95f66f64dbcbf04d59929ea80022999e81b4))
- Fix foreground delegation, guidance and latency review findings ([5cf7884](https://github.com/sailry/sailry-harness/commit/5cf78840d48b2e09883e9e03944a14d97befc8ba))
- Fix remaining guidance, latency, web and host update review findings ([90a1d4a](https://github.com/sailry/sailry-harness/commit/90a1d4a82689a7f2a862327b3290fba2d6c67c4e))
- Compare recovered attempt snapshot against the recorded attempt ([b881167](https://github.com/sailry/sailry-harness/commit/b8811677299c72130a02e9266d2bed3aef3fa56f))
- Keep explicitly stopped input as the stopped turn instead of requeueing it ([1d7b58d](https://github.com/sailry/sailry-harness/commit/1d7b58d514c6fbd27e30b5606e77805f11113b90))
- Align node runtime tests with bounded output, summary and statistics contracts ([c3be636](https://github.com/sailry/sailry-harness/commit/c3be6364689613722ee107a19dafb3dfdf06f028))
- Show user-stopped tool rows in their normal style ([9cc9ea0](https://github.com/sailry/sailry-harness/commit/9cc9ea0fa57ea05f68dfd0975af137f23cc8d70e))
- Make running input a single send action without immediate guidance ([cc623d6](https://github.com/sailry/sailry-harness/commit/cc623d6190fd4795b2d2f49c48f84a2cb252effb))
- Show turns in execution order and keep stopped input in place ([7ff3b0f](https://github.com/sailry/sailry-harness/commit/7ff3b0fdaa99d3e0300bb2b903d0677ece4a8ce8))
- Move long foreground commands to the background when guidance is pending ([6b24626](https://github.com/sailry/sailry-harness/commit/6b2462618730e13714a4fc3b3a78eddc65cd6950))
- Show live output and hold completion for promoted commands ([a4e825a](https://github.com/sailry/sailry-harness/commit/a4e825a482460d1e6dd6441539739104a7a540c6))
- Expect stopped input in history rather than a projected copy ([f101e27](https://github.com/sailry/sailry-harness/commit/f101e276b6ba9c3446644938c160eed7304143c4))
- Consolidate protocol and content behavior matrices ([1661545](https://github.com/sailry/sailry-harness/commit/16615459cf91440bc7ad16bd80431062a4e306ca))
- Consolidate Client and Flutter behavior scenarios ([b3d4e48](https://github.com/sailry/sailry-harness/commit/b3d4e4863d02e5a855e87e9a4c07785fb458c5be))
- Consolidate Desktop behavior scenarios ([f8eed73](https://github.com/sailry/sailry-harness/commit/f8eed730050a6fcb2f7b9a66652b4edf03c7038a))
- Bound guidance admission stack on Tokio workers ([e86db0e](https://github.com/sailry/sailry-harness/commit/e86db0e84d467be89cbbcb4ae7d93fa91cc32014))
- Consolidate Node pure behavior matrices ([fabf390](https://github.com/sailry/sailry-harness/commit/fabf3903daac98747e113cab756878aea5b5b0c9))
- Consolidate Store behavior scenarios ([419e9d9](https://github.com/sailry/sailry-harness/commit/419e9d907ce20696994eb58595940c4996f876cd))
- Consolidate Link relay rollback scenarios ([76c3882](https://github.com/sailry/sailry-harness/commit/76c3882d8c09334a1291a6cbf7ad13cdfe4c9d2f))
- Consolidate Agent integration behavior scenarios ([eae0ef3](https://github.com/sailry/sailry-harness/commit/eae0ef313c4d0f410eb39d7aa0dfea8b73d70692))
- Check model progress before the installation registry exists ([a33f30b](https://github.com/sailry/sailry-harness/commit/a33f30b10bafa4033486d6d3902c1f8052ac24d6))
- Label consolidated scenario cases and check media revision steps ([d32d15e](https://github.com/sailry/sailry-harness/commit/d32d15e245c7345be6037fc8166d4d30328b07d2))
- Restore Tab to queue input after the current turn ([30b8162](https://github.com/sailry/sailry-harness/commit/30b8162fab76484c3e2ae1391b72f209b2daf211))
- Update plugins for code context revision conflicts ([065d98b](https://github.com/sailry/sailry-harness/commit/065d98bac9981238c58a93684f0197ea0846f254))
- Mark joining queue input with the loader and keep background notices in app ([c89ef14](https://github.com/sailry/sailry-harness/commit/c89ef14288b447cd2f506d9c07d0dc2e4569018d))
- Show session title as an ordinary tool row and label TTFT directly ([259c444](https://github.com/sailry/sailry-harness/commit/259c44472316d55be2bb4569f7bbe16b2f6a3403))
- Refresh matched code index files before returning search results ([947a586](https://github.com/sailry/sailry-harness/commit/947a5868fcb595ea0c81003f9b51133cc9a0bf44))
- Drop the package column from the composer command menu ([27f4e2f](https://github.com/sailry/sailry-harness/commit/27f4e2f59955cba382f31089191a2dcbb7e9d68e))
- Add a session order setting for created or updated time ([202c7ee](https://github.com/sailry/sailry-harness/commit/202c7ee29a68376ea45797d7066faaf4342ac5f7))
- Dim sidebar session ages below their titles ([0c96944](https://github.com/sailry/sailry-harness/commit/0c969448455f802c23d6a1e02c361a2b2b09029e))
- Prepare v0.1.3 release versions and plugin catalog ([d676a4f](https://github.com/sailry/sailry-harness/commit/d676a4fdf5d194df47e97442b5d647443f55f6d1))
- Watch only delegated sessions waiting on approval ([ce67155](https://github.com/sailry/sailry-harness/commit/ce67155b802754c7c58ed06cca26383f6f70b969))
- Resolve strict Rust lint findings for release ([5cd7db8](https://github.com/sailry/sailry-harness/commit/5cd7db8bd0c17b933f4f6fe7d8e2ab384af09ad9))
- Keep Host and queue presentation lint clean ([6433b9c](https://github.com/sailry/sailry-harness/commit/6433b9cb0c2fdba8547bbeda022044c78b9bc5c9))
- Group queue row presentation options ([3f2654a](https://github.com/sailry/sailry-harness/commit/3f2654adcb1d7e2cce53703e6b67c6f457d4db39))
- Remove redundant copies in document fixture cases ([7355b06](https://github.com/sailry/sailry-harness/commit/7355b0665fc864b4ba77ed0e5c95bdf068a83883))
- Align release fixtures with current behavior ([a0647d3](https://github.com/sailry/sailry-harness/commit/a0647d338eaf283713da2fa122c489a571a9d7d8))

[Full changelog](https://github.com/sailry/sailry-harness/compare/v0.1.2...v0.1.3)

## [0.1.2](https://github.com/sailry/sailry-harness/releases/tag/v0.1.2) — 2026-11-03

- Fix image alignment and HTTP browsing for 0.1.2 ([134cae2](https://github.com/sailry/sailry-harness/commit/134cae25a82a64650ca3220c8a19792eed512c88))

[Full changelog](https://github.com/sailry/sailry-harness/compare/v0.1.1...v0.1.2)

## [0.1.1](https://github.com/sailry/sailry-harness/releases/tag/v0.1.1) — 2026-11-03

Upgrade Desktop, Mobile and Host together. Terminal input uses a new batch format
and is not compatible with version 0.1.0.

- Batch terminal input across local and remote controllers and limit pointer backlogs
- Restore notification history without replaying old alerts
- Use Enter to guide an active task and Tab to queue input
- Keep original tool history without separate summary requests for older tool calls
- Show recent session activity and the latest lines of command output
- Use fixed Mobile download filenames and recover Desktop packages after symbol upload failures

## [0.1.0](https://github.com/sailry/sailry-harness/releases/tag/v0.1.0) — 2026-11-02

- Update statistics to 0.1.24 with first-step bars, speed fallback and grouped tool names ([7128834](https://github.com/sailry/sailry-harness/commit/71288348498a3cc298fada59418f3e8088a27261))
- Update files to 0.1.18 without the written result notice ([fd4ae2d](https://github.com/sailry/sailry-harness/commit/fd4ae2d49e37af5cacd39744534a656bdd62b95d))
- Reselect tool details when a hidden conversation pane is shown again ([9a92c0d](https://github.com/sailry/sailry-harness/commit/9a92c0dbd2ce2d1797ce18069d539ecdddc8a2ef))
- Show file writes and edits as line-numbered checkpoint diffs ([adc14db](https://github.com/sailry/sailry-harness/commit/adc14db6c777a18acbb7433776446348e3c5246b))
- Show background results that start automatic turns ([1988263](https://github.com/sailry/sailry-harness/commit/1988263319856b7b6856f7e56b9cf5ae154fa300))
- Tidy background command output and show elapsed time ([e88e0a8](https://github.com/sailry/sailry-harness/commit/e88e0a82d9c4e49afeb7619a968e5fd2694e719b))
- Skip conflict toasts for automatic session read acknowledgements ([335c0c9](https://github.com/sailry/sailry-harness/commit/335c0c9be9b7c04af77477c0ff0b4a3a7dbcb11e))
- Fix visible history search and current Mobile provider contracts ([725fd04](https://github.com/sailry/sailry-harness/commit/725fd04996112d4b7cc3a2c77dd53d2a59e2211c))
- Update delegation to 0.1.29 for the subagent delete icon ([8ab3501](https://github.com/sailry/sailry-harness/commit/8ab3501ca23426f9ea98061c1bacb155c819aa73))
- Stabilize terminal exit and registered worktree fixtures ([0a68667](https://github.com/sailry/sailry-harness/commit/0a68667a059fb14bf034294f5fce7d382ed18f4f))
- Speed up the conversation activity popover and fix header popover focus ([3e3ad9c](https://github.com/sailry/sailry-harness/commit/3e3ad9c59b2df43101915d1ee3f69d51281e77fb))
- Keep conversations live through visibility changes and lazy turn recovery ([fb715bf](https://github.com/sailry/sailry-harness/commit/fb715bfb783856caae11f77b16ce10a17903ba04))
- Render visuals and HTML in the document editor ([cf950f0](https://github.com/sailry/sailry-harness/commit/cf950f05aa6c25da2e80e5185177239af8de56e5))
- Add Markdown formatting toolbar, link editing and responsive files toolbar ([9b0cbd7](https://github.com/sailry/sailry-harness/commit/9b0cbd7356291a5ab65fa2817448e940b5fa6afb))
- Reuse session statistics for queue commands and report missing search scopes neutrally ([44632bf](https://github.com/sailry/sailry-harness/commit/44632bfb2f4327395c2ca08283626753a0f64216))
- Unify editor formatting and reuse document visuals ([889c75a](https://github.com/sailry/sailry-harness/commit/889c75a28fe040fff901307d29676bc5394824eb))
- Bound conversation reads and defer derived presentation work ([53681be](https://github.com/sailry/sailry-harness/commit/53681bedbf6e4daf9305373c0e5a7f6ac6261778))
- Align Claude OAuth requests and refresh handling with OMP ([8e4b338](https://github.com/sailry/sailry-harness/commit/8e4b33852dcec53ee0cb33058d6edf7fab804ec4))
- Pin GDK to the Sailry fork with tested provider fixes ([bb6fe98](https://github.com/sailry/sailry-harness/commit/bb6fe98dc1415f12eebfbf64882fc07db788b09d))
- Keep request rejections visible without reporting private details ([b9e9b32](https://github.com/sailry/sailry-harness/commit/b9e9b32927a979a33f2e4e97f1602af6af9cd72d))
- Compare captured execution settings when joining guidance ([8c9e452](https://github.com/sailry/sailry-harness/commit/8c9e452b7003e33baf9075b0fad7cc0bf8e81026))
- Destroy the conversation side panel when it is closed ([e774afd](https://github.com/sailry/sailry-harness/commit/e774afd4618c03915c83d21580534d742bc26a19))
- Report filesystem access failures as partial search results ([cddc964](https://github.com/sailry/sailry-harness/commit/cddc9643b8a207d33d55e10e7bd9045fc5e08d16))
- Classify expected tool and transport failures as warnings ([7799086](https://github.com/sailry/sailry-harness/commit/7799086a5f8be9f8a6a74ed7ecab4122b9f5c49d))
- Preserve and upload symbols for local Desktop distribution builds ([b26b414](https://github.com/sailry/sailry-harness/commit/b26b414e80c6fbb75b1ca0d304f002b998ccc5dd))
- Scope code search issues and rank exact definitions first ([efe8f47](https://github.com/sailry/sailry-harness/commit/efe8f47ce957ede7ce5e4714b3211e5f3e5ad00f))
- Update plugins for code 0.1.11 ([8bd0efe](https://github.com/sailry/sailry-harness/commit/8bd0efe9b4dbafd43cb0a543ad70f746d157a551))
- Defer guidance intent and coalesce session statistics reads ([87b8b8a](https://github.com/sailry/sailry-harness/commit/87b8b8a5158d174cdea4ae855196416ef9fd7adf))
- Adopt upstream Responses reasoning with provider-scoped replay ([42a8360](https://github.com/sailry/sailry-harness/commit/42a836077bb91443b0f52bf0bb19c8c80edeef8c))
- Add initial plugin tools and the turn message read action ([5a9f28e](https://github.com/sailry/sailry-harness/commit/5a9f28e7239aaf187efa49c0135db62767844ead))
- Update plugins for memory 0.1.15 ([2aa88b4](https://github.com/sailry/sailry-harness/commit/2aa88b4828a8242a99abcb1a99a68223517a1e1e))
- Render background results in the shared user bubble ([349408e](https://github.com/sailry/sailry-harness/commit/349408e314a62a3615de214418c87a4fae08cc19))
- Record review and implementation agent model preferences ([004f9ea](https://github.com/sailry/sailry-harness/commit/004f9eaf20b38cd89dbbcd00506e10f02e73f7cd))
- Keep tool details by expansion state instead of viewport position ([0e4f7bf](https://github.com/sailry/sailry-harness/commit/0e4f7bf39e60de033b8304c47802b6afd7624721))
- Project the saved snapshot diff for every file mutation ([9c40d79](https://github.com/sailry/sailry-harness/commit/9c40d791a468b5f5bae874fab33e3211170d059c))
- Keep the declared preview for notebook edits ([fe07534](https://github.com/sailry/sailry-harness/commit/fe075343026c006bd4b86fb56023bca35ac26cc0))
- Persist plugin turn parts once per conversation ([26e99d5](https://github.com/sailry/sailry-harness/commit/26e99d5e02806a5eddade9804f67282b8f1ebceb))
- Update plugins for memory 0.1.16 ([5e20cdd](https://github.com/sailry/sailry-harness/commit/5e20cddcb51af99ddcb354cdc636b24ea44e0b66))
- Fix memory writes, repository reconnects, and context deduplication ([0a4eee7](https://github.com/sailry/sailry-harness/commit/0a4eee75ae257ce802942adfcc9086134cda762f))
- Keep visible conversation details active during terminal focus ([b6ce18b](https://github.com/sailry/sailry-harness/commit/b6ce18b522061a735711f607269166124ea0b039))
- Center the code copy button in its header ([8442603](https://github.com/sailry/sailry-harness/commit/84426036c8ed61c20e018f13a0727a102aa0555f))
- Update commands plugin to omit startup-only details ([52b5e8a](https://github.com/sailry/sailry-harness/commit/52b5e8aae48f3066739d7a87a43455e3a17ed8f2))
- Serve the full Kit icon catalog for plugin icons ([a3d28d1](https://github.com/sailry/sailry-harness/commit/a3d28d171db0b22cfa1d1fefb1a56df767d8594a))
- Show connector account loading and retry states ([e88752c](https://github.com/sailry/sailry-harness/commit/e88752c8895d2c69d9487b22e460a2c47aa93e5f))
- Show focus rings only for keyboard focus ([65d52f4](https://github.com/sailry/sailry-harness/commit/65d52f45d80389e6c9e7076b0784d9576b560e36))
- Fix empty image placeholder, image clicks and math-paragraph inline code ([bc2c28a](https://github.com/sailry/sailry-harness/commit/bc2c28aa7cbe8ce1cf18e17b1d52a673e839063f))
- Preview document images on click only when read-only ([7f6eb75](https://github.com/sailry/sailry-harness/commit/7f6eb754d966226c186e242898637590dfac0cfb))
- Hide agent-only parts from conversation search and clean result snippets ([9e7394b](https://github.com/sailry/sailry-harness/commit/9e7394b2364261b066b94f424b198daa583a24ee))
- Polish file change review, search rows and activity spacing ([61237c0](https://github.com/sailry/sailry-harness/commit/61237c00b89081b10dd7020f23f2b4326f4d4a74))
- Stop recording notifications for terminal exits ([b33d66c](https://github.com/sailry/sailry-harness/commit/b33d66c3f9775cea69d8007c717be7ebbbc31cb3))
- Update plugins for terminal exits, statistics tooltips and memory deletion ([00b4e1a](https://github.com/sailry/sailry-harness/commit/00b4e1aa89db4d12be1961fbe7931e0a92cf0fa7))
- Animate shell sidebar and details panes in both directions ([21a252f](https://github.com/sailry/sailry-harness/commit/21a252fff8a06e967d8b2cc546e078160971a096))
- Skip inaccessible Git subdirectories silently ([d9e1b07](https://github.com/sailry/sailry-harness/commit/d9e1b072b3b8a0ace4679562d2d7d74f77ae1fd0))
- Acknowledge guidance queued with different settings ([c67d01c](https://github.com/sailry/sailry-harness/commit/c67d01c3111f9b345d9fb79a609b431c34d2d2a5))
- Keep conversation image previews enabled ([b347385](https://github.com/sailry/sailry-harness/commit/b347385b2f906e5d690a2cc5d86179f058c497eb))
- Make background command follow-up opt in ([aa780a7](https://github.com/sailry/sailry-harness/commit/aa780a7f2726e53f02ead971c754c2b3cdf1907a))
- Update commands plugin for optional background follow-up ([2c0a341](https://github.com/sailry/sailry-harness/commit/2c0a341041867c5dbee744419b5011eaff4c113b))
- Cover terminal redraws during sidebar resizing ([b60a924](https://github.com/sailry/sailry-harness/commit/b60a924d7c7fd9be8c3c0edb2932b530120f5437))
- Skip inaccessible tracked directories in Git status ([9076e03](https://github.com/sailry/sailry-harness/commit/9076e03032ed2c9601f6596ef566c4d6ad5a0f7d))
- Repair strict lint and current history fixtures ([8b26edf](https://github.com/sailry/sailry-harness/commit/8b26edfb46127a54a1ed6848d76ce9891886392e))
- Pin restored plugin catalog lineage ([5890688](https://github.com/sailry/sailry-harness/commit/589068889bf577687e192f2b2b2374728dc74c91))
- Prepare 0.1.0-alpha.8 ([841b4f4](https://github.com/sailry/sailry-harness/commit/841b4f4c3f654cd927d66a8c90693397810c46d2))
- Match Dart paging fixture to on-demand history ([bc0dd35](https://github.com/sailry/sailry-harness/commit/bc0dd353621d95708fb7dc446e3e41944e4e730f))
- Remove timing races from restore and reminder fixtures ([a11fe9c](https://github.com/sailry/sailry-harness/commit/a11fe9ceea19be189d87711ee13723fa45d6d6cc))
- Remove the synthetic model retry prompt ([1ce14a3](https://github.com/sailry/sailry-harness/commit/1ce14a3e27080fac854e2fe18136c84315630a1d))
- Expose hook timeout test outcomes ([7ad7ec5](https://github.com/sailry/sailry-harness/commit/7ad7ec57e13d9540f029484a3b622de929b4e328))
- Render mobile transcript steps as desktop tool rows ([c7339d3](https://github.com/sailry/sailry-harness/commit/c7339d3e78d256c36f1e284963922889b717d354))
- Add the mobile composer activity strip ([4d2c4fe](https://github.com/sailry/sailry-harness/commit/4d2c4fec112fa1ed76fa013a61d97433d7906c40))
- Redesign the mobile conversation list ([24104e2](https://github.com/sailry/sailry-harness/commit/24104e29a2ad3305b17f120f2b770ef55b2f9e0c))
- Use the singular step label for one step ([718c5d7](https://github.com/sailry/sailry-harness/commit/718c5d7b8a261fa5e5cb88a336522818268ea2f2))
- Handle missing requested tool paths without masking other failures ([75bc9f5](https://github.com/sailry/sailry-harness/commit/75bc9f5b24514141ebd0c816d2212334e4ffe58d))
- Await derived usage in mobile contract fixtures ([a6ca46b](https://github.com/sailry/sailry-harness/commit/a6ca46b83ca105ada2f9b57adb9d76547fed1db4))
- Open mobile conversations without stalling the route transition ([7c3c796](https://github.com/sailry/sailry-harness/commit/7c3c796cecd918db00c73a4281069dd26c05231e))
- Align product versions with the Node status capability ([20b423a](https://github.com/sailry/sailry-harness/commit/20b423add425f44c338be0a02aef7de752c2be5c))
- Remove roles and memory settings from mobile ([3717ec9](https://github.com/sailry/sailry-harness/commit/3717ec926d7d60a0f0ba88e2ce0f01d0b7160a45))
- Add Node-owned status protocol and Client feed ([fb711a0](https://github.com/sailry/sailry-harness/commit/fb711a053e11cec422387f6500a49c6bb2086bbc))
- Compute scoped plugin status on the execution Node ([1556017](https://github.com/sailry/sailry-harness/commit/15560178ff54059dbe6b3ab9a20373179203675b))
- Pin Git and Goals packages with Node-owned status ([7bdd23f](https://github.com/sailry/sailry-harness/commit/7bdd23f6c3fbb4f8c31ba4b0961718d870f15989))
- Render Node status in Desktop contributions ([26e4371](https://github.com/sailry/sailry-harness/commit/26e4371265fa20e193c589a73286a7c2d1f6c0a7))
- Preserve status intents and uncertain action recovery ([ef6cdbb](https://github.com/sailry/sailry-harness/commit/ef6cdbbb9eb168809a83d82bbdf20486671eefb2))
- Show Node-owned status in the Mobile controller ([ea6a09c](https://github.com/sailry/sailry-harness/commit/ea6a09cccd21751b8abed451b66fcf16580a13fe))
- Retain uncertain status retries and refresh moved scopes ([76a8235](https://github.com/sailry/sailry-harness/commit/76a82356b1e57166ae3c11d9f8ef1874b011b216))
- Show an optional scope label in the mobile project bar ([8b35210](https://github.com/sailry/sailry-harness/commit/8b352105431208b99626a64bec6e34fa7e9a63e7))
- Redesign the mobile usage page around the desktop statistics data ([0f80c6f](https://github.com/sailry/sailry-harness/commit/0f80c6faaa9ad31928582d71ebcf85fd4dfc2b27))
- Drop status retries when their captured contribution disappears ([b5283bd](https://github.com/sailry/sailry-harness/commit/b5283bd02835d55947585bfc62cd0434f867a7a4))
- Brace the status availability guard ([356be2e](https://github.com/sailry/sailry-harness/commit/356be2e8d5c5cb47113cce8043f3c1b58aa4660b))
- Recover status subscriptions after watcher failure ([ea8b395](https://github.com/sailry/sailry-harness/commit/ea8b395d9b3ddb1aa96c42e69b52b82a978cdd38))
- Preserve status read cancellation through command logging ([c906023](https://github.com/sailry/sailry-harness/commit/c906023e4d5c83a21f18e026cb5b74db8eb86c19))
- Use the builtin test attribute for status helpers ([ad2037a](https://github.com/sailry/sailry-harness/commit/ad2037ab5a7f6e7ead8165aded4eb562a9f1bbb4))
- Add mobile host metric history and formatting ([9695cc9](https://github.com/sailry/sailry-harness/commit/9695cc985d9a81b389d127dd00e82207f1516652))
- Redesign the mobile hosts page around host cards and charts ([79f586f](https://github.com/sailry/sailry-harness/commit/79f586f70d162b5e8e0073e94ae9db194efed683))
- Add mobile Git and file presentation helpers ([27ee961](https://github.com/sailry/sailry-harness/commit/27ee961aeb7c2bf8546643ae2e543680e882fde6))
- Redesign the mobile resources pages ([b374df0](https://github.com/sailry/sailry-harness/commit/b374df036bbf4573bc2ed9a8020df72ce82f21d4))
- Load network presets from GitHub and probe relay latency ([c91fdb3](https://github.com/sailry/sailry-harness/commit/c91fdb3e922dc5ea69960b685405d77dd3b8bebb))
- Load pairing relay choices from the Node catalog ([aa5c4f8](https://github.com/sailry/sailry-harness/commit/aa5c4f86f7d12652b82c2d77bfc1413bda6bf178))
- Use controller identity in wrong-target discovery test ([488e330](https://github.com/sailry/sailry-harness/commit/488e33078c1d6c791a38b84c611d02518e2c3447))
- Localize network presets for the Desktop Chinese locale ([106ac49](https://github.com/sailry/sailry-harness/commit/106ac492ca6fd433ff64126287592781623b311f))
- Share the cancellation fixture client through Arc ([4687a46](https://github.com/sailry/sailry-harness/commit/4687a464d54ba0a3f13ad85b4b9b72ef2d1ffec2))
- Initialize ring in standalone network test fixtures ([561b34b](https://github.com/sailry/sailry-harness/commit/561b34b0fa935bb9ed7cfb214eea5af87207b0f6))
- Name the default relay as Public network ([255328c](https://github.com/sailry/sailry-harness/commit/255328c341bd51616e0e3c0da867fc0c3574ad82))
- Reconnect reads after paired route refreshes ([c52c5db](https://github.com/sailry/sailry-harness/commit/c52c5dbbfd21c3d3af90ff12400c657ffaf11025))
- Allow Mobile to forget saved hosts offline ([5f1b0ff](https://github.com/sailry/sailry-harness/commit/5f1b0ff2cc32a7064872b9838d302c5bfca9a084))
- Serialize Mobile pairing and host removal ([256b152](https://github.com/sailry/sailry-harness/commit/256b1525596a46d8956ba4dcc6cc6a4d27995c4b))
- Regenerate Mobile host removal bindings ([7fa14ad](https://github.com/sailry/sailry-harness/commit/7fa14ad8f7b4e6115dc75c766cb7c0aacda1e9cd))
- Fill the pinned host tab header to its declared extent ([6f4dc52](https://github.com/sailry/sailry-harness/commit/6f4dc52acc30aa8a5e0e3296bfa188bfa58e84ff))
- Restart stopped Mobile watches on host selection ([fa21d3e](https://github.com/sailry/sailry-harness/commit/fa21d3e08e6ed5e655301782f8b25c4eb25c1ed3))
- Tidy mobile tool details, Git headers, terminal and file viewer ([798a47d](https://github.com/sailry/sailry-harness/commit/798a47d1969596a3237f63e5bdf80ab339ef68bd))
- Remove unused mobile command status copy ([89e605b](https://github.com/sailry/sailry-harness/commit/89e605ba78a9ed78e360d8fd9ab760658d8b657d))
- Keep forgotten-host assertion independent of peer debugging ([1a43eab](https://github.com/sailry/sailry-harness/commit/1a43eab5cfb42392746ee16ef8dfb2f917aa43df))
- Use glass capsules for mobile conversation chips and attachments ([10df47f](https://github.com/sailry/sailry-harness/commit/10df47fc0d719eee2d953a3535ff42cc884e6ac8))
- Reduce mobile task filters to status tabs with counts ([e360a75](https://github.com/sailry/sailry-harness/commit/e360a7512d0559448c134527ea0d839f1bf1b4f2))
- Remove Mobile tool detail disclosure ([cce8f30](https://github.com/sailry/sailry-harness/commit/cce8f30b3bf00092af5a8dae04502bcd22899a95))
- Render connection routes with Kit tags ([b4d1d72](https://github.com/sailry/sailry-harness/commit/b4d1d724e6160adcf037b2c3c7779849d3a79773))
- Check Mobile tool argument content contracts ([ee6a3c3](https://github.com/sailry/sailry-harness/commit/ee6a3c3f7cbda7123e108f4a9b2e135fe6bd7a15))
- Scope mobile tool detail reads to active surfaces ([2714e0f](https://github.com/sailry/sailry-harness/commit/2714e0f173f9d2cf45428575b6240ab0d64759c5))
- Serve runtime catalogs through Sailry website ([0f11588](https://github.com/sailry/sailry-harness/commit/0f11588f2b7fefa6b3f821f262d578a09165276b))
- Deploy website after formal release catalog publication ([fc3b76b](https://github.com/sailry/sailry-harness/commit/fc3b76b11b86b649c5516a19024b5b2b22a7ef43))
- Poll mobile host metrics inside the Node rate window ([6fed736](https://github.com/sailry/sailry-harness/commit/6fed73669fc2611808d6fcd1750f20e9365adfb8))
- Show mobile turn changes only with file changes; flatten approval card ([325f37a](https://github.com/sailry/sailry-harness/commit/325f37a178250c3f9218a06e51b15741b6108cf8))
- Merge mobile stop and send into one composer action ([ffb49b5](https://github.com/sailry/sailry-harness/commit/ffb49b5bb865f389a85acda70b4e52cd37638cb8))
- Add the Desktop chats group to mobile project pickers ([b82c11b](https://github.com/sailry/sailry-harness/commit/b82c11bde832f1315d1a5c38b75f8d8d3ab6189d))
- Rebuild the mobile model picker after the Desktop layout ([d729fcc](https://github.com/sailry/sailry-harness/commit/d729fccd2082699f2c273790a40316046b16d308))
- Use rounded plain tabs for mobile task filters ([df803a8](https://github.com/sailry/sailry-harness/commit/df803a83d286dd4bf99ce2a4c3e7a461cd51c06e))
- Collapse mobile multi-file diffs into rows; swipe to close terminals ([ef59ff0](https://github.com/sailry/sailry-harness/commit/ef59ff01f5d49c59b3623bb7e5efdfc1811ccd0b))
- Drop the settings shortcut from the mobile host sheet ([58ed189](https://github.com/sailry/sailry-harness/commit/58ed1897204af15d7c96d65986ba26c23ebb34af))
- Keep mobile host charts continuous after missed reads ([cef403b](https://github.com/sailry/sailry-harness/commit/cef403b165c6dce3c53de71286afe678ad89f5a6))
- Fade the mobile page header over scrolling content ([da9c44e](https://github.com/sailry/sailry-harness/commit/da9c44e5e4c29760372f825385df8a6317adde62))
- Redesign mobile model provider settings ([19084e5](https://github.com/sailry/sailry-harness/commit/19084e5d964273ecc99156964cfbccc82f92a804))
- Fix mobile task ownership and provider edit recovery ([864d46e](https://github.com/sailry/sailry-harness/commit/864d46ecd01ed4ab0de0416a3833523f9b8db88c))
- Fix mobile and plugin contract CI regressions ([d2c534d](https://github.com/sailry/sailry-harness/commit/d2c534da35b85d728ee688cfacedbf6069674c9d))
- Configure the iOS development signing team ([aaf8fbd](https://github.com/sailry/sailry-harness/commit/aaf8fbd5ffdba2dadb2158c4fc5047048863078e))
- Automate signed Mobile packages and TestFlight uploads ([8c7a481](https://github.com/sailry/sailry-harness/commit/8c7a481d3249a593f2cbb88eb21acd7af0fce8fb))
- Allow checked source commits in Mobile packaging ([8b146a2](https://github.com/sailry/sailry-harness/commit/8b146a207a912aaaece85571f30b2fbbb20b7a3b))
- Wait for recipient completion in guidance test ([098ab77](https://github.com/sailry/sailry-harness/commit/098ab77d5d9a11714734eceda9b72f22d6421d47))
- Publish version releases before independent product packages ([8b1f165](https://github.com/sailry/sailry-harness/commit/8b1f165b4c894d4bd616cb1f2bdace5c0b374e9a))
- Gate packages on product checks and scope release tooling CI ([dbc6df9](https://github.com/sailry/sailry-harness/commit/dbc6df98a6a19d778a41d9cf2f8e3f3259fad0da))
- Recover transient model failures without replaying agent work ([b828317](https://github.com/sailry/sailry-harness/commit/b828317fa272d0bb0a93f414fd2e1072cf5945f4))
- Add team protocol and client catalog projection ([76d276f](https://github.com/sailry/sailry-harness/commit/76d276f1cd16fe028f663d9576425c2cb57eef76))
- Store teams and capture team rosters in Node sessions ([6b2e034](https://github.com/sailry/sailry-harness/commit/6b2e03467a152bb9b93af7a0c8cac9c6cd93e377))
- Name the team save command PutTeam like PutRole ([1e9fdea](https://github.com/sailry/sailry-harness/commit/1e9fdeae3ba610a02c610376e35fc50be00569d7))
- Tie member model lookup to the snapshot lifetime ([7cda07c](https://github.com/sailry/sailry-harness/commit/7cda07c7f0f13f46b4682e2329ed16a4caff3742))
- Select teams and member models in the mobile model sheet ([3dfe76b](https://github.com/sailry/sailry-harness/commit/3dfe76b2ceb3a217098978aaab6121908664bf10))
- Reuse shared test builds and scope integration-only CI ([ed69203](https://github.com/sailry/sailry-harness/commit/ed692038e79560cff61af3b3ecced4acaccc5397))
- Add the core Teams settings page with team and role editors ([37011d7](https://github.com/sailry/sailry-harness/commit/37011d70761472c2464ef6f3f48d9579ba29b348))
- Select teams and member models in the composer model popover ([dbf5dd8](https://github.com/sailry/sailry-harness/commit/dbf5dd80730f4fbfe900204d9da89934aa04717a))
- Return the role presets menu as an element ([cdb7391](https://github.com/sailry/sailry-harness/commit/cdb73917188fda15cc6af01260b5f9a347b5a96e))
- Move delegation and Flagship into the Node core ([4f0df05](https://github.com/sailry/sailry-harness/commit/4f0df05754704579d18c86dfc20d8461fe71a88e))
- Point plugins at the catalog without delegation ([72aae91](https://github.com/sailry/sailry-harness/commit/72aae917fd85ae4c8e829e679dc9d7fea7007ed8))
- Offer Flagship in the mobile mode selector ([8efba6b](https://github.com/sailry/sailry-harness/commit/8efba6b0a138349d92b5c17b8176fc9d1268f3ad))
- List mobile work modes in a sheet so plugin modes fit ([2dd30b6](https://github.com/sailry/sailry-harness/commit/2dd30b6f22e291522afdeed9a43825cab527bb6f))
- Update code-review for Flagship team delegation ([8761c52](https://github.com/sailry/sailry-harness/commit/8761c52eaba91ab419f9e20b9efdb5d1f0c5beb3))
- Fix team concurrency controls and configuration recovery ([946088a](https://github.com/sailry/sailry-harness/commit/946088a6a9b8d097e708101b15c479d5f5ae0e92))
- Put the team list back button in a header ([b4d3298](https://github.com/sailry/sailry-harness/commit/b4d32987294fcec96ad9bc21663b619c2d80267a))
- Auto-save team concurrency with a slider above the tabs ([8f0ed61](https://github.com/sailry/sailry-harness/commit/8f0ed6104ca7570b84d088e411f226869cd3ad3a))
- Give every role and team a visible appearance ([10ede2e](https://github.com/sailry/sailry-harness/commit/10ede2ed2be5e8d7c9a041ca391426bbbd1ede6f))
- Show localized built-in role names in the model popover ([e398e55](https://github.com/sailry/sailry-harness/commit/e398e55f3cdf7e4df67b51d343707ff08eb108eb))
- Show mobile context compaction as a plain marker ([bfa93a6](https://github.com/sailry/sailry-harness/commit/bfa93a67bc344f5ed590b4672f18826fc417d045))
- Hide subagent sessions from the mobile list and drop their footer label ([692f799](https://github.com/sailry/sailry-harness/commit/692f799a41ea1d43b4687b7f8fda0c7ea73ebd1c))
- Use the regular size for the team and role create buttons ([78b675d](https://github.com/sailry/sailry-harness/commit/78b675d8b58a3d4e3a7d793fcbaf82fb5f7b6f0f))
- Put team selection in the mobile model sheet ([21580d1](https://github.com/sailry/sailry-harness/commit/21580d13c7abc1fcd3d59c5a5e68f2208ff099e8))
- Remove the unused mobile subagent footer label ([fd9380a](https://github.com/sailry/sailry-harness/commit/fd9380aa00430a9247343cbfc81c7b8de529622c))
- Fill identity avatars with their color and make the team icon a clear picker ([184528a](https://github.com/sailry/sailry-harness/commit/184528a0fbc8ee0b4ed2293bd8ebbd2ebceac7a5))
- Left-align the team list back button and line up its rows ([9ee3722](https://github.com/sailry/sailry-harness/commit/9ee37220147a04c494b90518e88f7f69d31df2c4))
- Enlarge team member avatars and align the team dialog close button ([d031156](https://github.com/sailry/sailry-harness/commit/d03115639c10de76230616f81e6264baed28f3a2))
- Show raw reasoning efforts on mobile and let models add or remove them ([494f3e7](https://github.com/sailry/sailry-harness/commit/494f3e7440532e1bbcd64006580e95abc6b4cfb5))
- Keep the lead's model features for members whose model supports them ([ddd9d44](https://github.com/sailry/sailry-harness/commit/ddd9d4485ea6798ee6a71c60098d60fcce7d922d))
- Use a thin ring for the selected member avatar ([717eccd](https://github.com/sailry/sailry-harness/commit/717eccddff8263b91bc5c60a2f775f9b9f23a8e8))
- Keep the team icon color on hover, outline Add role and drop its search ([91b14c3](https://github.com/sailry/sailry-harness/commit/91b14c33988253fcc3d31594f39dbc1ca4125e52))
- Show the connection route as plain text ([0a57a77](https://github.com/sailry/sailry-harness/commit/0a57a779d8650c5a0c17aa0b02ca1bc8a8b1fa36))
- Size team row avatars like role rows ([badf532](https://github.com/sailry/sailry-harness/commit/badf53220bea6386493d9a60820ef79d5be580e2))
- Fade unselected member avatars instead of ringing the selected one ([28707f7](https://github.com/sailry/sailry-harness/commit/28707f7cda8588be7f1be2e93fcb99a9175809c4))
- Drop the back header from the model popover team list ([335d022](https://github.com/sailry/sailry-harness/commit/335d022b5bb341c8916093793c63a5e243979e8b))
- Show only the team icon in the model popover team chooser ([9dc8937](https://github.com/sailry/sailry-harness/commit/9dc8937ee86a6eaac4ed1d57cb5e328923e50fbf))
- Update plugins for web-search 0.1.13 ([cab9e9b](https://github.com/sailry/sailry-harness/commit/cab9e9b0f17c260c9ddce49910a5ba1c574a68e4))
- Update plugins for web-search 0.1.14 ([1ed3554](https://github.com/sailry/sailry-harness/commit/1ed355465d9dcc43ecbbe4223f4c385a6aac06c3))
- Put the team chooser at the start and members at the end of the popover row ([55b6290](https://github.com/sailry/sailry-harness/commit/55b6290a02a731a95a911a9b30348e8562915424))
- Draw team and role identities as provider-sized tiles ([4d6609b](https://github.com/sailry/sailry-harness/commit/4d6609bd7329cb1e356a4ff45d0fc884890de7bc))
- Tint team and role identities with a translucent fill ([0c6d554](https://github.com/sailry/sailry-harness/commit/0c6d554506c423b12a5ce7c43fac7a3257686a50))
- Right-align popover members inside their scroll area ([082ba02](https://github.com/sailry/sailry-harness/commit/082ba0262f78227604a6db9ce68367103b8d1404))
- Show team member avatars side by side instead of stacked ([cda3ce9](https://github.com/sailry/sailry-harness/commit/cda3ce9bdd6dd0d7a27e2dfa129475345cb74145))
- Give the team lead a member-style header ([6ca2e55](https://github.com/sailry/sailry-harness/commit/6ca2e55cb494c524d76b7b1273c26e6a47232d37))
- Fix terminal environment, ownership recovery and direct closure ([1840d4a](https://github.com/sailry/sailry-harness/commit/1840d4a0a49dc72763d655eaf78eac0834f16f54))
- Add a shared modal list and use it for connection methods ([d01ab13](https://github.com/sailry/sailry-harness/commit/d01ab13c857e569d65d3cfe399d61423170673c6))
- Rewrite the team dialog as a single form with the shared list ([bfd416f](https://github.com/sailry/sailry-harness/commit/bfd416f250afc9f31285dfe201b76488320f04e5))
- Show provider models in the shared modal list ([2663006](https://github.com/sailry/sailry-harness/commit/2663006accb0d6a5494c2cb1ca1df685c1078727))
- Use the shared modal list for connector accounts and types ([ae0031c](https://github.com/sailry/sailry-harness/commit/ae0031c9a78405642c38429b83aed61088aaad8a))
- Use the shared modal list for backup records and archives ([ce9f18a](https://github.com/sailry/sailry-harness/commit/ce9f18a4f274417ad342e041d1730624e5630920))
- Use the shared modal list for skill install candidates ([8c5082d](https://github.com/sailry/sailry-harness/commit/8c5082d664152029de3b678f9265b68ae8c0be28))
- Use the shared modal list for project session records ([64495d0](https://github.com/sailry/sailry-harness/commit/64495d0db71e42109f3cf639baf32a93cb33aa39))
- Use the shared modal list for CLI launch profiles ([72ae5ac](https://github.com/sailry/sailry-harness/commit/72ae5ace2eabd29011ef11e383192d742d8ecdd8))
- Use the shared modal list for the worktree manager ([d5d6909](https://github.com/sailry/sailry-harness/commit/d5d6909bdbfc9b90061d2c58c714b3bae042091c))
- Use the shared modal list for host project sharing ([3fd8ef3](https://github.com/sailry/sailry-harness/commit/3fd8ef34d2faab181711da15febe2a232f97dd4d))
- Let modal list rows show details without a disclosure ([5c94c6c](https://github.com/sailry/sailry-harness/commit/5c94c6c4992944e0a1e56026cb9713314ecbbcce))
- Use the shared modal list for plugin updates ([d61cafd](https://github.com/sailry/sailry-harness/commit/d61cafd1963794ccae3f97a10fd6aca182dae983))
- Fix plugin form modal height and scrolling ([657ae27](https://github.com/sailry/sailry-harness/commit/657ae27989f2954d220a0ae8d79846c063a1a2fc))
- Unify model and team sessions for controllers and plugins ([8b13e13](https://github.com/sailry/sailry-harness/commit/8b13e1392b0f1a3dcd2aa8dba44fcf8a0eb46618))
- Update scheduled tasks to shared session execution ([8f87467](https://github.com/sailry/sailry-harness/commit/8f87467f6809b1dda370f43f8bf1623a025a2263))
- Fix team selectors and mobile mode controls ([f4ac27a](https://github.com/sailry/sailry-harness/commit/f4ac27a5d95d573729be67695bef4aca9330954b))
- Complete mobile team and conversation location controls ([df9f1ef](https://github.com/sailry/sailry-harness/commit/df9f1ef6c12db78b1871cb3fc6fb797f01f27de1))
- Soften default dark overlay borders ([1f19e9c](https://github.com/sailry/sailry-harness/commit/1f19e9cc9e401979d937722ae91071ad8b2049ba))
- Fix mobile subtask controls and row presentation ([4c41146](https://github.com/sailry/sailry-harness/commit/4c4114611f025fa46a41b31042a8863ff973170d))
- Fix session role captures and controller review findings ([ef61b57](https://github.com/sailry/sailry-harness/commit/ef61b57d88c8e2486959c8dfd7375b0a53918195))
- Update validated plugin packages for stable release ([f914f56](https://github.com/sailry/sailry-harness/commit/f914f569471eef1d16f3488022d2b83e5cf92140))
- Release Sailry 0.1.0 ([17c73d1](https://github.com/sailry/sailry-harness/commit/17c73d1f4b4036b0b9e5f426773aa75ae96bf334))
- Wait for completion notices in Mobile activity contract ([715bb41](https://github.com/sailry/sailry-harness/commit/715bb41a02ce324aff5934f6a842f5dc80beaf70))
- Refresh release actions and explicitly install pinned Rust ([307c7cc](https://github.com/sailry/sailry-harness/commit/307c7ccc6287c9015cf3787cc9fb86c87bc0af19))

[Full changelog](https://github.com/sailry/sailry-harness/compare/v0.1.0-alpha.6...v0.1.0)

## [0.1.0-alpha.3](https://github.com/sailry/sailry-harness/releases/tag/v0.1.0-alpha.3)

### Highlights

- Use native Turso storage with concurrent reads and short, conflict-aware
  transactions. Captured file-tool results can be persisted again without
  repeating the file operation.
- Refresh file views after checkpoint restores and release Node network
  resources on shutdown so the same endpoint can restart.
- Improve provider retry and WebSocket recovery, preserve uncertain outcomes,
  and retain useful provider error details.
- Keep plugin settings pages mounted, add Git initialization to the repository
  sidebar, and make delegated-role editors scroll completely.
- Clarify tool output and source-code headers, improve folding, and remove the
  extra partial-results footer from file changes.
- Keep structured Plan tools bundled and offer the Activity Board as a separate
  optional plugin.
- Show consistent session throughput and request latency in Statistics, with
  All selections and visible filter state. Statistics cover Sailry sessions.

### Downloads

- macOS Desktop: Apple silicon and Intel DMG installers and ZIP archives
- Sailry Host: macOS and Linux archives for arm64 and x86_64, with an installer
  and SHA-256 checksums

Storage uses new native Turso files. Existing SQLite databases are retained and
are not imported automatically.

This is an ordinary GitHub Release. Its alpha version remains in the experience
update channel.

## [0.1.0-alpha.1](https://github.com/sailry/sailry-harness/releases/tag/v0.1.0-alpha.1)

The first Sailry Harness alpha brings AI conversations and development tools into
a native workspace. Features and plugin APIs may change during alpha development.

### Highlights

- A macOS workspace with projects, conversations, files, diffs and terminals
- Local execution inside Desktop and persistent tasks on your own Sailry Host
- Plan review, guidance during execution, and delegated agents with configurable roles
- Plugins for code, research, documents, SSH and databases, with an extensible SDK
- Multiple model providers, compatible endpoints, and ChatGPT and Claude sign-in
- Document previews, conversation exports, themes, and optional speech, OCR and embedding models
- Ad-hoc macOS downloads first, followed by independent formal signing and notarization, plus Host packages for macOS and Linux

### Fixed

- Link XZ support statically so macOS packages do not depend on a developer's Homebrew libraries
- Keep background inference workers compatible with Linux systems using glibc 2.28
- Retry interrupted Apple ticket validation and recover verified successful builds during publication

### Changed

- Discover signed Desktop updates from exact-version Release catalogs and require matching Desktop and Host versions, with profile-preserving Host updates
- Reduce repeated Node and package setup in integration tests while preserving real service coverage
- Share dependency sources and compiler caches across validation and release builds within the repository cache budget

### Downloads

- Desktop: macOS 13 or later, Apple silicon and Intel
- Host: macOS and Linux, ARM64 and x64
