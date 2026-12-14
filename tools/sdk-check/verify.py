#!/usr/bin/env python3
"""Package the current Go SDK and exercise local consumers without a workspace."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tarfile
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[2]
SDK = "github.com/sailry/sailry-harness"
TARGETS = {"code": ["./cmd/sailry-code-desktop", "./cmd/sailry-code-host"],
           "dot": ["./cmd/sailry-dot-desktop"]}
ENV = dict(os.environ, GOWORK="off", GOTOOLCHAIN="local", GOFLAGS="", CGO_ENABLED="0",
           GOPROXY="off", GONOPROXY="none", GOSUMDB="off", GOVCS="*:off")
ENV.pop("GOROOT", None)
GO = os.environ.get("SDK_CHECK_GO", "go")


def run(cwd, *args):
    cmd = subprocess.run(args, cwd=cwd, env=ENV, stdout=subprocess.PIPE, check=True)
    return cmd.stdout.decode().strip()


def go(cwd, *args):
    return run(cwd, GO, *args)


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def require_portable(cwd, mod):
    data = json.loads(go(cwd, "mod", "edit", "-json", mod))
    for entry in data.get("Replace") or ():
        if not entry["New"].get("Version"):
            raise ValueError(f"local replacement for {entry['Old']['Path']} in {mod}")


def manifest(root, temp, targets, sdk=None, tags=""):
    """Only actual production inputs, never an inclusive filesystem walk."""
    mod = temp / "probe.mod"
    for suffix in ("mod", "sum"):
        shutil.copyfile(root / ("go." + suffix), mod.with_suffix("." + suffix))
    require_portable(temp, mod)
    if sdk:
        go(temp, "mod", "edit", f"-replace={SDK}={sdk}", mod)
    files = {Path("go.mod"), Path("go.sum")}
    fields = ["GoFiles", "SFiles", "SysoFiles", "EmbedFiles"]
    data = go(root, "list", "-deps", "-mod=mod" if sdk else "-mod=readonly",
              f"-modfile={mod}", f"-tags={tags}", "-json=Dir," + ",".join(fields), *targets)
    decoder = json.JSONDecoder()
    i = 0
    while i < len(data):
        pkg, end = decoder.raw_decode(data, i)
        i = end
        while i < len(data) and data[i].isspace():
            i += 1
        directory = Path(pkg.get("Dir", ""))
        if not directory.is_relative_to(root):
            continue
        for field in fields:
            for name in pkg.get(field, []):
                files.add(directory.relative_to(root) / name)
    return files


def checked(root, rel):
    file = root / rel
    if (rel.is_absolute() or ".." in rel.parts or "node_modules" in rel.parts or
            not file.is_file() or file != file.resolve() or
            any(p.startswith(".") for p in rel.parts) or
            file.suffix.lower() in {".key", ".pem", ".p12", ".pfx", ".env"}):
        raise ValueError(f"unexpected source path: {rel}")
    return file


def package(temp, out):
    targets = ["./sdk/...", "./cmd/harness", "./examples/minimal", "./internal/desktop/uitest"]
    files = manifest(ROOT, temp, targets)
    tags = go(ROOT, "run", "-mod=readonly", f"-modfile={temp / 'probe.mod'}",
              "./cmd/harness", "modules", "--omit", "all", "--tags")
    if not tags or any(not t.startswith("sailry_no_") for t in tags.split(",")):
        raise ValueError("unexpected Harness build profile")
    files.update(manifest(ROOT, temp, targets, tags=tags))
    files.update(map(Path, ["LICENSE", "NOTICE", "sdk/LICENSE", "examples/minimal/main_test.go"]))
    for directory in {ROOT / rel.parent for rel in files}:
        for file in directory.iterdir():
            if file.is_file() and file.name.startswith(("LICENSE", "NOTICE")):
                files.add(file.relative_to(ROOT))
    for file in (ROOT / "third_party_licenses").iterdir():
        if file.suffix in {".md", ".txt"} or file.name.endswith(("LICENSE", "NOTICE")):
            files.add(file.relative_to(ROOT))
    # A local source bundle has no proxy metadata, release version or VCS data.
    archive = out / "sailry-harness-local.zip"
    with zipfile.ZipFile(archive, "x", compression=zipfile.ZIP_DEFLATED) as z:
        for rel in sorted(files):
            data = checked(ROOT, rel).read_bytes()
            if re.search(rb"-----BEGIN [A-Z ]*PRIVATE KEY-----", data):
                raise ValueError(f"private key marker in {rel}")
            # Fixed timestamps, order and permissions make repeat builds comparable.
            entry = zipfile.ZipInfo("sailry-harness/" + rel.as_posix())
            entry.external_attr = 0o100644 << 16
            z.writestr(entry, data, compress_type=zipfile.ZIP_DEFLATED)
    sha = digest(archive)
    archive.with_suffix(".zip.sha256").write_text(f"{sha}  {archive.name}\n")
    with zipfile.ZipFile(archive) as z:
        z.extractall(temp)
    sdk = temp / "sailry-harness"
    for file in sdk.rglob("*"):
        if file.is_file():
            file.chmod(0o444)
    print(f"Packaged {len(files)} inputs: {archive.name} {sha}", flush=True)
    return sdk, sha, tags


def snapshot(repo, dest):
    """Read a committed consumer into a disposable directory, without a checkout."""
    rev = run(repo, "git", "rev-parse", "HEAD")
    with tempfile.TemporaryFile() as buf:
        roots = run(repo, "git", "ls-tree", "--name-only", rev).splitlines()
        paths = ("go.mod", "go.sum", "cmd", "modules", "internal", "assets", "sdk")
        subprocess.run(["git", "archive", rev, "--", *(p for p in paths if p in roots)],
                       cwd=repo, stdout=buf, check=True, env=ENV)
        buf.seek(0)
        with tarfile.open(fileobj=buf) as tar:
            tar.extractall(dest, members=(m for m in tar if m.isfile()), filter="data")
    return rev


def linked(project, targets, sdk=None):
    """Make changes only in disposable consumers. Check the resolved module too."""
    if sdk:
        go(project, "mod", "edit", f"-replace={SDK}={sdk}")
    output = project / "bin"
    output.mkdir(exist_ok=True)
    for f in output.iterdir():
        f.unlink()
    if sdk:
        # Resolve the new dependency versions offline in this private manifest.
        go(project, "list", "-mod=mod", "-deps", *targets)
    go(project, "build", "-mod=readonly", "-buildvcs=false", "-o", str(output) + os.sep, *targets)
    resolved = json.loads(go(project, "list", "-mod=readonly", "-m", "-json", SDK))
    if (sdk and Path(resolved["Dir"]).resolve() != sdk) or (not sdk and "Replace" in resolved):
        raise ValueError("unexpected Harness dependency resolution")
    binaries = {f.name: digest(f) for f in sorted(output.iterdir()) if f.is_file()}
    if len(binaries) != len(targets):
        raise ValueError(f"missing consumer binary: {targets}")
    return {"sdk": "local" if sdk else resolved["Version"], "binaries": binaries}


def consumer(label, path, temp, sdk):
    targets = TARGETS[label]
    old, current = temp / (label + "-baseline"), temp / label
    rev = snapshot(path, old)
    originals = {name: (old / name).read_bytes() for name in ("go.mod", "go.sum")}
    require_portable(old, old / "go.mod")
    before = linked(old, targets)
    print(f"{label}: baseline {rev[:12]} on {before['sdk']} passed", flush=True)
    upgraded = linked(old, targets, sdk)
    print(f"{label}: baseline on candidate passed", flush=True)
    for name, data in originals.items():
        (old / name).write_bytes(data)
    rollback = linked(old, targets)
    if rollback != before:
        raise ValueError(f"{label}: rollback did not reproduce baseline binaries")
    print(f"{label}: restored baseline SHA-256 matched", flush=True)
    for rel in manifest(path, temp, targets, sdk):
        dest = current / rel
        dest.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(checked(path, rel), dest)
    latest = linked(current, targets, sdk)
    print(f"{label}: working sources on candidate passed", flush=True)
    return {"baseline_commit": rev, "baseline": before, "upgrade": upgraded,
            "rollback": rollback, "current": latest}


def verify(temp, out, args):
    sdk, sha, tags = package(temp, out)
    go(sdk, "build", "-mod=readonly", "./sdk/...", "./cmd/harness")
    go(sdk, "build", "-mod=readonly", f"-tags={tags}", "./sdk/...")
    go(sdk, "test", "-count=1", "-mod=readonly", "./examples/minimal")
    minimal = temp / "minimal"
    minimal.mkdir()
    shutil.copyfile(sdk / "examples/minimal/main.go", minimal / "main.go")
    go(minimal, "mod", "init", "example.invalid/minimal")
    report = {"source_sha256": sha, "toolchain": go(temp, "version"), "workspace": "off",
              "build_tags": ["", tags], "minimal": linked(minimal, ["."], sdk)}
    print("SDK packages, minimal offline tests and independent minimal consumer passed", flush=True)
    for label in TARGETS:
        path = getattr(args, label)
        if path:
            report[label] = consumer(label, path.resolve(), temp, sdk)
    (out / "verification.json").write_text(json.dumps(report, indent=2) + "\n")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True, help="new private output directory")
    for label in TARGETS:
        parser.add_argument("--" + label, type=Path, help=f"{label} Git checkout to verify")
    args = parser.parse_args()
    out = args.out.resolve()
    roots = [ROOT] + [getattr(args, k).resolve() for k in TARGETS if getattr(args, k)]
    originals = {p / name: digest(p / name) for p in roots for name in ("go.mod", "go.sum")}
    if any(out.is_relative_to(root) for root in roots):
        parser.error("choose an output directory outside the source checkouts")
    out.mkdir(mode=0o700, parents=True)
    with tempfile.TemporaryDirectory(prefix="sailry-sdk-") as tmp:
        verify(Path(tmp).resolve(), out, args)
    if any(digest(p) != sha for p, sha in originals.items()):
        raise ValueError("a source dependency manifest changed during verification")
    print(f"Verified {out}", flush=True)


if __name__ == "__main__":
    main()
