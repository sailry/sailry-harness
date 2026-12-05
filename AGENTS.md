# Sailry Harness

- Go commands: `unset GOROOT && export GOTOOLCHAIN=go1.27.3 CGO_ENABLED=0`. Automated downstream-import, internal package DAG, desktop UI token, and `ui.Tester` rules live in `internal/archcheck/rules_test.go`; shared i18n catalog rules live in `internal/desktop/i18n/i18n_test.go` (run `go generate ./internal/desktop/i18n` after editing `internal/desktop/i18n/keys.txt` or `locales/`).
- Stay strictly within the requested scope; historical plans do not authorize restoring removed UI. Preserve unrelated edits, profiles, and repositories; commit or push only when asked.
- Preserve accepted shell layout and interactions: do not bold desktop UI chrome, do not use middot (`·`) dividers in new UI rows, do not put item counts in tab labels, and keep copy short (outcomes via toasts; failed saves retain drafts).
- Give every GUI subscription, callback, timer, decoded image, editor buffer, and native handle an owner and release it on close or scope change.
- Use deterministic fixtures and scripted models for routine checks; cross-compilation does not establish another OS's or mobile device's behavior.
- Source, comments, logs, diagnostics, and public docs are English; user reports are Chinese.
