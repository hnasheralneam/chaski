"""The desktop app: its welcome screen, the ways to reach a Chaski, and the download offered in the web UI."""
import os
import subprocess
import sys

import pytest
from playwright.sync_api import expect

from a11y import assert_accessible
from harness import ROOT, eventually, free_port

LINUX = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/140.0 Safari/537.36"


@pytest.fixture(scope="module")
def client(tmp_path_factory):
    if not sys.platform.startswith("linux"):
        pytest.skip("the stand-ins for the browser, the terminal, and Zenity are for Linux")
    path = tmp_path_factory.mktemp("client") / "chaski-client"
    subprocess.run(["go", "build", "-o", str(path), "./cmd/chaski-client"], cwd=ROOT, check=True)
    return path


class App:
    """The app with a headless browser, a terminal without a window, and a user who approves everything."""

    def __init__(self, binary, browser, root, installer=""):
        self.home = root
        tools = root / "tools"
        tools.mkdir(exist_ok=True)
        self.port = free_port()
        for name, body in {
            "google-chrome": f'exec "{browser.browser_type.executable_path}" --headless=new --no-sandbox --remote-debugging-port={self.port} "$@"',
            "xdg-terminal-exec": 'exec "$@" </dev/null >"$HOME/terminal.log" 2>&1',
            # The notice stays until the app ends. A question is answered with yes.
            "zenity": 'echo "$@" >>"$HOME/dialogs"\ncase "$*" in *--info*) exec sleep 600 ;; esac',
        }.items():
            (tools / name).write_text(f"#!/bin/sh\n{body}\n")
            (tools / name).chmod(0o755)
        env = {"HOME": str(root), "XDG_CONFIG_HOME": str(root / "config"), "PATH": f"{tools}:{os.environ['PATH']}", "CHASKI_INSTALL_URL": installer}
        self.process = subprocess.Popen([str(binary)], env=env)

    def page(self, browser):
        def connect():
            try:
                return browser.browser_type.connect_over_cdp(f"http://127.0.0.1:{self.port}", timeout=2000)
            except Exception:  # noqa: BLE001 - it is still starting
                return None
        self.remote = eventually(connect, message="the window of the app")
        return eventually(lambda: self.remote.contexts[0].pages, message="its page")[0]

    def dialogs(self):
        path = self.home / "dialogs"
        return path.read_text() if path.exists() else ""

    def close(self):
        self.process.terminate()
        self.process.wait(timeout=10)


@pytest.fixture
def app(client, browser, tmp_path):
    started = []

    def start(**kwargs):
        started.append(App(client, browser, tmp_path, **kwargs))
        return started[-1]

    yield start
    for one in started:
        if one.process.poll() is None:
            one.close()


def shot(page, name):
    if folder := os.environ.get("SHOTS"):
        page.screenshot(path=f"{folder}/{name}.png")


def test_connect_to_a_server(app, browser, stacks):
    stack = stacks(scenario="answer")
    first = app()
    page = first.page(browser)
    expect(page.get_by_role("heading", name="Where is your Chaski?")).to_be_visible()
    expect(page.get_by_role("button", name="Use Chaski Cloud")).to_be_disabled()
    assert_accessible(page, "welcome screen")
    shot(page, "welcome")
    page.get_by_role("button", name="Connect to my server").click()
    page.get_by_label("Address").fill(stack.base)
    page.get_by_label("Sign-in token").fill("wrong")
    page.get_by_role("button", name="Connect", exact=True).click()
    expect(page.get_by_role("alert").filter(has_text="That token is not correct.")).to_be_visible()
    expect(page.get_by_label("Sign-in token")).to_be_focused()
    assert_accessible(page, "server form")
    shot(page, "server")

    page.get_by_label("Sign-in token").fill(stack.auth_token)
    page.get_by_role("button", name="Connect", exact=True).click()
    page.wait_for_url(stack.base + "/**")
    box = page.get_by_role("textbox", name="Message")
    expect(box).to_be_visible(timeout=20000)  # signed in without a second question
    assert stack.auth_token not in page.url
    eventually(lambda: "Connected to " + stack.base in first.dialogs(), message="the connection notice")

    box.fill("hello")
    box.press("Enter")
    page.get_by_role("button", name="Computer access").click(timeout=20000)
    page.get_by_role("menuitem").first.click()
    eventually(lambda: "--question" in first.dialogs(), message="the approval question")
    expect(page.get_by_role("button", name="Computer access")).to_contain_text("linux")
    first.close()

    # The address is remembered, the token is not.
    page = app().page(browser)
    expect(page.get_by_label("Address")).to_have_value(stack.base)
    expect(page.get_by_label("Sign-in token")).to_have_value("")
    assert all(stack.auth_token not in f.read_text() for f in (first.home / "config" / "chaski-client").iterdir())


