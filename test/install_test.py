#!/usr/bin/env python3
"""Tests install.sh for real, with containers of its own that it removes at the end. Linux, rootless Podman, and Pi are needed,
and Docker for legacy_docker.

    podman build -t chaski-insttest:local .
    python3 test/install_test.py chaski-insttest:local [desktop image]

ONLY=refusals,direct runs just these. legacy_docker is skipped where Docker lacks the image.
"""
import hashlib, http.server, json, os, pathlib, pty, re, select, shutil, signal, socket, subprocess, sys, tempfile
import threading, time, traceback, fcntl, termios, urllib.request, functools
from concurrent.futures import ThreadPoolExecutor

IMAGE = sys.argv[1]
ENGINE = "podman"
# The desktop's own image if given. Any image that keeps running will do to test the script.
DESKTOP = sys.argv[2] if len(sys.argv) > 2 else "postgres:17-alpine"
REAL_DESKTOP = len(sys.argv) > 2
SCRIPT = pathlib.Path(__file__).resolve().parent.parent / "install.sh"
ROOT = pathlib.Path(tempfile.mkdtemp(prefix="chaski-install-"))
RUN = f"chaski-insttest-{os.getpid()}"
DATA_HOME = os.environ.get("XDG_DATA_HOME", os.path.expanduser("~/.local/share"))
DOCKER_CONFIG = os.environ.get("DOCKER_CONFIG", os.path.expanduser("~/.docker"))


def sh(*cmd, **kw):
    return subprocess.run(cmd, capture_output=True, text=True, **kw)


