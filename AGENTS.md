# Sailry Harness

- Go commands: `unset GOROOT && export GOTOOLCHAIN=go1.27.3 CGO_ENABLED=0`. Automated downstream-import, internal package DAG, desktop UI token, and `ui.Tester` rules live in `internal/archcheck/rules_test.go`; shared i18n catalog rules live in `internal/desktop/i18n/i18n_test.go` (run `go generate ./internal/desktop/i18n` after editing `internal/desktop/i18n/keys.txt` or `locales/`).
- Stay strictly within the requested scope; historical plans do not authorize restoring removed UI. Preserve unrelated edits, profiles, and repositories.
- In a Git repository, make a separate commit for each work item as soon as it is complete. Include only that item's changes. Do not push or publish unless the user explicitly requests it.
- If you use a separate worktree or an isolated branch, ask the user at the end whether to merge the changes into the branch that was checked out before work began. Do not merge without the user's explicit approval.
- Preserve accepted shell layout and interactions: do not bold desktop UI chrome, do not use middot (`·`) dividers in new UI rows, do not put item counts in tab labels, and keep copy short (outcomes via toasts; failed saves retain drafts).
- Give every GUI subscription, callback, timer, decoded image, editor buffer, and native handle an owner and release it on close or scope change.
- Use deterministic fixtures and scripted models for routine checks; cross-compilation does not establish another OS's or mobile device's behavior.
- Source, comments, logs, diagnostics, and public docs are English; user reports are Chinese.

## Desktop design

- Reuse shared controls at their default size. Use `sm`, `SizeSmall` or `Small: true` only when explicitly requested.
- Use `kit.RowFont` (14 DIP) for group headings, including Settings, and as the minimum for ordinary text, descriptions, errors and status labels. Use `kit.BadgeFont` (12 DIP) for tags, badges, sidebar session ages and Git line counts. Use `SecondaryInk()` for session ages.
- Render a label's count separately with `kit.Tag`. Preserve the full accessible label and count. Keep counts out of tab titles. Right-align Git additions and deletions, omitting empty columns.
- Use theme tokens. Use the theme accent for the selected feature and sidebar menu, with a light tint behind it. Keep hover, tabs and toolbar controls neutral. Reserve brand color for accents such as links, subtle chat highlights (6% tint) and the queue background. Use the shared green success token for positive states.
- Align panel header heights and vertical centers. Use subtle borders and inset dividers. Apply the panel gutter once so headers, rows and divider ends align. Use a rounded background for the Git commit input.
- Give each split pane its own rounded card and gutter. Share one right sidebar. Place its tabs, overflow menu and add button in the shell header above the sidebar, with the toggle at the far right. Use shell tabs for files, SSH and databases.
- Keep tab titles on the left and status on the right. Let the close control replace the status on hover or keyboard focus without moving the title or neighboring tabs.
- Reuse single-line sidebar rows and `kit.SidebarTree` for expanded groups. Align the left guide with the parent icon, put status dots on the right and lead Show more/less with a chevron. Leave at least 1 DIP between row backgrounds, including parent and child rows. The shared gap is 2 DIP.
- In the context header, put the large project icon to the left of a stacked title and description. Avoid repeating the project icon. Keep session scroll positions stable when switching tabs.
