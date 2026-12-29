#!/usr/bin/env python3
"""Fail when an official plugin changed since a base commit without a higher version.

Chaski offers an update only when the version in plugin.json goes up, so a change without one never reaches people.
Usage: check-plugin-versions.py [BASE]   (without a usable BASE, only the format of the versions is checked)
"""
from pathlib import Path
import json
import re
import subprocess
import sys

root = Path(__file__).resolve().parent.parent
base = sys.argv[1] if len(sys.argv) > 1 else ""


def git(*args: str) -> subprocess.CompletedProcess:
    return subprocess.run(["git", "-C", str(root), *args], capture_output=True, text=True)


def parse(version: object) -> tuple[int, ...] | None:
    if isinstance(version, str) and re.fullmatch(r"(0|[1-9]\d{0,8})(\.(0|[1-9]\d{0,8})){2}", version):
        return tuple(int(part) for part in version.split("."))
    return None


# A first push, a tag, or a rewritten branch has no base to compare with.
if base and git("cat-file", "-e", f"{base}^{{commit}}").returncode != 0:
    print(f"check-plugin-versions: no commit {base}, so only the format is checked")
    base = ""
if base:
    # What the base gained meanwhile is not a change made here.
    base = git("merge-base", base, "HEAD").stdout.strip() or base

problems = []
for manifest in sorted(root.glob("plugins/*/plugin.json")):
    folder = f"plugins/{manifest.parent.name}"
    text = json.loads(manifest.read_text()).get("version")
    version = parse(text)
    if version is None:
        problems.append(f"{folder}/plugin.json needs a version such as 1.0.0, not {text!r}")
        continue
    if not base:
        continue
    before = git("show", f"{base}:{folder}/plugin.json")
    if before.returncode != 0:
        continue  # new plugin
    old_text = json.loads(before.stdout).get("version")
    old = parse(old_text)
    changed = git("diff", "--name-only", base, "--", folder).stdout.strip()
    if changed and old is not None and version <= old:
        problems.append(f"{folder} changed, so its version must be higher than {old_text}")

for problem in problems:
    print(f"check-plugin-versions: {problem}", file=sys.stderr)
sys.exit(1 if problems else 0)