class Home:
    """A home folder with its own project name, so that scenarios can run side by side."""

    def __init__(self, name, port):
        self.path, self.port, self.project = ROOT / name, port, f"{RUN}-{name}"
        self.path.mkdir()
        (self.path / "bin").mkdir()
        # The real ones would change the account of whoever runs this.
        self.stub("systemctl", "exit 1")
        self.stub("loginctl", "echo Linger=yes")
        self.stub("sudo", "exit 1")

    def env(self, **extra):
        env = {k: v for k, v in os.environ.items() if not re.match(r"CHASKI_|LITELLM_|COMPOSE_|AUTH_TOKEN|DATABASE_URL", k)}
        env.update(HOME=str(self.path), DOCKER_CONFIG=DOCKER_CONFIG, XDG_DATA_HOME=DATA_HOME, # where Podman keeps its images
                   CHASKI_IMAGE=IMAGE, CHASKI_DESKTOP_IMAGE=DESKTOP, CHASKI_PROJECT=self.project,
                   CHASKI_DOWNLOAD_URL=DOWNLOADS, CHASKI_INSTALL_DIR=str(self.path / "bin"), CHASKI_WAIT="60", NO_COLOR="1", CHASKI_PI_URL=DOWNLOADS, CHASKI_COMPOSE_URL=DOWNLOADS,
                   PATH=f"{self.path}/stubs:{os.environ['PATH']}")
        env.update(extra)
        return {k: v for k, v in env.items() if v is not None}

    def stub(self, name, body):
        """Puts a program of the test ahead of the real one."""
        folder = self.path / "stubs"
        folder.mkdir(exist_ok=True)
        (folder / name).write_text("#!/bin/sh\n" + body + "\n")
        (folder / name).chmod(0o755)
        return f"{folder}:{os.environ['PATH']}"

    def without(self, *names):
        """A PATH that lacks these programs."""
        tools = self.path / "tools"
        shutil.rmtree(tools, ignore_errors=True)
        tools.mkdir()
        for folder in os.environ["PATH"].split(":") + ["/usr/bin", "/bin"]:
            for f in (os.listdir(folder) if os.path.isdir(folder) else []):
                if f not in names and not (tools / f).is_symlink():
                    (tools / f).symlink_to(os.path.join(folder, f))
        return f"{self.path}/stubs:{tools}"

    def piped(self, cwd=None, **extra):
        """curl | sh without any terminal."""
        r = subprocess.run(["sh"], input=SCRIPT.read_text(), capture_output=True, text=True, env=self.env(**extra),
                           cwd=cwd or self.path, start_new_session=True, timeout=150)
        return r.returncode, r.stdout + r.stderr

    def typed(self, answers, until=None, **extra):
        """curl | sh on a terminal: the script on stdin, and (prompt, answer) pairs typed as the prompts appear."""
        master, slave = pty.openpty()

        def controlling():
            os.setsid()
            fcntl.ioctl(slave, termios.TIOCSCTTY, 0)
        p = subprocess.Popen(["sh"], stdin=subprocess.PIPE, stdout=slave, stderr=slave, env=self.env(**extra), cwd=self.path, preexec_fn=controlling)
        os.close(slave)
        threading.Thread(target=lambda: (p.stdin.write(SCRIPT.read_bytes()), p.stdin.close()), daemon=True).start()
        out, seen, answers, end = "", 0, list(answers), time.time() + 150
        while time.time() < end:
            if select.select([master], [], [], 0.2)[0]:
                try:
                    data = os.read(master, 4096)
                except OSError:
                    break
                if not data:
                    break
                out += data.decode(errors="replace")
            if answers and answers[0][0] in out[seen:]:
                seen = len(out)
                os.write(master, (answers.pop(0)[1] + "\n").encode())
            if until and until in out:
                time.sleep(1)
                self.while_running(out)
                os.write(master, b"\x03")  # Ctrl+C
                until = None
        try:
            code = p.wait(timeout=20)
        except subprocess.TimeoutExpired:
            os.killpg(p.pid, signal.SIGKILL)
            raise AssertionError(f"still running:\n{out[-6000:]}")
        os.close(master)
        assert not answers, f"never asked: {answers}\n{out}"
        return code, out.replace("\r\n", "\n")

    def while_running(self, out):
        self.sign_in(token_in(out))

    def status(self, token=None):
        req = urllib.request.Request(f"http://127.0.0.1:{self.port}/api/auth/status", headers={"Authorization": f"Bearer {token}"} if token else {})
        return json.load(urllib.request.urlopen(req, timeout=5))

    def sign_in(self, token):
        assert self.status() == {"required": True, "authorized": False}
        assert self.status(token)["authorized"], "the printed token does not work"


def token_in(out):
    return re.search(r"Sign-in token:\s+([0-9a-f]{48})", out)[1]


def has(out, *texts):
    for t in texts:
        assert t in out, f"missing {t!r} in:\n{out}"


def private(path):
    assert path.stat().st_mode & 0o777 == 0o600, oct(path.stat().st_mode)


