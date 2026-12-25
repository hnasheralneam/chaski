#!/usr/bin/env python3
"""Tests install.sh for real, with containers of its own that it removes at the end. Linux, Docker, and Pi are needed.

    docker build -t chaski-insttest:local .
    python3 test/install_test.py chaski-insttest:local [desktop image]
"""
import hashlib, http.server, json, os, pathlib, pty, re, select, shutil, signal, socket, subprocess, sys, tempfile
import threading, time, traceback, fcntl, termios, urllib.request, functools
from concurrent.futures import ThreadPoolExecutor

IMAGE = sys.argv[1]
# The desktop's own image if given. Any image that keeps running will do to test the script.
DESKTOP = sys.argv[2] if len(sys.argv) > 2 else "postgres:17-alpine"
REAL_DESKTOP = len(sys.argv) > 2
SCRIPT = pathlib.Path(__file__).resolve().parent.parent / "install.sh"
ROOT = pathlib.Path(tempfile.mkdtemp(prefix="chaski-install-"))
RUN = f"chaski-insttest-{os.getpid()}"
DOCKER_CONFIG = os.environ.get("DOCKER_CONFIG", os.path.expanduser("~/.docker"))


def sh(*cmd, **kw):
    return subprocess.run(cmd, capture_output=True, text=True, **kw)


class Home:
    """A home folder with its own project name, so that scenarios can run side by side."""

    def __init__(self, name, port):
        self.path, self.port, self.project = ROOT / name, port, f"{RUN}-{name}"
        self.path.mkdir()
        (self.path / "bin").mkdir()

    def env(self, **extra):
        env = {k: v for k, v in os.environ.items() if not re.match(r"CHASKI_|LITELLM_|COMPOSE_|AUTH_TOKEN|DATABASE_URL", k)}
        env.update(HOME=str(self.path), DOCKER_CONFIG=DOCKER_CONFIG, CHASKI_IMAGE=IMAGE, CHASKI_DESKTOP_IMAGE=DESKTOP, CHASKI_PROJECT=self.project,
                   CHASKI_DOWNLOAD_URL=DOWNLOADS, CHASKI_INSTALL_DIR=str(self.path / "bin"), CHASKI_WAIT="60")
        env.update(extra)
        return {k: v for k, v in env.items() if v is not None}

    def stub(self, name, body):
        """Puts a program of the test ahead of the real one."""
        folder = self.path / "stubs"
        folder.mkdir(exist_ok=True)
        (folder / name).write_text("#!/bin/sh\n" + body + "\n")
        (folder / name).chmod(0o755)
        return f"{folder}:{os.environ['PATH']}"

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
        code = p.wait(timeout=20)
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
    ports = sh("docker", "ps", "--filter", f"label=com.docker.compose.project={h.project}", "--format", "{{.Names}} {{.Ports}}").stdout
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
        code, out = h.typed([("Choose 1 or 2", "7"), ("Choose 1 or 2", ""), ("Port 19120 is in use", "nonsense"), ("number from 1", "19121"),
                             ("other machines", "maybe"), ("Please answer", "yes"), ("Add the desktop?", "")], CHASKI_PORT="19120")
    assert code == 0, out
    has(out, "Other machines can connect, without encryption")
    assert "http://localhost" not in out, out
    address = re.search(r"Open:\s+http://([\d.]+):19121", out)[1]
    assert "required" in urllib.request.urlopen(f"http://{address}:19121/api/auth/status").read().decode()
    h.sign_in(token_in(out))
    # The answer is remembered.
    code, out = h.typed([])
    assert code == 0 and "desktop" not in out, out


def container_fails():
    h = Home("fails", 19130)
    # An image that is not Chaski starts and says something, but never answers.
    code, out = h.piped(CHASKI_PORT="19130", CHASKI_IMAGE="postgres:17-alpine", CHASKI_WAIT="6")
    assert code == 1, out
    has(out, "Its latest messages", "POSTGRES_PASSWORD", "not answering on port 19130")


def service_env(h, service, name):
    found = sh("docker", "ps", "-q", "--filter", f"label=com.docker.compose.project={h.project}", "--filter", f"label=com.docker.compose.service={service}").stdout.split()
    return re.search(rf"^{name}=(.*)$", sh("docker", "exec", found[0], "env").stdout, re.M)[1] if found else None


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
    networks = sh("docker", "network", "inspect", f"{h.project}_desktop", "--format", "{{range .Containers}}{{.Name}} {{end}}").stdout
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
    no_docker = h.stub("docker", "exit 1")
    code, out = h.piped(PATH=no_docker)
    assert code == 1 and "Set CHASKI_MODE=direct" in out, out
    code, out = h.piped(PATH=no_docker, CHASKI_MODE="direct", CHASKI_PORT="19141")
    assert code == 1 and "Set CHASKI_DATABASE_URL" in out, out
    code, out = h.piped(PATH=no_docker, CHASKI_MODE="container")
    assert code == 1 and "Docker with Compose is missing" in out, out
    assert not (h.path / "chaski").exists()
    (h.path / "chaski").mkdir()
    (h.path / "chaski" / "notes.txt").write_text("mine")
    code, out = h.piped(CHASKI_PORT="19141")
    assert code == 1 and "not a Chaski installation" in out and len(list((h.path / "chaski").iterdir())) == 1, out

    # Only the basic programs: what else is needed gets listed, and nothing is installed.
    bare = h.path / "bare"
    bare.mkdir()
    for c in "sh uname mktemp od tr sed awk cat ls sort wget curl ss".split():
        if shutil.which(c):
            (bare / c).symlink_to(shutil.which(c))
    code, out = h.piped(PATH=str(bare), CHASKI_MODE="direct", CHASKI_DIR=str(h.path / "new"))
    assert code == 1 and "git bash ripgrep nodejs(22-or-newer) npm" in out and not (h.path / "new").exists(), out


