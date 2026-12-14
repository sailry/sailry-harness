# Local development recipes. Commands and environment follow CONTRIBUTING.md.
# Run `just --list` for an overview.

set shell := ["bash", "-euo", "pipefail", "-c"]

# Every Go command runs with the pinned toolchain, without cgo and without an
# inherited GOROOT. The two documented cgo exceptions override it per command.
export GOTOOLCHAIN := "go1.27.3"
export CGO_ENABLED := "0"
unexport GOROOT

goos := if os() == "macos" { "darwin" } else { os() }
goarch := if arch() == "aarch64" { "arm64" } else if arch() == "x86_64" { "amd64" } else { arch() }
native := justfile_directory() / ".runtime/native" / goos + "-" + goarch
turso := if os() == "macos" { "libturso_sync_sdk_kit.dylib" } else if os() == "windows" { "turso_sync_sdk_kit.dll" } else { "libturso_sync_sdk_kit.so" }
capture := if os() == "macos" { "libsailry-capture.dylib" } else if os() == "windows" { "sailry-capture.dll" } else { "libsailry-capture.so" }
desktop_binary := native / if os() == "windows" { "sailry-desktop.exe" } else { "sailry-desktop" }
profiles := justfile_directory() / ".runtime/profiles"
relay := justfile_directory() / "../sailry-relay"

# List the recipes.
default:
    @just --list

# Show the isolated preview UI; it opens no profile and starts no Node.
preview:
    go run ./cmd/sailry-desktop --preview

# Show the development demo without a profile, Node or model calls.
demo:
    go run ./cmd/sailry-desktop --preview

# Run Harness Desktop with its default data, separate dev data for "dev", or a named test profile.
desktop name="": native
    [[ "${GOFLAGS:-}" == *sailry_no_speech* ]] || test -f {{ quote(native / capture) }} || sh native/capture/build.sh || echo "Could not prepare microphone capture" >&2
    go build -o {{ quote(desktop_binary) }} ./cmd/sailry-desktop
    SAILRY_PPROF="${SAILRY_PPROF-127.0.0.1:6061}" SAILRY_HELPERS_DIR={{ quote(native / "helpers") }} {{ quote(desktop_binary) }} {{ if name == "" { "" } else if name == "dev" { "--data-dir " + quote(home_directory() / ".sailry-harness-dev") } else if name =~ '^[A-Za-z0-9_-][A-Za-z0-9_.-]*$' { "--data-dir " + quote(profiles / name) } else { error("Expected a single profile name") } }}

# Build and run Host against the fixed profile .runtime/profiles/<name>; extra arguments are Host options such as --internet.
host name="host" *options: native
    go build -o .runtime/sailry-host ./cmd/sailry-host
    .runtime/sailry-host --data-dir {{ quote(profiles / name) }} {{ options }}

# Build the standalone data relay from its checkout for the local or supplied Go target.
relay-build target_os=goos target_arch=goarch source=relay:
    GOWORK=off GOOS={{ quote(target_os) }} GOARCH={{ quote(target_arch) }} go -C {{ quote(source / "data-relay") }} build -mod=readonly -trimpath -o {{ quote(justfile_directory() / (".runtime/relay-build/" + target_os + "-" + target_arch + "/sailry-libp2p-relay" + if target_os == "windows" { ".exe" } else { "" })) }} ./cmd/sailry-relay

# Test a dedicated profile; --start=false attaches to its running Host.
[positional-arguments]
acceptance name="acceptance" *options: native
    go build -o {{ quote(native / "sailry-host") }} ./cmd/sailry-host
    go build -o {{ quote(native / "sailry-desktop") }} ./cmd/sailry-desktop
    {{ quote(native / "sailry-host") }} acceptance --data-dir {{ quote(profiles / name) }} --start --desktop {{ quote(native / "sailry-desktop") }} --open-report "${@:2}"

# Stop and remove only recorded acceptance sessions, preserving their recordings.
[positional-arguments]
acceptance-cleanup name="acceptance" *options: native
    go build -o {{ quote(native / "sailry-host") }} ./cmd/sailry-host
    {{ quote(native / "sailry-host") }} acceptance-cleanup --data-dir {{ quote(profiles / name) }} --start --open-report "${@:2}"

# Replay recorded outputs through the real interface without a Node or model.
[positional-arguments]
acceptance-replay name="acceptance" *options:
    go build -o {{ quote(native / "sailry-host") }} ./cmd/sailry-host
    go build -o {{ quote(native / "sailry-desktop") }} ./cmd/sailry-desktop
    {{ quote(native / "sailry-host") }} acceptance --data-dir {{ quote(profiles / name) }} --suite replay --desktop {{ quote(native / "sailry-desktop") }} --open-report "${@:2}"