def container():
    h = Home("container", 19110)
    # The caller's own variables must not get into the installation.
    code, out = h.piped(CHASKI_PORT="19110", AUTH_TOKEN="from-the-shell", LITELLM_MODEL="stray")
    assert code == 0, out
    has(out, "Open:           http://localhost:19110")
    token, folder = token_in(out), h.path / "chaski"
    h.sign_in(token)
    private(folder / ".env")
    ports = sh(ENGINE, "ps", "--filter", f"label=com.docker.compose.project={h.project}", "--format", "{{.Names}} {{.Ports}}").stdout
    assert "127.0.0.1:19110->" in ports and not re.search(r"->5432", ports), ports
    settings = urllib.request.Request("http://127.0.0.1:19110/api/config/settings", headers={"Authorization": f"Bearer {token}"})
    assert json.load(urllib.request.urlopen(settings))["settings"]["models"] == {}

    # Data and a changed .env survive an upgrade; a changed compose file is kept aside.
    create = urllib.request.Request("http://127.0.0.1:19110/api/wiki/keepsake", data=b'{"content":"still here"}', method="PUT",
                                    headers={"Authorization": f"Bearer {token}", "Content-Type": "application/json"})
    urllib.request.urlopen(create)
    env = folder / ".env"
    env.write_text(env.read_text().replace("19110", "19111") + "MINE=1\n")
    kept = env.read_bytes()
    compose = folder / "docker-compose.yml"
    compose.write_text(compose.read_text() + "# mine\n")
    code, out = h.piped(CHASKI_PORT="19119")
    assert code == 0, out
    has(out, "Upgrading the container installation", "http://localhost:19111", "docker-compose.yml.bak")
    assert env.read_bytes() == kept and "Sign-in token:" not in out and "# mine" in (folder / "docker-compose.yml.bak").read_text()
    private(env)
    h.port = 19111
    h.sign_in(token)
    page = urllib.request.Request("http://127.0.0.1:19111/api/wiki/keepsake", headers={"Authorization": f"Bearer {token}"})
    assert b"still here" in urllib.request.urlopen(page).read()

    code, out = h.piped(CHASKI_MODE="direct")
    assert code == 1 and "already holds a container installation" in out, out
    code, out = h.piped(CHASKI_DIR=str(h.path / "second"), CHASKI_PORT="19112")
    assert code == 1 and "already exist" in out and not (h.path / "second").exists(), out


def container_on_terminal():
    h = Home("terminal", 19121)
    with socket.socket() as s:
        s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        s.bind(("127.0.0.1", 19120))
        s.listen()
        code, out = h.typed([("19120 is in use", "9"), ("number from 1 to 6", "3"), ("Port:", "nonsense"), ("number from 1 to 65535", "3"), ("Port:", "19121"),
                             ("or q to stop", "4"), ("any machine on your network", "")], CHASKI_PORT="19120")
    assert code == 0, out
    has(out, "Other machines can connect, without encryption")
    assert "http://localhost" not in out, out
    address = re.search(r"Open:\s+http://([\d.]+):19121", out)[1]
    assert "required" in urllib.request.urlopen(f"http://{address}:19121/api/auth/status").read().decode()
    h.sign_in(token_in(out))
    # An upgrade has no questions.
    code, out = h.typed([])
    assert code == 0 and "or q to stop" not in out, out
    # Nothing is left behind when the plan is not accepted.
    q = Home("quits", 19122)
    code, out = q.typed([("or q to stop", "q")], CHASKI_PORT="19122")
    assert code == 1 and "was not installed" in out and not (q.path / "chaski").exists(), out


def container_fails():
    h = Home("fails", 19130)
    # An image that is not Chaski starts and says something, but never answers.
    code, out = h.piped(CHASKI_PORT="19130", CHASKI_IMAGE="postgres:17-alpine", CHASKI_WAIT="6")
    assert code == 1, out
    has(out, "Its latest messages", "chaski: not found", "not answering on port 19130", "Run this script again to continue")
    folder = h.path / "chaski"
    assert (folder / ".installing").exists()
    token = re.search(r"AUTH_TOKEN=(\w+)", (folder / ".env").read_text())[1]
    # On a terminal it can be tried again on the spot, and another run continues with the same settings and token.
    code, out = h.typed([("Continue installing", ""), ("to try again", ""), ("to try again", "q")], CHASKI_IMAGE="postgres:17-alpine", CHASKI_WAIT="3")
    assert code == 1 and "Your choices are saved" in out, out
    code, out = h.piped()
    assert code == 0 and token_in(out) == token and not (folder / ".installing").exists(), out
    h.sign_in(token)


def service_env(h, service, name):
    found = sh(ENGINE, "ps", "-q", "--filter", f"label=com.docker.compose.project={h.project}", "--filter", f"label=com.docker.compose.service={service}").stdout.split()
    return re.search(rf"^{name}=(.*)$", sh(ENGINE, "exec", found[0], "env").stdout, re.M)[1] if found else None