def direct():
    h = Home("direct", 19150)
    # On a terminal, with PostgreSQL in Docker, up to a running Chaski that Ctrl+C stops.
    code, out = h.typed([("Choose 1 or 2", "2"), ("other machines", ""), ("Add the desktop?", "no"), ("Start it now", "")], until="chaski listening on", CHASKI_PORT="19150")
    has(out, "not a sandbox", "http://localhost:19150", "PostgreSQL will run in Docker")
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
    no_docker = own.stub("docker", "exit 1")
    code, out = own.typed([("Choose 1 or 2", "1"), ("then choose again", "2"), ("other machines", "no"), ("Its address", dsn), ("Start it now", "")],
                          until="chaski listening on", CHASKI_PORT="19151", PATH=no_docker)
    has(out, "not available: Docker")
    assert not (own.path / "chaski/docker-compose.yml").exists()

    # Pi cannot be installed: the token and the way on are still given.
    pi = Home("nopi", 19152)
    path = pi.stub("npm", "exit 1")
    tools = pi.path / "tools"
    tools.mkdir()
    for folder in ["/usr/bin", "/bin", *os.environ["PATH"].split(":")]:
        for f in (os.listdir(folder) if os.path.isdir(folder) else []):
            if f not in ("pi", "npm") and not (tools / f).is_symlink():
                (tools / f).symlink_to(os.path.join(folder, f))
    code, out = pi.piped(PATH=f"{path.split(':')[0]}:{tools}", CHASKI_MODE="direct", CHASKI_PORT="19152", CHASKI_DATABASE_URL=dsn, CHASKI_START="yes")
    assert code == 1, out
    has(out, "Pi could not be installed", "Sign-in token")

    # Without curl, and with a program that was tampered with.
    if shutil.which("wget"):
        (tools / "curl").unlink()
        w = Home("wget", 19153)
        code, out = w.piped(PATH=f"{w.stub('pi', 'exit 0').split(':')[0]}:{tools}", CHASKI_MODE="direct", CHASKI_PORT="19153", CHASKI_DATABASE_URL=dsn)
        assert code == 0 and (w.path / "bin/chaski").stat().st_size > 1e6, out
    bad = ROOT / "bad"
    shutil.copytree(FILES, bad)
    with open(next(bad.glob("chaski-*")), "ab") as f:
        f.write(b"x")
    t = Home("tampered", 19154)
    code, out = t.piped(CHASKI_DOWNLOAD_URL=f"file://{bad}", CHASKI_MODE="direct", CHASKI_PORT="19154", CHASKI_DATABASE_URL=dsn)
    assert code == 1 and "does not match" in out and not (t.path / "bin/chaski").exists() and not (t.path / "chaski").exists(), out


def cut_off():
    text = SCRIPT.read_text()
    h = Home("cutoff", 19160)
    for part in (0.3, 0.6, 0.9, 0.99):
        subprocess.run(["sh"], input=text[: int(len(text) * part)], capture_output=True, text=True, env=h.env(CHASKI_PORT="19160"), cwd=h.path, start_new_session=True)
    assert [p.name for p in h.path.iterdir()] == ["bin"]


def clean_up():
    names = lambda kind, *a: [n for n in sh("docker", kind, "ls", *a, "--format", "{{.Name}}" if kind != "container" else "{{.Names}}").stdout.split() if n.startswith(RUN)]
    for kind, args in (("container", ["-a"]), ("volume", []), ("network", [])):
        found = names(kind, *args)
        if found:
            sh("docker", kind, "rm", *(["-f"] if kind == "container" else []), *found)
        assert not names(kind, *args), f"left behind: {names(kind, *args)}"
    shutil.rmtree(ROOT)


# The program comes out of the image, so that both are the same version.
FILES = ROOT / "files"
FILES.mkdir()
arch = {"x86_64": "amd64", "aarch64": "arm64"}[os.uname().machine]
name = sh("docker", "create", "--name", f"{RUN}-copy", IMAGE)
assert name.returncode == 0, name.stderr
sh("docker", "cp", f"{RUN}-copy:/usr/local/bin/chaski", str(FILES / f"chaski-linux-{arch}"), check=True)
digest = hashlib.sha256((FILES / f"chaski-linux-{arch}").read_bytes()).hexdigest()
(FILES / "SHA256SUMS").write_text(f"{digest}  chaski-linux-{arch}\n")


class Quiet(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *a):
        pass


server = http.server.ThreadingHTTPServer(("127.0.0.1", 19199), functools.partial(Quiet, directory=str(FILES)))
threading.Thread(target=server.serve_forever, daemon=True).start()
DOWNLOADS = "http://127.0.0.1:19199"


def one_by_one():
    """These take the first free port from the same one on, so they cannot run side by side."""
    for test in (direct, desktop_direct, desktop):
        test()


def run(test):
    start = time.time()
    try:
        test()
        return True, f"ok    {test.__name__} ({time.time() - start:.0f}s)"
    except Exception:
        return False, f"FAIL  {test.__name__}\n{traceback.format_exc()}"


signal.signal(signal.SIGTERM, lambda *a: sys.exit(1))
try:
    with ThreadPoolExecutor() as pool:
        results = list(pool.map(run, [container, container_on_terminal, container_fails, refusals, one_by_one, cut_off]))
finally:
    clean_up()
print("\n".join(text for _, text in results))
sys.exit(not all(ok for ok, _ in results))
