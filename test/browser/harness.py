"""Runs the built Chaski binary for browser tests: a temporary home, database, model gateway, and optional relay."""
from __future__ import annotations

import json
import os
import secrets
import shutil
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
from dataclasses import dataclass
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def free_port() -> int:
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def build_binaries(dest: Path) -> "Binaries":
    if not (ROOT / "web" / "dist" / "index.html").is_file():
        raise RuntimeError("build the web UI first: cd web && npm ci && npm run build")
    dest.mkdir(parents=True, exist_ok=True)
    commands = {
        "chaski": "./cmd/chaski",
        "gateway": "./test/browser/gateway",
        "fakerelay": "./test/browser/fakerelay",
        "testdb": "./test/browser/testdb",
    }
    for name, package in commands.items():
        subprocess.run(
            ["go", "build", "-o", str(dest / name), package],
            cwd=ROOT,
            check=True,
        )
    return Binaries(dest)


@dataclass(frozen=True)
class Binaries:
    directory: Path

    def path(self, name: str) -> Path:
        return self.directory / name


class Stack:
    """One isolated Chaski server and its helpers."""

    def __init__(
        self,
        binaries: Binaries,
        *,
        scenario: str | None = None,
        relay: bool = False,
        plugins: tuple[str | Path, ...] = (),
    ) -> None:
        self.binaries = binaries
        self._tmp = tempfile.TemporaryDirectory(prefix="chaski-browser-")
        self.root = Path(self._tmp.name)
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.logs = self.root / "logs"
        self.logs.mkdir()
        self.home = self.root / "home"
        self.home.mkdir()
        for plugin in plugins:
            source = plugin if isinstance(plugin, Path) else ROOT / "plugins" / plugin
            shutil.copytree(source, self.home / "plugins" / source.name)
        self.processes: list[subprocess.Popen] = []
        self.auth_token = secrets.token_urlsafe(24)
        self.gateway_url: str | None = None
        self.relay_url: str | None = None
        self.relay_fingerprint: str | None = None
        self.db_name: str | None = None

        try:
            admin = os.environ.get("TEST_DATABASE_URL")
            if not admin:
                raise RuntimeError("TEST_DATABASE_URL is not set")
            dsn = subprocess.run(
                [str(binaries.path("testdb")), "create"],
                env=dict(os.environ, TEST_DATABASE_URL=admin),
                check=True,
                capture_output=True,
                text=True,
            ).stdout.strip()
            self.dsn = dsn
            self.db_name = urllib.parse.urlparse(dsn).path.lstrip("/")

            if scenario:
                gateway = self._start_helper("gateway", ["-scenario", scenario])
                self.gateway_url = gateway["url"]
            if relay:
                helper = self._start_helper("fakerelay", [])
                self.relay_url = helper["url"]
                self.relay_fingerprint = helper["fingerprint"]

            fake_bin = self.root / "path"
            fake_bin.mkdir()
            fake_pi = fake_bin / "pi"
            fake_pi.write_text("#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo \"pi browser-test\"; exit 0; fi\nexit 1\n")
            fake_pi.chmod(0o755)

            model = "test-model"
            env_lines = {
                "DATABASE_URL": self.dsn,
                "LITELLM_BASE_URL": self.gateway_url or "http://127.0.0.1:9",
                "LITELLM_MODEL": model,
                "LITELLM_API_KEY": "browser-test-key",
                "AUTH_TOKEN": self.auth_token,
            }
            env_file = self.home / ".env"
            env_file.write_text("".join(f"{k}={v}\n" for k, v in env_lines.items()))
            env_file.chmod(0o600)

            self.port = free_port()
            self.base = f"http://127.0.0.1:{self.port}"
            env = {
                "PATH": f"{fake_bin}:{os.environ.get('PATH', '')}",
                "HOME": str(self.root),
                "CHASKI_LISTEN_ADDR": f"127.0.0.1:{self.port}",
            }
            # .env is the only source of the server's secrets; the child environment above carries none of them.
            self._start_process("chaski", [str(binaries.path("chaski")), "-home", str(self.home)], env=env)
            self._wait_ready()
        except BaseException:
            self.close()
            raise

    def _start_process(self, name: str, command: list[str], *, env: dict[str, str] | None = None):
        with open(self.logs / f"{name}.log", "w") as log:
            stdout = subprocess.PIPE if name in ("gateway", "fakerelay") else log
            process = subprocess.Popen(
                command,
                stdout=stdout,
                stderr=log,
                text=True,
                env=env,
                cwd=str(self.root),
            )
        self.processes.append(process)
        return process

    def _start_helper(self, name: str, args: list[str]) -> dict:
        process = self._start_process(name, [str(self.binaries.path(name)), *args])
        assert process.stdout is not None
        line = process.stdout.readline()
        if not line:
            raise RuntimeError(f"{name} did not start:\n{self.log_tail(name)}")
        return json.loads(line)

    def _wait_ready(self) -> None:
        deadline = time.monotonic() + 20
        last = None
        while time.monotonic() < deadline:
            chaski = self.processes[-1]
            if chaski.poll() is not None:
                raise RuntimeError(f"chaski exited with {chaski.returncode}:\n{self.log_tail('chaski')}")
            try:
                with urllib.request.urlopen(self.base + "/api/auth/status", timeout=1) as response:
                    if response.status == 200:
                        return
            except Exception as exc:  # noqa: BLE001 - startup races are expected
                last = exc
            time.sleep(0.1)
        raise RuntimeError(f"chaski did not become ready ({last}):\n{self.log_tail('chaski')}")

    def log_tail(self, name: str, lines: int = 80) -> str:
        path = self.logs / f"{name}.log"
        if not path.is_file():
            return ""
        return "".join(path.read_text(errors="replace").splitlines(keepends=True)[-lines:])

    def login(self, context) -> None:
        response = context.request.post(
            self.base + "/api/auth/login",
            data={"token": self.auth_token},
            headers={"Origin": self.base},
        )
        if not response.ok:
            raise AssertionError(f"login failed: {response.status} {response.text()}")

    def close(self) -> None:
        for process in reversed(self.processes):
            if process.poll() is None:
                process.terminate()
        for process in reversed(self.processes):
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=5)
        if self.db_name:
            try:
                subprocess.run(
                    [str(self.binaries.path("testdb")), "drop", self.db_name],
                    env=dict(os.environ, TEST_DATABASE_URL=os.environ.get("TEST_DATABASE_URL", "")),
                    check=False,
                    capture_output=True,
                )
            except Exception:  # noqa: BLE001 - cleanup must not mask a test failure
                pass
            self.db_name = None
        self._tmp.cleanup()


def eventually(check, *, timeout: float = 15, interval: float = 0.1, message: str = "condition"):
    deadline = time.monotonic() + timeout
    last = None
    while time.monotonic() < deadline:
        last = check()
        if last:
            return last
        time.sleep(interval)
    raise AssertionError(f"timed out waiting for {message}; last result: {last!r}")
