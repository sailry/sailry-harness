# Share one existing Chromium tab with Sailry

This optional local path uses a Manifest V3 action, `activeTab`, `scripting` and Native Messaging. No remote debugging, page server, TCP port, Apple Events, `<all_urls>`, `tabs` permission, persistent content script or automatic installation. It is separate from the built-in webview. Requires a desktop Chromium browser supporting Chrome 106+ APIs on macOS or Linux, running as the same OS user as the execution Node, with a shared `/tmp`. Windows and remote Nodes are not supported by this bridge.

## One-time setup by the user

1. From the harness root, build `go build -o /absolute/private/bin/sailry-tab-host ./cmd/sailry-tab-host` with the repository Go toolchain. Use an absolute executable path in a trusted directory, not a project that agents or other users can modify. Use the Node build containing this feature and enable external browser tools as usual.
2. Run `/absolute/private/bin/sailry-tab-host --manifest` from the installed location. Save its JSON output as `com.sailry.tab.json` in the browser's **user** NativeMessagingHosts directory. The command uses the running binary’s absolute path and writes only to stdout. Generate a fresh manifest if the executable moves. For Chrome this is `~/Library/Application Support/Google/Chrome/NativeMessagingHosts/com.sailry.tab.json` on macOS or `~/.config/google-chrome/NativeMessagingHosts/com.sailry.tab.json` on Linux. For other Chromium builds check their own native host registration rules. Do not overwrite an unrelated registration. Keep the sole allowed origin intact.
3. In a trusted location keep a reviewed copy of the `extension/` folder. In Chrome's extensions manager enable developer mode and choose **Load unpacked** on that folder. Verify the extension ID is `dkhhgkhbbkaofdlpmiekalbcolkibadp`. This local development distribution does not need a browser debugging flag. If local extensions are prohibited by policy, do not bypass it.

## Pair and operate

- Start in a clean Sailry conversation or explicitly call `external_browser_close_session {}` first to release that conversation's previous browser. Do not navigate or list windows to find an existing tab. Ask Sailry to call `external_browser_switch_window {"handle":"active-tab"}` and show you the `pair_code`. This requests authorization; it does not select or read any page. An existing session cannot be replaced by another pairing.
- Within two minutes, open the **Sailry: Share this tab** toolbar popup on the intended, fully loaded, ordinary HTTP(S) tab. Check the origin and paste the 32-character code from **your own conversation**, never a website or another sender. By default the conversation can read this document's URL, title, visible text and interactive element labels. Check the additional control box only if you want to allow editing and clicks. Click **Share this tab** and check the badge (`READ` or `ON`). Without confirmation, no commands are queued.
- **Connecting** is not confirmation. You can stop during connection. If the native host has not confirmed within ten seconds, the extension disconnects. Wait for the badge before continuing.
- Tell Sailry to continue in the same conversation. Example: `external_browser_page_info {}`, `external_browser_snapshot {"max_elements":20}`, then `external_browser_click {"ref":"e123"}` using a real reference from the latest snapshot, or `external_browser_type {"selector":"#search","text":"example"}`. `extract_text`, `scroll` and `clear` are also supported. Browser tool control approval still applies. The grant covers authorized external-browser callers in that conversation; only use a trusted conversation and trusted plugins. The pairing code may appear in that conversation's tool history. Do not forward it.
- Use the popup's **Stop sharing** or `external_browser_close_session {}` to disconnect without closing the page. Switching tabs, switching browser windows, moving/replacing the tab, navigation (including same-origin document replacement), disconnection or ten minutes ends the grant. Returning to the page does not restore it. After revocation or a failed pairing, explicitly close the session and request a fresh code. Do not retry an interrupted write without checking its effects.

## Limits and troubleshooting

The bridge targets only the top document by tab ID, window ID, exact URL and Chrome document ID. Page functions run in the isolated world, without arbitrary script input. Controls require a current visible target by snapshot reference or unique CSS selector. Text editing is restricted to ordinary text/search inputs and textareas, with no Enter/submit. Clicks target buttons outside forms, checkboxes, radios or button roles; links, direct navigation, frames, cookies, uploads/downloads, capture, switching windows and general JS are not supported. Site handlers can still save data, trigger actions or navigate; the bridge does not block the site's own network activity or undo effects. Treat all page data as untrusted. Avoid sensitive pages; results may enter conversation history. Restricted or inactive pages, sandboxed browser packages and restricted extension policies may prevent sharing.

A code is one-use, randomly generated by the Node. Its hash names a temporary mode-0700 directory with a Unix socket. The host checks the extension origin and private directory owner, then connects over that socket and relays only one stdio port. The listener disappears on first connection, timeout or close. No permanent pairing or new browser settings are saved by the Node. This is not a security boundary against other software running as the same OS user. If pairing fails, check the host name, executable permissions, same local user, ID, code age and selected tab. There is no fallback from a bound tab to CDP, AppleScript or a managed browser. Ordinary calls outside pairing retain those paths; attached CDP and AppleScript will no longer list or select arbitrary user tabs.

To remove, stop sharing, remove the unpacked extension through the browser and remove only the host registration, executable and extension copy you installed.

## Focused checks (no browser required)

From the harness root with the repository Go environment:

```sh
go test ./internal/node/externalbrowser ./internal/node/externalbrowser/tabbridge ./cmd/sailry-tab-host -run 'Test(Manifest|ActiveTab|AttachedCDP|AppleScriptTab|RejectInvalidNativeMessages)' -count=1
node --test browser/active-tab/worker.test.cjs
```

These use synthetic Chrome APIs and a real temporary Unix socket with simulated browser stdio. They do not prove browser packaging, policy compatibility or real website behavior.

## Headless page check

With a supported Chromium browser installed, run the extension's page function against a local fixture in a temporary profile. This checks DOM behavior without remote debugging. It does not install the extension, grant tab access or test the toolbar and native messaging together.

```sh
go test -tags=integration ./internal/node/externalbrowser -run '^TestActiveTabPageIntegration$' -count=1
```