def desktop_runs(h, folder):
    """Waits for what goes on in the background after the script has ended."""
    log = folder / "desktop.log"
    for _ in range(90):
        if "The desktop is running." in log.read_text():
            break
        time.sleep(1)
    else:
        raise AssertionError(log.read_text())
    settings = dict(line.split("=", 1) for line in (folder / ".env").read_text().splitlines() if "=" in line and line[0] != "#")
    assert settings["COMPOSE_PROFILES"] == "desktop", settings
    private(folder / ".env")
    networks = sh(ENGINE, "network", "inspect", f"{h.project}_desktop", "--format", "{{range .Containers}}{{.Name}} {{end}}").stdout
    assert "desktop" in networks and "postgres" not in networks, networks
    return settings


def desktop():
    h = Home("desktop", 19170)
    # Added to an installation that has none, with a password so that the stand-in image keeps running.
    code, out = h.piped(CHASKI_PORT="19170")
    folder = h.path / "chaski"
    assert code == 0 and not (folder / "desktop.log").exists(), out
    if not REAL_DESKTOP:
        (folder / "docker-compose.override.yml").write_text("services: {desktop: {environment: {POSTGRES_PASSWORD: x}}}\n")
    before = (folder / ".env").read_text()
    code, out = h.piped(CHASKI_DESKTOP="yes", DESKTOP_TOKEN="from-the-shell")
    assert code == 0, out
    has(out, "downloaded in the background", "approve the Desktop plugin's addresses")
    settings = desktop_runs(h, folder)
    assert (folder / ".env").read_text().startswith(before) and len(settings["DESKTOP_TOKEN"]) == 48
    assert service_env(h, "chaski", "DESKTOP_TOKEN") == settings["DESKTOP_TOKEN"]
    assert service_env(h, "chaski", "DESKTOP_URL") == "http://desktop:9000"
    assert re.fullmatch(r"ws://localhost:\d+", settings["DESKTOP_VIEW_URL"]), settings
    # An upgrade keeps it as it is.
    kept = (folder / ".env").read_bytes()
    code, out = h.piped()
    assert code == 0 and (folder / ".env").read_bytes() == kept, out
    desktop_runs(h, folder)


def desktop_direct():
    h = Home("deskdirect", 19180)
    folder = h.path / "chaski"
    code, out = h.piped(CHASKI_MODE="direct", CHASKI_PORT="19180")
    assert code == 0, out
    if not REAL_DESKTOP:
        (folder / "docker-compose.override.yml").write_text("services: {desktop: {environment: {POSTGRES_PASSWORD: x}}}\n")
    kept = (folder / "data/.env").read_text()
    database = re.search(r'"127.0.0.1:\d+:5432"', (folder / "docker-compose.yml").read_text())[0]
    code, out = h.piped(CHASKI_DESKTOP="yes")
    assert code == 0 and database in (folder / "docker-compose.yml").read_text(), out
    settings = desktop_runs(h, folder)
    data = (folder / "data/.env").read_text()
    private(folder / "data/.env")
    assert data.startswith(kept) and f"DESKTOP_TOKEN={settings['DESKTOP_TOKEN']}\n" in data, data
    assert f"DESKTOP_URL=http://127.0.0.1:{settings['DESKTOP_PORT']}\n" in data and "AUTH_TOKEN" not in (folder / ".env").read_text(), data
    assert (folder / "projects").stat().st_uid == os.getuid()

    # A compose file of someone else is left alone.
    other = Home("deskother", 19181)
    (other.path / "data").mkdir()
    (other.path / "data/config.yaml").write_text("server: {}\n")
    (other.path / "docker-compose.yml").write_text("services: {}\n")
    code, out = other.piped(CHASKI_DESKTOP="yes")
    assert code == 1 and "not from this script" in out and (other.path / "docker-compose.yml").read_text() == "services: {}\n", out


