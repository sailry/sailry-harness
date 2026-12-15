# Remote hosts

A Host runs tasks on another machine. Disconnecting Desktop does not stop tasks
already accepted by that Host. Each paired desktop supplies its own user configuration. Projects and execution sessions stay on the executor.

## Prevent sleep

**Settings → General → Prevent sleep** controls the local desktop and
is enabled by default. While enabled, that device stays awake for as long as
work runs on it: a task, a command, an installation, knowledge indexing, a backup,
or product-supplied work such as a code index query in Sailry Code. An idle
device may sleep, and an open terminal or a schedule that has not fired yet does
not keep it awake; a scheduled task or reminder that came due during sleep runs
shortly after the device wakes. Turning the setting off or shutting down the
Node releases the request. Disconnecting a controller does not change the Node's
setting.

This prevents idle system sleep on macOS and Windows, while allowing the display
to turn off. It does not prevent locking, lid-close sleep, or explicit sleep.
Windows Modern Standby can limit requests on battery power. Linux sleep prevention
is not implemented. If the system rejects a request, Sailry continues running,
reports the failure once for that Node process and asks again with the next work.

## Before connecting

With Harness, [build and run `sailry-host` from source](../CONTRIBUTING.md#host-automation)
on the target, or [run Desktop from source](../README.md#run-from-source) on a
remote Windows/macOS machine. Then connect with a six-digit pairing code.
Harness library releases do not provide Host or Desktop packages.

One-click remote SSH installation (**Add executor → Install and connect**) requires
a product that assembles the SSH module, such as
[Sailry Code](https://github.com/sailry/sailry-code) (stock Sailry Harness
hides the SSH installation tab and pairs over libp2p pairing codes):

- Use macOS 13+ on Apple silicon or Intel, or Linux with glibc 2.34+ on ARM64 or
  x64 for SSH installation. On Windows, install and open Desktop on the target
  machine and choose **Settings → Devices → Share**. SSH installation does not install
  a native Windows Host; WSL remains a separate Linux installation.
- Sailry Code resolves a stable Host version from its own releases, independently
  of the Desktop version and update channel. That release must include the
  installer and Host archive for the target; installation does not fall back to
  another repository if an asset is missing.
- Have a reachable SSH server, its username, and a password or private key.
  The remote account needs permission to install and run the service.
- The target needs `bash`, `curl` and `tar`, plus HTTPS access to GitHub downloads.
  Linux needs systemd. Non-root installs require a working user service manager
  and permission to enable lingering. macOS needs a signed-in user's launchd GUI session.
- Linux command sandboxes need Bubblewrap and permission to create user
  namespaces. Sailry Code's Git sandbox also requires system Git, Bubblewrap
  support for `--bind-fd` and `--ro-bind-fd` (0.10 or a distribution
  backport), and kernel support for `openat2` (Linux 5.6 or later).
  Use Git in a user terminal for remotes or signing that need the Host
  account's keys, SSH agent or credential helpers, and for custom global Git
  commands; Sailry Code's built-in Git actions use the admitted workspace and any
  explicitly selected clone source.

Local decisions also need OpenMP: `libgomp` on RHEL-compatible systems or
`libgomp1` on Debian/Ubuntu. Decision inference requires glibc 2.34+ on x64 or
2.38+ on ARM64; Host, OCR and embedding retain their 2.34 minimum. Restart Host
after installing native dependencies so its cached availability is checked again.

## Install and pair

- On a Linux or macOS executor, run `sailry start` if the installed Host is
  stopped. Run `sailry share` and [choose a relay](relays.md#choose-a-relay).
  For a source build, run `sailry-host serve --internet --data-dir <profile>`
  and use `sailry-host share --data-dir <profile>` in another terminal.
  On a graphical executor, use **Share** in the Host tray or in Desktop
  under **Settings → Devices**.
- On the controlling desktop, open **Settings → Devices → Add executor**
  and enter the six-digit code. The code refreshes every minute until
  a desktop connects or you press Ctrl+C. Stopping sharing leaves the Host running.
- To connect a phone, use **Connect phone** on the desktop and scan its QR code
  in the mobile app.
- **Install and pair over SSH (Sailry Code)**:
  1. Choose **Add executor**, open the SSH installation view, and enter the SSH host,
     port, username and authentication. Private keys can be pasted or loaded from
     a key file; supply its passphrase if needed.
  2. Choose **Install and connect**. Verify the SSH host-key fingerprint before
     trusting a new host, especially if a previously saved key has changed.
  3. Wait for **Synced** in the executor list. Configure the provider on Desktop, then add a project on the executor. [Models](models.md) · [Projects](projects.md)

## If installation fails

If the matching version's Host archive or installer is missing from the product
release, installation fails. For Sailry Code, check the
[Code releases](https://github.com/sailry/sailry-code/releases) for that version
and architecture. Changing the Desktop update channel does not make a different
Host version eligible.

For authentication or host-key errors, verify the SSH account and fingerprint.
For service errors, check systemd or launchd on the target. An unconfirmed result
can mean installation or startup happened but pairing did not finish; inspect the
remote service before starting another installation.

The fresh installer refuses an existing Host installation or data profile.
Do not delete these to retry. Existing service controls and profile-preserving
updates are described in [Host automation](../CONTRIBUTING.md#host-automation).

## Telemetry and privacy

**Settings → General → Diagnostics and privacy** has separate switches for error
reports and anonymous usage. Both are enabled by default. Changes apply
immediately and are saved with that profile. Resetting the anonymous ID creates
a new random installation ID without changing either switch or conversation data.

These Desktop controls always use the Desktop's local profile, even while a
remote Host is selected. Each Host process uses its own profile and installation
ID. A remote connection does not copy the Desktop's reporting choices to Host.
Host settings use the same revision-checked Client commands for reading, saving
and resetting telemetry preferences.

Reports contain the application version and source revision, release channel,
Desktop or Host type, OS and CPU architecture, and random installation ID.
Error reports contain error codes and sanitized application stack frames.
Anonymous usage contains aggregated launch, turn, tool, model and search counts,
outcomes, timings and token totals. Built-in model names and tools from bundled
or official plugins may be included; custom models, third-party plugin tools and
MCP tools use generic labels. Error reports and diagnostics include plugin names
and versions only when the exact shipped package identity is verified.
Usage is aggregated in memory and sent about every 15 minutes, with a bounded
attempt during shutdown.

Conversations, prompts, answers, file contents, credentials, local filesystem
paths, custom project or provider names, and MCP server names are excluded.
Turning a reporting switch off discards its pending data. Reporting failures do
not block tasks.

**Send diagnostics** explicitly sends a sanitized excerpt from the latest 500
local log lines, with the same field restrictions. It remains available when
automatic error reports are off; a toast reports whether delivery succeeded.

To disable all reporting for a process, set `SAILRY_TELEMETRY=off` or
`DO_NOT_TRACK=1` before starting Desktop or Host. Host also accepts
`sailry-host --telemetry off`; `--telemetry on` permits reporting only when the
environment and saved preferences allow it. These process overrides leave saved
preferences unchanged. Environment opt-outs also disable manual diagnostics.
For an installed service, set the environment or arguments in its service
configuration and restart it.

### Source builds

`SAILRY_SENTRY_DSN` configures error delivery to Sentry, and
`SAILRY_TELEMETRY_KEY` configures anonymous usage delivery to Telemetry.sh.
A non-empty runtime environment value takes precedence over the value compiled
into the build. Builds without a configured destination do not send that
category.

Products that package Desktop or Host can configure these destinations with
protected secrets in their own workflows. `SAILRY_PRODUCT` sets the build's
product ID for both reporting paths. Filter Sentry by `product:code`, or filter
usage events by their `product` property; `application` still identifies Desktop
or Host. Previously shipped builds do not acquire these tags retroactively.
