# Sailry Browser for Chrome and Edge

External browser tools require this Manifest V3 extension. It works in a regular, signed-in browser profile. Sailry does not launch a separate browser or discover debugging ports. The built-in webview is independent. The execution Node and browser must run on the same computer under the same OS user on macOS, Linux or Windows. Use a Chromium browser supporting Chrome 106+ extension APIs. Remote Nodes and private windows are unsupported.

## One-time setup

In the installed desktop app, open **Settings → Browser → External browser** and enable external browser tools. Under **Local browser extension**, choose one setup method.

- **Edge icon** registers the local host for Edge and opens [Sailry Browser on Microsoft Edge Add-ons](https://microsoftedge.microsoft.com/addons/detail/sailry-browser/dhfflhebjclegfiihfcndifgiblolpbl). Install the extension in Edge. Developer mode is unnecessary.
- **Folder icon** registers the host for Chrome and Edge, then opens the offline extension folder. Open `chrome://extensions` or `edge://extensions`. If your browser policy allows it, enable developer mode, choose **Load unpacked** and select that folder. Leave the folder in place. Verify that **Sailry Browser** has ID `dkhhgkhbbkaofdlpmiekalbcolkibadp`.

Use the extension in the profile where you are signed in. No remote debugging flag or separate site data import is required. The browser shows a debugger permission warning at installation. When upgrading from the old unpacked extension, load the newly extracted folder and approve the updated permissions.

For a standalone development host, build `go build -o /absolute/private/bin/sailry-tab-host ./cmd/sailry-tab-host` from the harness root with the repository toolchain. Run the installed binary with `--install chrome` or `--install edge` and load a reviewed copy of the `extension` folder. The `--manifest` option only prints registration JSON. Keep the host and extension in trusted locations. Registration preserves unrelated live hosts and edited manifests. The packaged desktop can replace the development launcher helper during explicit setup. Running setup again repairs an unchanged Sailry registration if its executable is missing. Development launchers can set `SAILRY_DEV_TAB_HOST` to the absolute path of a stable helper so that a temporary desktop build is never registered.

The offline copy and the store packages use the same extension source. Store ZIPs omit the development public key in the manifest. The host accepts the unpacked ID above, the Chrome Web Store ID `eammlaihojbccpgdlapebjilbijfcfmj` and the Microsoft Edge Add-ons ID `dhfflhebjclegfiihfcndifgiblolpbl`. After switching installations, run the registration step again and keep only one copy of the extension enabled in a browser profile.

## Background tabs

1. In a fresh browser session, ask Sailry to use background tabs for the intended site. The first tool call is `external_browser_switch_window {"handle":"background-tabs"}`. To release a previous browser session first, use `external_browser_close_session {}`.
2. Within two minutes, click **Sailry Browser** on the target HTTP or HTTPS site. A single pending request connects automatically when there is no existing connection. This grants page interaction and capture, including typing and screenshots. Choose **Allow all websites** once for cross-site tasks, or grant only the displayed site. You can also grant all websites from the idle popup. The browser remembers the permission for future connections in this profile. If several requests or connections exist, match the six-character request label in Sailry.
3. Once connected, use `external_browser_navigate {"url":"https://github.com/"}` for an approved site. This creates a new inactive tab on the first navigation. Wait until the page loads before calling `external_browser_snapshot {}`. The extension does not select your existing tabs.
4. With limited access, a **!** badge indicates a blocked site. The popup shows the requested origin when known. Choose **Allow this site** or **Allow all websites**, then return to Sailry to retry. The extension never replays blocked actions. When a redirect hides the URL, open the destination and use **Manage sites → Add site**. Other existing connections keep their own limits.
5. **Stop sharing** releases the connection and leaves the tabs open. **Revoke all website permissions** removes the optional host grants in the browser profile. You can also change site access in the browser's extension settings.

Read access allows navigation, refresh, page information, snapshots, text extraction and switching between the conversation's tabs. Control adds limited clicks, text input, clearing, scrolling, opening additional tabs with a URL and closing inactive owned tabs. Control also allows screenshots and PDF export. Cookie management, arbitrary JavaScript, file uploads and downloads are unavailable through these tools. Forms, restricted pages and some interactive elements may be unavailable. A redirect does not grant access to the destination.

Each conversation pairs separately. The extension allows up to four concurrent background sessions, each with up to 12 tabs. Limited sessions allow up to 16 explicit origins. Access ends after two hours at most or ten minutes of inactivity. Browser site permissions can persist beyond a session and can be revoked in the browser's extension settings. Sailry checks the browser permission for each HTTP or HTTPS destination. Limited sessions also check the exact scheme, host and port. All-sites access does not allow selecting arbitrary existing tabs.

## Share the current page

For a single existing page, request `external_browser_switch_window {"handle":"active-tab"}` and click the extension on that page within two minutes. This starts sharing with control enabled. Keep the tab active. Changing tabs or navigating ends access. This grant lasts at most ten minutes.

## Screenshots and PDF

Both modes default to control when paired from the toolbar. Use `external_browser_screenshot {}` for the viewport or `external_browser_screenshot {"full_page":true,"save_to_artifacts":true}` for a full page and a saved PNG. The model receives a size-limited preview. Use `external_browser_print_to_pdf {}` for a PDF on supported pages. Files are saved under `assets/generated` in the worktree. The capture limit is 20 MiB. Full-page requests are limited to 32 million CSS pixels and 32,768 per side.

The extension attaches the browser debugger only during capture and may trigger a browser notice. It checks the tab and document before and after capture and releases the debugger on completion or failure. Opening DevTools on the same tab can interrupt capture. Read-only grants allow text snapshots without pictures.

## Connection and removal

The browser starts a local stdio host for each connection. The toolbar discovers pending requests through the local host. A private per-user cache entry holds each one-use code until acceptance, cancellation or timeout. Entries left by a crash expire after two minutes and are removed on the next lookup. A temporary private Unix socket or Windows named pipe connects it to one waiting conversation. No network listener is required. This does not isolate software running under the same OS account. If the mode or code is wrong, or a session expires, close the browser session in Sailry and request a new code. Check the extension ID, executable path, browser policy and OS account if pairing fails.

To uninstall, stop sharing and remove the extension in the browser. Remove only the installed extension copy and your own `com.sailry.tab.json` from the browser's user NativeMessagingHosts directory. On Windows the manifest is under `%APPDATA%\Sailry\NativeMessagingHosts`. Remove the corresponding `com.sailry.tab` registration under the current user's Chrome or Edge NativeMessagingHosts registry key. Keep the shared Windows manifest while another browser still uses it.

## Verification

Run from the harness root with the repository Go environment.

```sh
node --test browser/active-tab/*.test.cjs
go test ./browser/active-tab ./internal/node/externalbrowser/... ./cmd/sailry-tab-host
go test -tags=integration ./internal/node/externalbrowser -run '^TestActiveTabPageIntegration$' -count=1
```

The tests simulate browser APIs and exercise local messaging. The headless page check uses a temporary profile and a local fixture. Verify the toolbar, site prompt and host together in an installed browser before distribution.