def refusals():
    h = Home("refusals", 19140)
    with socket.socket() as s:
        s.bind(("127.0.0.1", 19140))
        s.listen()
        code, out = h.piped(CHASKI_PORT="19140")
        assert code == 1 and "Set CHASKI_PORT" in out, out
    for extra, text in [({"CHASKI_PORT": "99999"}, "CHASKI_PORT must be"), ({"CHASKI_MODE": "vm"}, "CHASKI_MODE must be"),
                        ({"CHASKI_PORT": "19141", "CHASKI_LAN": "perhaps"}, "CHASKI_LAN must be")]:
        code, out = h.piped(**extra)
        assert code == 1 and text in out, out
    no_podman = h.without("podman")
    code, out = h.piped(PATH=no_podman)
    assert code == 1 and "set CHASKI_MODE=direct" in out, out
    code, out = h.piped(PATH=no_podman, CHASKI_MODE="direct", CHASKI_PORT="19141")
    assert code == 1 and "set CHASKI_DATABASE_URL" in out, out
    code, out = h.piped(PATH=no_podman, CHASKI_MODE="container")
    assert code == 1 and "Podman is not installed" in out, out
    code, out = h.piped(PATH=h.stub("podman", "echo podman version 3.4.4"), CHASKI_YES="yes")
    assert code == 1 and "older than 4.0" in out and "CHASKI_ENGINE=docker" in out, out
    (h.path / "stubs/podman").unlink()
    code, out = h.piped(CHASKI_PORT="80")
    assert code == 1 and "reserved for root" in out, out
    assert not (h.path / "chaski").exists()
    (h.path / "chaski").mkdir()
    (h.path / "chaski" / "notes.txt").write_text("mine")
    code, out = h.piped(CHASKI_PORT="19141")
    assert code == 1 and "not a Chaski installation" in out and len(list((h.path / "chaski").iterdir())) == 1, out

    # Only the basic programs: what else is needed gets listed, and nothing is installed.
    bare = h.path / "bare"
    bare.mkdir()
    for c in "sh uname mktemp od tr sed awk cat ls sort wget curl ss cut cksum id wc rm tail".split():
        if shutil.which(c):
            (bare / c).symlink_to(shutil.which(c))
    code, out = h.piped(PATH=str(bare), CHASKI_MODE="direct", CHASKI_DATABASE_URL="postgres://localhost/chaski", CHASKI_DIR=str(h.path / "new"))
    assert code == 1 and "missing here: git bash tar gzip ripgrep" in out and not (h.path / "new").exists(), out