def test_install_here(app, browser, stacks, tmp_path):
    stack = stacks()
    installer = tmp_path / "install.sh"
    installer.write_text("exit 1\n")
    one = app(installer=f"file://{installer}")
    page = one.page(browser)
    page.get_by_role("button", name="Install Chaski on this computer").click()
    shot(page, "install")
    assert_accessible(page, "install screen")
    page.get_by_role("button", name="Install", exact=True).click()
    expect(page.get_by_role("alert").filter(has_text="did not finish")).to_be_visible(timeout=20000)

    installer.write_text(f'mkdir -p "$3" && printf "AUTH_TOKEN={stack.auth_token}\\nCHASKI_PORT={stack.port}\\n" >"$3/.env"\n')
    page.get_by_role("button", name="Install", exact=True).click()
    page.wait_for_url(f"http://localhost:{stack.port}/**", timeout=20000)
    eventually(lambda: "Connected to" in one.dialogs(), message="the connection notice")
    one.close()

    page = app().page(browser)
    expect(page.get_by_role("heading", name="Chaski is on this computer")).to_be_visible()
    shot(page, "local")
    page.get_by_role("button", name="Open Chaski").click()
    page.wait_for_url(f"http://localhost:{stack.port}/**", timeout=20000)


def test_closing_the_window_ends_the_app(app, browser):
    one = app()
    page = one.page(browser)
    expect(page.get_by_role("heading", name="Where is your Chaski?")).to_be_visible()
    one.remote.new_browser_cdp_session().send("Browser.close")
    assert one.process.wait(timeout=10) == 0


def test_the_web_ui_offers_the_app(browser, stacks):
    stack = stacks(scenario="answer")
    context = browser.new_context(base_url=stack.base, viewport={"width": 1440, "height": 900}, user_agent=LINUX)
    stack.login(context)
    page = context.new_page()
    page.goto("/")
    box = page.get_by_role("textbox", name="Message")
    box.fill("hello")
    box.press("Enter")
    page.get_by_role("button", name="Connect a computer").click(timeout=20000)
    dialog = page.get_by_role("dialog", name="Connect a computer")
    expect(dialog.get_by_role("link", name="Download for Fedora")).to_have_attribute(
        "href", "https://github.com/hnasheralneam/chaski/releases/latest/download/Chaski-linux-amd64.rpm")
    expect(dialog.get_by_text(stack.base)).to_be_visible()
    page.wait_for_timeout(400)  # the dialog fades in, which lowers its contrast
    assert_accessible(page, "connect a computer")
    shot(page, "dialog")
    dialog.get_by_role("button", name="Close").click()
    page.goto("/#/settings")
    expect(page.get_by_role("button", name="Get the app")).to_be_visible()

    phone = browser.new_context(base_url=stack.base, viewport={"width": 390, "height": 844}, user_agent="Mozilla/5.0 (Linux; Android 15) Mobile")
    stack.login(phone)
    page = phone.new_page()
    page.goto("/#/settings")
    expect(page.get_by_role("heading", name="System", exact=True)).to_be_visible(timeout=20000)
    expect(page.get_by_role("button", name="Get the app")).to_have_count(0)
