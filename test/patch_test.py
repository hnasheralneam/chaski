"""Run the installer's generated host updater with local release and service fixtures."""
import hashlib
import os
import pathlib
import subprocess
import tempfile
import unittest

SCRIPT = (pathlib.Path(__file__).resolve().parents[1] / "install.sh").read_text().split("<<'PATCH'\n")[1].split("\nPATCH\n")[0]
POLICY = "CHASKI_AUTO_PATCH=yes\nCHASKI_CHANNEL=release\nCHASKI_UPDATE_CHECKS=yes\nCHASKI_PIN=\n"


class PatchTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = pathlib.Path(tmp.name)
        (self.root / "data").mkdir()
        (self.root / "patch").write_text(SCRIPT)
        (self.root / "data/.env").write_text(POLICY)
        (self.root / ".env").write_text(POLICY)
        self.program("chaski", 'echo v1.2.4')
        self.program("systemctl", '''
echo "$*" >>actions
if [ "$2" = restart ] && [ -e fail ]; then rm fail; exit 1; fi
''')
        self.program("curl", '''
case "$2" in
  */SHA256SUMS)
    sha256sum candidate | sed "s/candidate/chaski-linux-$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')/" >"$4" ;;
  */chaski-linux-*) cp candidate "$4" ;;
  *) echo '{"required":true}' ;;
esac
''')
        self.program("candidate", 'echo chaski v1.2.4')
        self.program("docker", '''
echo "$*" >>actions
case "$*" in
  "compose exec -T --user chaski chaski chaski --latest-patch") echo v1.2.4 ;;
  "image inspect"*"chaski:1.2.4") echo ghcr.io/hnasheralneam/chaski@sha256:new ;;
  "image inspect"*) echo ghcr.io/hnasheralneam/chaski@sha256:old ;;
  "run "*) echo chaski v1.2.4 ;;
  "compose ps"*) echo container ;;
  "inspect "*) echo id ;;
  "compose up"*) if [ -e fail ]; then rm fail; exit 1; fi ;;
  "compose exec -T --user chaski chaski chaski --version") echo chaski v1.2.4 ;;
  "compose exec"*"sed -n"*) cat choice 2>/dev/null || true ;;
  "compose exec"*) cat >data/.update-result ;;
esac
''')

    def program(self, name, body):
        file = self.root / name
        file.write_text("#!/bin/sh\nset -eu\n" + body + "\n")
        file.chmod(0o755)

    def patch(self, mode="direct", want=0):
        result = subprocess.run(["sh", "patch", mode, "test", "url", str(self.root / "chaski")],
                                cwd=self.root, env=dict(os.environ, PATH=f"{self.root}:/usr/bin:/bin"),
                                stdin=subprocess.DEVNULL, capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, want, result.stdout + result.stderr)

    def test_installer_policy(self):
        self.program("pi", "exit 0")
        self.program("node", "echo 22")
        self.program("systemctl", "exit 0")
        self.program("curl", 'cp "${2#file://}" "$4"')
        asset = self.root / ("chaski-linux-" + {"x86_64": "amd64", "aarch64": "arm64"}[os.uname().machine])
        asset.write_bytes((self.root / "candidate").read_bytes())
        (self.root / "SHA256SUMS").write_text(f"{hashlib.sha256(asset.read_bytes()).hexdigest()}  {asset.name}\n")
        folder = self.root / "installation"
        env = dict(os.environ, HOME=str(self.root), PATH=f"{self.root}:" + os.environ["PATH"],
                   CHASKI_MODE="direct", CHASKI_DATABASE_URL="postgres://localhost/chaski",
                   CHASKI_DIR=str(folder), CHASKI_INSTALL_DIR=str(self.root / "bin"),
                   CHASKI_DOWNLOAD_URL=self.root.as_uri(), CHASKI_START="no", CHASKI_DESKTOP="no",
                   CHASKI_PORT="19251", CHASKI_VERSION="v1.2.4")
        installer = pathlib.Path(__file__).resolve().parents[1] / "install.sh"
        for version, expected in [("v1.2.4", "v1.2.4"), ("", "v1.2.4"), ("latest", "")]:
            env["CHASKI_VERSION"] = version
            result = subprocess.run(["sh", str(installer)], env=env, cwd=self.root, text=True,
                                    capture_output=True, timeout=15, start_new_session=True)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            settings = (folder / "data/.env").read_text()
            self.assertIn("CHASKI_AUTO_PATCH=no", settings)
            self.assertIn(f"CHASKI_PIN={expected}\n", settings)

    def install(self, **extra):
        """Runs the installer with the programs of the test, and returns the settings of the installation."""
        env = {k: v for k, v in os.environ.items() if not k.startswith(("CHASKI_", "COMPOSE_"))}
        env.update(HOME=str(self.root), XDG_CONFIG_HOME=str(self.root / "config"), PATH=f"{self.root}:" + os.environ["PATH"],
                   CHASKI_DIR=str(self.root / "installation"), CHASKI_DESKTOP="no", CHASKI_PORT="19252", CHASKI_WAIT="5", **extra)
        installer = pathlib.Path(__file__).resolve().parents[1] / "install.sh"
        result = subprocess.run(["sh", str(installer)], env=env, cwd=self.root, text=True, stdin=subprocess.DEVNULL,
                                capture_output=True, timeout=20, start_new_session=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        file = self.root / "installation" / ("data/.env" if extra["CHASKI_MODE"] == "direct" else ".env")
        return dict(line.split("=", 1) for line in file.read_text().splitlines() if "=" in line)

    def timers(self):
        return list((self.root / "config").rglob("*-patch.timer"))

    def test_installer_container_updater(self):
        """A container gets a timer that waits for the choice in Chaski's settings."""
        self.program("systemctl", 'echo "$*" >>actions; case "$*" in *enable*) [ ! -e broken ] ;; esac')
        self.program("loginctl", "echo Linger=yes")
        self.program("curl", """echo '{"required":true}'""")
        self.program("docker", f'echo "$*" >>"{self.root}/actions"' + """
case "$*" in
  "volume inspect"*|"ps "*) exit 1 ;;
  *"config --services") echo chaski; echo postgres ;;
esac
""")
        options = dict(CHASKI_MODE="container", CHASKI_ENGINE="docker")
        (self.root / "broken").touch()
        self.assertEqual(self.install(**options)["CHASKI_HOST_UPDATER"], "no")
        (self.root / "broken").unlink()
        settings = self.install(**options)
        self.assertEqual((settings["CHASKI_HOST_UPDATER"], settings["CHASKI_AUTO_PATCH"]), ("yes", "no"))
        self.assertEqual(len(self.timers()), 1)
        actions = self.root / "actions"
        self.assertNotIn("sed -i", actions.read_text())
        settings = self.install(CHASKI_AUTO_PATCH="yes", **options)
        self.assertEqual((settings["CHASKI_HOST_UPDATER"], settings["CHASKI_AUTO_PATCH"]), ("yes", "yes"))
        self.assertIn("sed -i", actions.read_text())
        settings = self.install(CHASKI_VERSION="v1.2.3", **options)
        self.assertEqual((settings["CHASKI_HOST_UPDATER"], settings["CHASKI_AUTO_PATCH"]), ("no", "no"))
        self.assertIn("disable --now", actions.read_text())

    def test_installer_keeps_choice_of_direct(self):
        """Patches turned on in Chaski's settings add no timer and no service to a direct installation."""
        self.program("pi", "exit 0")
        self.program("node", "echo 22")
        self.program("systemctl", "exit 0")
        self.program("curl", 'cp "${2#file://}" "$4"')
        asset = self.root / ("chaski-linux-" + {"x86_64": "amd64", "aarch64": "arm64"}[os.uname().machine])
        asset.write_bytes((self.root / "candidate").read_bytes())
        (self.root / "SHA256SUMS").write_text(f"{hashlib.sha256(asset.read_bytes()).hexdigest()}  {asset.name}\n")
        options = dict(CHASKI_MODE="direct", CHASKI_DATABASE_URL="postgres://localhost/chaski", CHASKI_START="no",
                       CHASKI_INSTALL_DIR=str(self.root / "bin"), CHASKI_DOWNLOAD_URL=self.root.as_uri())
        self.assertEqual(self.install(**options)["CHASKI_HOST_UPDATER"], "no")
        file = self.root / "installation/data/.env"
        file.write_text(file.read_text().replace("CHASKI_AUTO_PATCH=no", "CHASKI_AUTO_PATCH=yes"))
        settings = self.install(**options)
        self.assertEqual((settings["CHASKI_HOST_UPDATER"], settings["CHASKI_AUTO_PATCH"]), ("no", "yes"))
        self.assertEqual(list((self.root / "config").rglob("*")), [])

    def test_direct(self):
        self.patch()
        self.assertEqual((self.root / "chaski").read_bytes(), (self.root / "candidate").read_bytes())

    def test_download_failure(self):
        (self.root / "candidate").unlink()
        self.patch(want=1)
        self.assertNotIn("restart", (self.root / "actions").read_text())

    def test_direct_rollback(self):
        old = (self.root / "chaski").read_bytes()
        (self.root / "fail").touch()
        self.patch(want=1)
        self.assertEqual((self.root / "chaski").read_bytes(), old)
        self.assertEqual((self.root / "actions").read_text().count("restart"), 2)

    def test_compose(self):
        self.patch("container")
        self.assertIn("@sha256:new", (self.root / ".env").read_text())

    def test_podman(self):
        (self.root / ".env").write_text(POLICY + "CHASKI_ENGINE=podman\n")
        (self.root / "docker").rename(self.root / "engine")
        self.program("docker", "echo docker must not be used >&2; exit 1")
        self.program("podman", 'exec ./engine "$@"')
        self.program("compose", 'exec ./engine compose "$@"')
        self.patch("container")
        self.assertIn("@sha256:new", (self.root / ".env").read_text())

    def test_compose_rollback(self):
        (self.root / "fail").touch()
        self.patch("container", 1)
        self.assertIn("@sha256:old", (self.root / ".env").read_text())

    def test_disabled_or_pinned(self):
        for setting in ("AUTO_PATCH=no", "PIN=v1.2.3", "CHANNEL=git", "UPDATE_CHECKS=no"):
            name = setting.split("=")[0]
            lines = [line for line in POLICY.splitlines() if not line.startswith(f"CHASKI_{name}=")]
            (self.root / "data/.env").write_text("\n".join(lines + ["CHASKI_" + setting]) + "\n")
            self.patch()
            self.assertFalse((self.root / "actions").exists())

    def test_choice_in_container(self):
        """What Chaski's settings page saved in the container wins over the installer's choice."""
        updated = lambda: "@sha256:new" in (self.root / ".env").read_text()
        (self.root / "choice").write_text("no\n")
        self.patch("container")
        self.assertFalse(updated())
        (self.root / ".env").write_text(POLICY.replace("AUTO_PATCH=yes", "AUTO_PATCH=no"))
        (self.root / "choice").write_text("")
        self.patch("container")
        self.assertFalse(updated())
        (self.root / "choice").write_text("yes\n")
        self.patch("container")
        self.assertTrue(updated())

    def test_lock(self):
        import fcntl
        with (self.root / ".patch.lock").open("w") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            self.patch()
            self.assertFalse((self.root / "actions").exists())


if __name__ == "__main__":
    unittest.main()
