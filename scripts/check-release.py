#!/usr/bin/env python3
"""Fail when a release asset the installer downloads is no longer built by the release workflow.

The release matrix is the contract between .github/workflows/release.yml, install.sh, and the tags people install.
A target removed from the workflow, or a renamed binary, must break CI before a release is published.
"""
from pathlib import Path
import re
import sys

EXPECTED_TARGETS = {"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64"}
ASSET = "chaski"

root = Path(__file__).resolve().parent.parent


def fail(message: str) -> None:
    print(f"check-release: {message}", file=sys.stderr)
    raise SystemExit(1)


def read(relative: str) -> str:
    path = root / relative
    if not path.is_file():
        fail(f"missing {relative}")
    return path.read_text()


workflow = read(".github/workflows/release.yml")
installer = read("install.sh")

match = re.search(r"for target in ([^;]+); do", workflow)
if not match:
    fail("the release workflow has no target matrix")
targets = set(match.group(1).split())
if targets != EXPECTED_TARGETS:
    fail(f"release targets are {sorted(targets)}, expected {sorted(EXPECTED_TARGETS)}")

if f"./cmd/{ASSET}" not in workflow:
    fail(f"the release workflow does not build ./cmd/{ASSET}")
if f"{ASSET}-$os-$arch" not in workflow:
    fail(f"the release workflow does not name binaries {ASSET}-$os-$arch")
if f"release/{ASSET}-" not in workflow:
    fail(f"the release workflow does not write binaries under release/{ASSET}-")
if "sha256sum" not in workflow:
    fail("the release workflow does not publish SHA256SUMS")
if "cp LICENSE release/" not in workflow:
    fail("the release workflow does not include LICENSE")

if f"{ASSET}-$OS-$ARCH" not in installer:
    fail(f"install.sh does not download {ASSET}-$OS-$ARCH")
if "SHA256SUMS" not in installer:
    fail("install.sh does not verify SHA256SUMS")

# The web UI offers the installers of the desktop app by name.
links = set(re.findall(r"RELEASE \+ '([^']+)'", read("web/src/lib/desktopApp.ts")))
linux = read("packaging/client/linux.sh")
built = set()
if "$out/Chaski-linux-$ARCH.$kind" in linux:
    arches, kinds = (re.search(rf"for {name} in ([^;]+); do", linux) for name in ("ARCH", "kind"))
    if arches and kinds:
        built = {f"Chaski-linux-{arch}.{kind}" for arch in arches.group(1).split() for kind in kinds.group(1).split()}
if "$out/Chaski.dmg" in read("packaging/client/macos.sh"):
    built.add("Chaski.dmg")
if "OutputBaseFilename=Chaski-Setup\n" in read("packaging/client/chaski.iss"):
    built.add("Chaski-Setup.exe")
if links != built:
    fail(f"the web UI links to {sorted(links)}, but the packaging builds {sorted(built)}")
if "uses: ./.github/workflows/client.yml" not in workflow or "pattern: installers-*" not in workflow:
    fail("the release workflow does not publish the desktop app")

for target in sorted(targets):
    os_name, arch = target.split("/")
    asset = f"{ASSET}-{os_name}-{arch}"
    if asset not in installer:
        # The installer builds the name from $OS and $ARCH; the literal check above covers the template.
        if f"{ASSET}-$OS-$ARCH" not in installer:
            fail(f"{asset} is built but never referenced by install.sh")

# Local replace directives in go.mod break CI, Docker, and release builds where sibling repos do not exist.
for line_no, raw in enumerate(read("go.mod").splitlines(), 1):
    stripped = raw.split("//", 1)[0].strip()
    if stripped.startswith("replace ") or stripped == "replace (":
        fail(f"go.mod:{line_no} contains a replace directive: {stripped}")

# Keep the chaski-relay checkout pin in ci.yml identical to test/relaypair/UPSTREAM.
ci_workflow = read(".github/workflows/ci.yml")
upstream = read("test/relaypair/UPSTREAM")
ci_ref = re.search(r"repository:\s*hnasheralneam/chaski-relay\s+ref:\s*([0-9a-f]{40})", ci_workflow)
up_ref = re.search(r"^revision:\s*([0-9a-f]{40})\s*$", upstream, re.MULTILINE)
if not ci_ref:
    fail(".github/workflows/ci.yml is missing a 40-char chaski-relay ref pin")
if not up_ref:
    fail("test/relaypair/UPSTREAM is missing a 40-char revision pin")
if ci_ref.group(1) != up_ref.group(1):
    fail(f"chaski-relay pin mismatch: ci.yml has {ci_ref.group(1)}, test/relaypair/UPSTREAM has {up_ref.group(1)}")

print(f"check-release: {ASSET} builds {sorted(targets)} and install.sh downloads them")