def direct():
    h = Home("direct", 19150)
    # On a terminal, with PostgreSQL in Docker, up to a running Chaski that Ctrl+C stops.
    code, out = h.typed([("or q to stop", "1"), ("PostgreSQL in a container", "")], until="chaski listening on", CHASKI_PORT="19150", CHASKI_START="yes")
    has(out, "not a sandbox", "http://localhost:19150", "PostgreSQL in a container")
    env = h.path / "chaski/data/.env"
    private(env)
    kept, token = env.read_bytes(), token_in(out)
    dsn = re.search(r"DATABASE_URL=(\S+)", kept.decode())[1]

    # Upgrade: only the program changes.
    binary = h.path / "bin/chaski"
    binary.write_text("old")
    compose = (h.path / "chaski/docker-compose.yml").read_bytes()
    code, out = h.piped()
    assert code == 0 and binary.stat().st_size > 1e6, out
    has(out, "Upgrading the direct installation", "restart it", "http://localhost:19150")
    assert env.read_bytes() == kept and token not in out and (h.path / "chaski/docker-compose.yml").read_bytes() == compose

    # An installation from before this script asked questions is found in the current folder.
    old = h.path / "older"
    (old / "data").mkdir(parents=True)
    (old / "data/config.yaml").write_text("server: {}\n")
    shutil.move(h.path / "chaski", h.path / "aside")
    code, out = h.piped(cwd=old)
    assert code == 0 and [f.name for f in (old / "data").iterdir()] == ["config.yaml"], out
    has(out, f"Found an installation in {old}/data")
    code, out = h.piped(cwd=old, CHASKI_MODE="container", CHASKI_PORT="0")
    assert code == 1 and "Found an installation" not in out and "CHASKI_PORT must be" in out, out

    # A database of one's own, and no Docker.
    own = Home("own", 19151)
    old_podman = own.stub("podman", "echo podman version 3.4.4")
    code, out = own.typed([("Open from", "1"), ("too old for Chaski", "7"), ("Address, as in", dsn), ("chaski:***@", "")],
                          until="chaski listening on", CHASKI_PORT="19151", CHASKI_START="yes", PATH=old_podman)
    assert not (own.path / "chaski/docker-compose.yml").exists()

    # Pi cannot be downloaded: once it can, another run continues. None of this needs Node.js.
    pi = Home("nopi", 19152)
    path = pi.without("pi", "npm", "node")
    code, out = pi.piped(PATH=path, CHASKI_PI_URL=f"{DOWNLOADS}/none", CHASKI_MODE="direct", CHASKI_PORT="19152", CHASKI_DATABASE_URL=dsn, CHASKI_START="yes")
    assert code == 1, out
    has(out, "Could not download", "Run this script again to continue")
    token = re.search(r"AUTH_TOKEN=(\w+)", (pi.path / "chaski/data/.env").read_text())[1]
    code, out = pi.piped(PATH=path)
    assert code == 0 and token_in(out) == token and dsn in (pi.path / "chaski/data/.env").read_text(), out
    assert "runtime/bin" in (pi.path / "chaski/start.sh").read_text()
    assert sh(str(pi.path / "chaski/runtime/bin/pi"), "--version").stdout == "1.12.0\n"

    # In the background, with a stand-in for systemd that starts what the unit says.
    s = Home("service", 19155)
    path = s.stub("systemctl", 'case "$*" in *restart*) for u in "$HOME"/.config/systemd/user/chaski-*.service; do '
                  'eval "nohup setsid $(sed -n "s/^ExecStart=//p" "$u")" >"$HOME/service.log" 2>&1 </dev/null & done;; esac')
    s.stub("loginctl", "exit 1")
    try:
        code, out = s.typed([("in the background", "")], PATH=path, XDG_CONFIG_HOME=None, CHASKI_MODE="direct", CHASKI_PORT="19155", CHASKI_DATABASE_URL=dsn)
        assert code == 0, out
        has(out, "Chaski is running.", "systemctl --user stop chaski-", "enable-linger")
        s.sign_in(token_in(out))
    finally:
        sh("pkill", "-f", f"{s.path}/bin/chaski --home")

    # Without curl, and with a program that was tampered with.
    if shutil.which("wget"):
        w = Home("wget", 19153)
        code, out = w.piped(PATH=w.without("curl", "pi"), CHASKI_MODE="direct", CHASKI_PORT="19153", CHASKI_DATABASE_URL=dsn)
        assert code == 0 and (w.path / "bin/chaski").stat().st_size > 1e6, out
    bad = ROOT / "bad"
    shutil.copytree(FILES, bad)
    with open(next(bad.glob("chaski-*")), "ab") as f:
        f.write(b"x")
    t = Home("tampered", 19154)
    code, out = t.piped(CHASKI_DOWNLOAD_URL=f"file://{bad}", CHASKI_MODE="direct", CHASKI_PORT="19154", CHASKI_DATABASE_URL=dsn)
    assert code == 1 and "does not match" in out and not (t.path / "bin/chaski").exists() and (t.path / "chaski/.installing").exists(), out