# Manually test conversation interactions in an isolated Desktop process, without a Node or model.
acceptance-ui: native
    go build -o {{ quote(native / "sailry-desktop") }} ./cmd/sailry-desktop
    go build -o {{ quote(native / "sailry-host") }} ./cmd/sailry-host
    {{ quote(native / "sailry-host") }} acceptance --data-dir {{ quote(profiles / "acceptance-ui") }} --suite ui --desktop {{ quote(native / "sailry-desktop") }} --open-report

# Build the missing Turso library with its pinned Rust toolchain.
native:
    test -n "${SAILRY_TURSO_LIB:-}" || test -f {{ quote(native / turso) }} || sh native/turso/build.sh

# Rebuild the local Turso library after its source, C ABI, pins or target changed.
native-build:
    sh native/turso/build.sh

# Stage this machine's pinned native runtimes in .runtime/native after checking them against the lock files.
native-fetch:
    go run ./native/fetch

# Print the local tools beside the versions this repository pins.
tools:
    @echo "Go: go1.27.3 pinned"; go version
    @echo "Rust: 1.98.0 pinned in native/turso/rust-toolchain.toml"; cd native/turso && (rustc --version || echo "rustc is not installed")
    @echo "Flutter: $(cat apps/mobile/.flutter-version) pinned in apps/mobile/.flutter-version"; flutter --version || echo "flutter is not installed"
    @echo "Node.js: 22.13.0 or newer for pairing relay and optional plugin checks"; node --version || echo "node is not installed"
    @just --version

# Generate the desktop catalogs from the source catalogs in locales/.
i18n:
    go generate ./internal/desktop/i18n

# Run the standard full-repository Go checks.
check:
    test -z "$(git ls-files --cached --others --exclude-standard -z -- '*.go' | xargs -0 gofmt -l)"
    go build ./...
    go vet ./...
    go test ./...

# Run every default test.
test:
    go test ./...

# Run the Desktop UI and composition tests, including native module desktop pages.
test-desktop:
    go test $(go list ./... | grep -E '/(internal/desktop|cmd/sailry-desktop|modules/[^/]+/desktop)(/|$)')

# Run the tests of every package outside Desktop.
test-backend:
    go test $(go list ./... | grep -v -E '/(internal/desktop|cmd/sailry-desktop|modules/[^/]+/desktop)(/|$)')

# Run integration-tagged tests of the named packages, for example ./internal/link.
test-integration +packages:
    go test -tags integration {{ packages }}

# Run the named packages under the race detector, once per phase for Node, Client and Link changes.
test-race +packages:
    CGO_ENABLED=1 go test -race -p 1 -parallel 2 {{ packages }}

# Run the transcript frame benchmarks.
bench:
    go test ./internal/desktop/conversation -run '^$' -bench .

# Optionally run deterministic plugin checks from an explicitly supplied package checkout.
test-plugins source:
    cd {{ quote(source) }} && node --experimental-vm-modules scripts/check-packages.mjs
    cd {{ quote(source) }} && python3 scripts/test.py

# Typecheck and test the pairing service in a standalone sailry-relay checkout.
test-pairing-relay source=relay:
    pnpm --dir {{ quote(source / "pairing") }} install --frozen-lockfile --ignore-scripts
    pnpm --dir {{ quote(source / "pairing") }} typecheck
    pnpm --dir {{ quote(source / "pairing") }} test

# List phones and running simulators recognized by Flutter.
mobile-devices:
    flutter devices

# Fetch the pinned Flutter dependencies.
[working-directory('apps/mobile')]
mobile-deps:
    flutter pub get --enforce-lockfile

# Run the mobile app; the Flutter build runs the native adapter build itself.
[working-directory('apps/mobile')]
mobile device="": mobile-deps
    flutter run --no-pub --target lib/main.dart {{ if device == "" { "" } else { "-d " + quote(device) } }}

# Vet the mobile C ABI with cgo, then analyze and test the Flutter application.
check-mobile: mobile-deps
    CGO_ENABLED=1 go vet ./cmd/sailry-mobile
    cd apps/mobile && flutter analyze
    cd apps/mobile && flutter test

# Build the Android arm64 debug APK.
[working-directory('apps/mobile')]
mobile-apk: mobile-deps
    flutter build apk --debug --no-pub --target lib/main.dart --target-platform android-arm64

# Build the iOS Simulator application.
[working-directory('apps/mobile')]
mobile-ios: mobile-deps
    flutter build ios --simulator --debug --no-pub --target lib/main.dart
