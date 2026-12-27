"""Run with TEST_DATABASE_URL pointing at a disposable PostgreSQL admin database.

Uses the sibling chaski-enterprise checkout (its vendored chaski-relay supplies the relay). The Go overlay
adds a test to Enterprise's existing test package without editing its checkout.
"""
import json
import os
from pathlib import Path
import subprocess
import tempfile

here = Path(__file__).resolve().parent
root = here.parents[1]
enterprise = root.parent / "chaski-enterprise"
if not os.getenv("TEST_DATABASE_URL"):
    raise SystemExit("Set TEST_DATABASE_URL to a disposable PostgreSQL admin database")
with tempfile.TemporaryDirectory() as work:
    overlay = Path(work) / "overlay.json"
    target = enterprise / "internal/relay/chaski_workspace_smoke_test.go"
    overlay.write_text(json.dumps({"Replace": {str(target): str(here / "enterprise.go.in")}}))
    subprocess.run(["go", "test", "-overlay", str(overlay), "-v", "-count=1",
                    "-run", "^TestWorkspaceBridge$", "./internal/relay"], cwd=enterprise,
                   env=dict(os.environ, SMOKE_CHASKI=str(root)), check=True)