def bare_machine():
    """A Debian that has nothing Chaski needs, and an account without sudo: root. Packages and Pi really are installed."""
    command = ("apt-get update >/dev/null && apt-get install -y curl >/dev/null 2>&1 && sh /install.sh --yes --direct --port 8085 "
               "--database postgres://nobody:x@localhost/none && ! command -v node && "
               "/root/chaski/runtime/bin/pi --version && git --version && rg --version && ls /root/chaski/start.sh")
    r = sh(ENGINE, "run", "--rm", "--security-opt", "label=disable", "--name", f"{RUN}-bare", "-v", f"{SCRIPT}:/install.sh:ro", "-v", f"{FILES}:/files:ro",
           "-e", "CHASKI_DOWNLOAD_URL=file:///files", "debian:12-slim", "sh", "-c", command, timeout=300)
    assert r.returncode == 0, r.stdout + r.stderr
    has(r.stdout, "Install git ripgrep", "Install the coding agent Pi", "Chaski is ready", "ripgrep 1")


def legacy_docker():
    """An installation from when everything ran on Docker stays there, with its data."""
    if subprocess.run(["docker", "image", "inspect", IMAGE], capture_output=True).returncode:
        print("skipped legacy_docker: Docker lacks the image")
        return
    h = Home("legacy", 19190)
    volumes = lambda engine: [v for v in sh(engine, "volume", "ls", "-q").stdout.split() if v.startswith(h.project)]
    try:
        code, out = h.piped(CHASKI_ENGINE="docker", CHASKI_PORT="19190")
        assert code == 0, out
        token, folder = token_in(out), h.path / "chaski"
        env = folder / ".env"
        env.write_text(re.sub("CHASKI_ENGINE=.*\n", "", env.read_text()))
        code, out = h.piped(CHASKI_ENGINE="podman")
        assert code == 1 and "runs on docker" in out, out
        code, out = h.piped()
        assert code == 0 and not (folder / "compose").exists() and "docker compose stop" in out, out
        h.sign_in(token)
        assert volumes("docker") and not volumes("podman")
    finally:
        for kind, args in (("container", ["-a"]), ("volume", []), ("network", [])):
            found = sh("docker", kind, "ls", "-q", *args, "--filter", f"label=com.docker.compose.project={h.project}").stdout.split()
            if found:
                sh("docker", kind, "rm", *(["-f"] if kind == "container" else []), *found)


def compose_command():
    """./compose starts Podman's service where nothing listens. Its output ends without waiting for that service, which is not tied to the folder."""
    h = Home("command", 0)
    text = SCRIPT.read_text().split("<<'COMMAND'\n")[1].split("\nCOMMAND\n")[0]
    (h.path / "runtime").mkdir()
    (h.path / "runtime/docker-compose").write_text('#!/bin/sh\necho "$DOCKER_HOST $*"\n')
    (h.path / "runtime/docker-compose").chmod(0o755)
    (h.path / "compose").write_text(f"set -eu\ncd {h.path}\n{text}\n")
    path = h.stub("podman", f"""case "$1 $2" in
      "info "*) echo unix://{h.path}/run/podman.sock ;;
      "--remote "*) test -f {h.path}/listening ;;
      "system service") pwd >{h.path}/listening; sleep 15 ;;
    esac""")
    out = subprocess.run(["sh", "compose", "config"], capture_output=True, text=True, cwd=h.path, env=h.env(PATH=path), timeout=10)
    assert out.stdout == f"unix://{h.path}/run/chaski.sock config\n", out
    assert (h.path / "listening").read_text() == "/\n"


def cut_off():
    text = SCRIPT.read_text()
    h = Home("cutoff", 19160)
    for part in (0.3, 0.6, 0.9, 0.99):
        subprocess.run(["sh"], input=text[: int(len(text) * part)], capture_output=True, text=True, env=h.env(CHASKI_PORT="19160"), cwd=h.path, start_new_session=True)
    assert sorted(p.name for p in h.path.iterdir()) == ["bin", "stubs"]


