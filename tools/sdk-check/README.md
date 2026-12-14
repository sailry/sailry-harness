# Offline Go SDK check

Run this from a trusted Harness checkout with Python 3.12+, Git, the repository's Go toolchain and a populated Go module cache. Consumer checks also need the actual versions pinned by their Git `HEAD` revisions in the cache. The script selects the local Go executable, disables the workspace, network module lookup and automatic toolchain downloads, and builds with CGO off. Set `SDK_CHECK_GO` to the absolute path to an installed Go binary if needed.

```sh
unset GOROOT
export GOTOOLCHAIN=go1.27.3 CGO_ENABLED=0
export SDK_CHECK_GO="$(go env GOROOT)/bin/go"
out="$(mktemp -d)/sdk"
python3 tools/sdk-check/verify.py --out "$out"
```

The output directory must be new and outside the source trees. To also verify product upgrades, pass either or both checkout paths. They may be anywhere on disk.

```sh
out="$(mktemp -d)/sdk"
python3 tools/sdk-check/verify.py --out "$out" \
  --code /path/to/sailry-code-product --dot /path/to/sailry-dot
```

## What the check covers

* The ZIP contains the current platform's Go SDK and diagnostic CLI source, their in-module dependencies, embedded files, notices and the minimal example. File selection uses `go list -deps` for the default build and the Harness preset with all optional modules omitted. The script includes working edits. It excludes product sources, Git metadata, profiles and unrelated binaries. Review the archive before sharing it.
* The script extracts the ZIP in a temporary directory and makes its files read-only. It builds every SDK package under both profiles, runs the minimal example's offline tests and links the example as a separate Go module using only public imports.
* Each selected consumer first builds from Git `HEAD` with its committed module files. The script upgrades this private copy using a local replacement for Harness. It then restores the original manifests, rebuilds, and requires matching SHA-256 hashes for every baseline binary. Finally it links the current consumer's working sources against the candidate. Code builds its desktop and host commands. Dot builds its desktop command.
* Candidate consumers may resolve changed dependency versions in their temporary manifests. The final builds use `-mod=readonly`. Input manifests are checked for local replacements and compared by hash before and after the run. Go may print a zero pseudo-version when resolving the example's local replacement. No version is published or installed into the module cache.
* Roll back the compatible consumer revision and both of its dependency files together. A newer consumer may import APIs absent from the old SDK. Restoring only the SDK pin can also leave incompatible transitive dependencies selected.

## Reuse the artifact

A successful run exits zero and writes `verification.json` with the source hash, build tags, Go version and verified binary hashes. On macOS, verify and extract the local source bundle with the following commands.

```sh
cd "$out"
shasum -a 256 -c sailry-harness-local.zip.sha256
unzip -q sailry-harness-local.zip
cd sailry-harness
export GOWORK=off GOPROXY=off GONOPROXY=none GOSUMDB=off GOTOOLCHAIN=local CGO_ENABLED=0
"$SDK_CHECK_GO" build -mod=readonly ./sdk/...
"$SDK_CHECK_GO" test -mod=readonly -count=1 ./examples/minimal
```

For a disposable consumer, point its Harness replacement to the absolute extracted `sailry-harness` directory. The ZIP is an unversioned local source snapshot. Third-party Go modules remain in the existing cache. Regenerate the snapshot for another platform. The checks cover compilation, linking and the minimal tests. They do not launch product windows, exercise live services, package native runtime assets or verify data migrations.
