# Desktop product identity

Configure the host once with `desktop.Options.Identity`. The public types live in `github.com/sailry/sailry-harness/sdk/product` and `github.com/sailry/sailry-harness/sdk/desktop`.

```go
options.Identity = product.Desktop{
    ID:   "example",
    Name: "Example Desktop",
    LocalizedNames: map[string]string{
        "zh-CN": "Example",
        "zh-TW": "Example",
    },
    Website:     "https://example.org",
    WelcomeLogo: logoSVG,
}
```

Use `Name` for the default display name. `LocalizedNames` supplies overrides for the active language. Locale matching accepts regional tags such as `zh-HK` for Traditional Chinese. The desktop falls back to the default name, the release package name, then the native application name. A bare translation catalog keeps the Harness default.

The window title, menu, quit confirmation, Windows tray, system notification fallback, sign-in callback page and settings use the same product identity. A specific notification heading or user title keeps its own text. Startup errors follow the system language before the profile preferences are available.

Keep `NativeName`, package ID, release package name, executable and profile paths stable across display-name changes. MyGo uses the native name for preferences and the single-instance lock. A translated label must never become a storage key.

## Localized copy

Use `%{app}` in a localized message and resolve it with `i18n.T(c, key)` from `sdk/desktop/i18n`. Each window has its own catalog. A host using the catalog outside a window can bind the same name resolver directly.

```go
catalog := i18n.New().WithProductName(options.Identity.NameForLocale)
title := catalog.In("en", "app_exit_confirm")
```

Edit shared desktop copy under `locales/` and regenerate with `go generate ./internal/desktop/i18n`. Module-owned messages stay in the module's own locale files.

## Marks and exports

`WelcomeLogo` accepts SVG bytes. By default the built-in welcome pages use the Harness mark. Set `HideBranding: true` to omit the built-in welcome marks and export footer while retaining the application name in native controls. Custom page renderers and theme assets remain under their owners' control.

Conversation exports use the active product name and a valid HTTP or HTTPS website when present. HTML and image exports can include the supplied logo. The bundled site QR code appears only for the official website it encodes. A custom website gets its own link without that code. File names use the session title when available. Product identity does not rewrite conversation content, plugin names, copyright notices or protocol identifiers.
