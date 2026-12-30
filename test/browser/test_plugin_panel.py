"""A plugin's own panel opens beside the chat, by its tool or by the user, and works with that chat."""
import json
import wave

from playwright.sync_api import expect

from a11y import assert_accessible

PAGE = """<h1>Palette</h1><ul id="colors"></ul><p id="where"></p><pre id="notes"></pre><p id="count">0</p>
<button id="use">Use it</button> <button id="play">Load sound</button> <span id="length"></span>
<script>
const $ = (id) => document.getElementById(id);
function show() {
  $('colors').replaceChildren(...((chaski.panel && chaski.panel.args.colors) || ['nothing yet']).map((c) => Object.assign(document.createElement('li'), { textContent: c })));
}
function notes() {
  chaski.readFile('notes.txt').then((b) => { $('notes').textContent = new TextDecoder().decode(b); }, () => { $('notes').textContent = 'no notes'; });
}
let loads = 0;
chaski.onPanel(() => { show(); $('count').textContent = ++loads; });
chaski.onActivity(notes);
$('use').onclick = () => chaski.ask('Use ' + chaski.panel.args.colors[0]);
$('play').onclick = async () => {
  const sound = new Audio(URL.createObjectURL(new Blob([await chaski.readFile('beep.wav')], { type: 'audio/wav' })));
  sound.onloadedmetadata = () => { $('length').textContent = sound.duration + ' s'; };
  sound.onerror = () => { $('length').textContent = 'refused'; };
};
chaski.call('where').then((r) => { $('where').textContent = String(r).trim(); });
show(); notes();
</script>"""


def write_plugin(folder, name):
    files = {
        "plugin.json": json.dumps({"name": name, "description": "Pick colors", "icon": "palette", "panel": True}),
        "ui/index.html": PAGE,
        "tools/where.json": json.dumps({"name": "where", "description": "Where", "handler": "exec", "ui_only": True, "command": ["pwd", "-P"]}),
    }
    if name == "Palette":
        files["tools/show.json"] = json.dumps({
            "name": "palette_show", "description": "Show colors", "handler": "exec", "command": ["echo", "Shown."], "read_only": True, "panel": True,
            "parameters": {"type": "object", "properties": {"colors": {"type": "array", "items": {"type": "string"}}}},
        })
    for rel, text in files.items():
        (folder / rel).parent.mkdir(parents=True, exist_ok=True)
        (folder / rel).write_text(text)
    return folder


def send(page, text):
    composer = page.get_by_role("textbox", name="Message")
    composer.fill(text)
    composer.press("Enter")


def open_session(browser, stack, tmp_path, viewport):
    context = browser.new_context(base_url=stack.base, viewport=viewport)
    stack.login(context)
    project = tmp_path / "project"
    project.mkdir()
    made = context.request.post(f"{stack.base}/api/sessions", data={"workspace_path": str(project), "approval": "full"}, headers={"Origin": stack.base})
    assert made.ok, made.text()
    page = context.new_page()
    errors = []
    page.on("pageerror", lambda exc: errors.append(str(exc)))
    page.goto(f"/#/chat/{made.json()['id']}")
    expect(page.get_by_role("textbox", name="Message")).to_be_visible(timeout=20000)
    return page, project, errors


def test_panel_opens_beside_the_chat_and_works_with_it(browser, stacks, tmp_path):
    stack = stacks(scenario="panel", plugins=(write_plugin(tmp_path / "palette", "Palette"),))
    page, project, errors = open_session(browser, stack, tmp_path, {"width": 1440, "height": 900})
    panel = page.get_by_role("complementary", name="Palette panel")
    inside = page.frame_locator("iframe[title='Palette']")

    # The user can open it without the agent.
    page.get_by_role("button", name="Show Palette").click()
    expect(inside.get_by_text("nothing yet")).to_be_visible(timeout=20000)
    expect(inside.locator("#where")).to_have_text(str(project.resolve()), timeout=20000)
    expect(inside.locator("#notes")).to_have_text("no notes")
    page.get_by_role("button", name="Hide Palette").click()
    expect(panel).to_have_count(0)

    # The agent's tool opens it with its arguments, and again with others without loading the page anew.
    send(page, "colors please")
    expect(inside.get_by_role("listitem")).to_have_text(["#112233", "</script>"], timeout=20000)
    before = int(inside.locator("#count").text_content())
    expect(page.get_by_text("Pick one.")).to_have_count(1, timeout=20000)
    send(page, "warmer")
    expect(inside.get_by_role("listitem")).to_have_text(["#ff8800"], timeout=20000)
    expect(inside.locator("#count")).to_have_text(str(before + 1))
    expect(page.get_by_text("Pick one.")).to_have_count(2, timeout=20000)

    # It hears about what happens in the chat, and reads the chat's files.
    send(page, "write notes")
    expect(inside.locator("#notes")).to_have_text("from the agent", timeout=20000)

    # Media from the chat's folder plays in it.
    with wave.open(str(project / "beep.wav"), "wb") as sound:
        sound.setnchannels(1)
        sound.setsampwidth(1)
        sound.setframerate(8000)
        sound.writeframes(bytes(16000))
    inside.get_by_role("button", name="Load sound").click()
    expect(inside.locator("#length")).to_have_text("2 s", timeout=20000)

    inside.get_by_role("button", name="Use it").click()
    expect(page.get_by_role("textbox", name="Message")).to_have_value("Use #ff8800")
    assert_accessible(page, "the plugin panel", include=["aside[aria-label='Palette panel']"])
    page.screenshot(path=str(tmp_path / "panel.png"))

    # It is still there after a reload, with what the agent last showed; closed, it stays closed.
    page.reload()
    expect(inside.get_by_role("listitem")).to_have_text(["#ff8800"], timeout=20000)
    panel.get_by_role("button", name="Close").click()
    expect(panel).to_have_count(0)
    page.reload()
    expect(page.get_by_role("button", name="Show Palette")).to_be_visible(timeout=20000)
    expect(panel).to_have_count(0)
    page.get_by_role("button", name="Show side panel").click()
    expect(inside.get_by_role("listitem")).to_have_text(["#ff8800"], timeout=20000)
    assert errors == [], f"uncaught page errors: {errors}"


def test_several_panels_share_a_menu(browser, stacks, tmp_path):
    stack = stacks(scenario="panel", plugins=(write_plugin(tmp_path / "palette", "Palette"), write_plugin(tmp_path / "video", "Video")))
    page, _, errors = open_session(browser, stack, tmp_path, {"width": 1440, "height": 900})
    page.get_by_role("button", name="Plugin panels").click()
    page.get_by_role("menuitem", name="Video").click()
    expect(page.get_by_role("complementary", name="Video panel")).to_be_visible(timeout=20000)
    page.get_by_role("button", name="Plugin panels").click()
    page.get_by_role("menuitem", name="Palette").click()
    expect(page.get_by_role("complementary", name="Palette panel")).to_be_visible(timeout=20000)
    expect(page.get_by_role("complementary", name="Video panel")).to_have_count(0)

    # On a phone it is in the session's menu, and nothing covers the chat by itself.
    page.set_viewport_size({"width": 390, "height": 800})
    page.reload()
    page.get_by_role("button", name="Session actions").click(timeout=20000)
    page.get_by_role("menuitem", name="Video").click()
    expect(page.frame_locator("iframe[title='Video']").get_by_text("nothing yet")).to_be_visible(timeout=20000)
    assert errors == [], f"uncaught page errors: {errors}"
