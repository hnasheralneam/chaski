"""Build the sibling chaski-relay checkout and run the real Chaski-relay pair test.

Requires TEST_DATABASE_URL to point at a disposable PostgreSQL admin database. CHASKI_RELAY_DIR defaults to
../chaski-relay, and the checkout must be at the revision pinned in UPSTREAM.
"""
import os
import subprocess
import tempfile
from pathlib import Path

here = Path(__file__).resolve().parent
root = here.parents[1]
relay = Path(os.environ.get("CHASKI_RELAY_DIR", root.parent / "chaski-relay"))
if not (relay / "go.mod").is_file() or not (relay / "cmd" / "chaski-relay").is_dir():
    raise SystemExit(f"chaski-relay checkout not found at {relay}; set CHASKI_RELAY_DIR")
if not os.getenv("TEST_DATABASE_URL"):
    raise SystemExit("Set TEST_DATABASE_URL to a disposable PostgreSQL admin database")

pinned = {}
for line in (here / "UPSTREAM").read_text().splitlines():
    key, _, value = line.partition(":")
    pinned[key.strip()] = value.strip()
have = subprocess.run(["git", "-C", str(relay), "rev-parse", "HEAD"], capture_output=True, text=True)
if have.returncode == 0 and have.stdout.strip() != pinned.get("revision"):
    raise SystemExit(f"{relay} is at {have.stdout.strip()}, but UPSTREAM pins {pinned.get('revision')}")

with tempfile.TemporaryDirectory() as tmp:
    binary = Path(tmp) / "chaski-relay"
    subprocess.run(["go", "build", "-o", str(binary), "./cmd/chaski-relay"], cwd=relay, check=True)
    subprocess.run(
        ["go", "test", "-race", "./internal/peer", "-run", "^TestRealRelayPair$", "-count=1", "-v"],
        cwd=root,
        env=dict(os.environ, CHASKI_RELAY_BIN=str(binary)),
        check=True,
    )