def clean_up():
    names = lambda kind, *a: [n for n in sh(ENGINE, kind, "ls", *a, "--format", "{{.Name}}" if kind != "container" else "{{.Names}}").stdout.split() if n.startswith(RUN)]
    for kind, args in (("container", ["-a"]), ("volume", []), ("network", [])):
        found = names(kind, *args)
        if found:
            sh(ENGINE, kind, "rm", *(["-f"] if kind == "container" else []), *found)
        assert not names(kind, *args), f"left behind: {names(kind, *args)}"
    shutil.rmtree(ROOT)


# The program comes out of the image, so that both are the same version.
FILES = ROOT / "files"
FILES.mkdir()
arch = {"x86_64": "amd64", "aarch64": "arm64"}[os.uname().machine]
name = sh(ENGINE, "create", "--name", f"{RUN}-copy", IMAGE)
assert name.returncode == 0, name.stderr
sh(ENGINE, "cp", f"{RUN}-copy:/usr/local/bin/chaski", str(FILES / f"chaski-linux-{arch}"), check=True)
digest = hashlib.sha256((FILES / f"chaski-linux-{arch}").read_bytes()).hexdigest()
# Compose is downloaded once and kept between runs. The script checks it as always.
compose_version = re.search(r"^COMPOSE_VERSION=(\S+)", SCRIPT.read_text(), re.M)[1]
compose_file = f"docker-compose-linux-{os.uname().machine}"
kept = pathlib.Path(os.environ.get("XDG_CACHE_HOME", os.path.expanduser("~/.cache"))) / "chaski-insttest" / compose_version / compose_file
if not kept.exists():
    kept.parent.mkdir(parents=True, exist_ok=True)
    part = kept.with_suffix(f".{os.getpid()}")
    sh("curl", "-fsSL", "--retry", "3", "--connect-timeout", "20", "-o", str(part),
       f"https://github.com/docker/compose/releases/download/{compose_version}/{compose_file}", check=True)
    part.rename(kept)
shutil.copy(kept, FILES)
# A stand-in for Pi. bare_machine gets the real one.
pi_file = FILES / f"pi-linux-{dict(amd64='x64', arm64='arm64')[arch]}.tar.gz"
(ROOT / "pi").mkdir()
(ROOT / "pi/pi").write_text("#!/bin/sh\necho 1.12.0\n")
(ROOT / "pi/pi").chmod(0o755)
sh("tar", "-czf", str(pi_file), "-C", str(ROOT), "pi", check=True)
(FILES / "SHA256SUMS").write_text(f"{digest}  chaski-linux-{arch}\n{hashlib.sha256(pi_file.read_bytes()).hexdigest()}  {pi_file.name}\n")


class Quiet(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *a):
        pass


server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), functools.partial(Quiet, directory=str(FILES)))
threading.Thread(target=server.serve_forever, daemon=True).start()
DOWNLOADS = f"http://127.0.0.1:{server.server_port}"


def one_by_one():
    """These take the first free port from the same one on, so they cannot run side by side."""
    for test in (direct, desktop_direct, desktop):
        start = time.time()
        test()
        print(f"  ok  {test.__name__} ({time.time() - start:.0f}s)", flush=True)


def run(test):
    start = time.time()
    try:
        test()
        print(f"ok    {test.__name__}", flush=True)
        return True, f"ok    {test.__name__} ({time.time() - start:.0f}s)"
    except Exception:
        return False, f"FAIL  {test.__name__}\n{traceback.format_exc()}"


signal.signal(signal.SIGTERM, lambda *a: sys.exit(1))
try:
    with ThreadPoolExecutor(8) as pool:
        tests = [container, container_on_terminal, container_fails, refusals, one_by_one, bare_machine, legacy_docker, compose_command, cut_off]
        if os.environ.get("ONLY"):
            tests = [globals()[name] for name in os.environ["ONLY"].split(",")]
        results = list(pool.map(run, tests))
finally:
    clean_up()
print("\n".join(text for _, text in results))
sys.exit(not all(ok for ok, _ in results))
