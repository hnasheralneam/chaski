"""Queued messages open and close smoothly, and a sent one keeps its row when the server takes it."""
from playwright.sync_api import expect

RECORD = """() => {
  window.heights = [];
  window.most = 0;
  const tick = () => {
    const tray = document.querySelector('ul[aria-label="Queued messages"]');
    window.heights.push(tray ? Math.round(tray.getBoundingClientRect().height) : 0);
    window.most = Math.max(window.most, tray ? tray.children.length : 0);
    requestAnimationFrame(tick);
  };
  tick();
}"""
TAKE = "() => { const h = window.heights; window.heights = []; return h; }"


def test_queued_messages_open_and_close(browser, stacks):
    stack = stacks(scenario="subagent")
    context = browser.new_context(base_url=stack.base)
    page = context.new_page()
    errors = []
    page.on("pageerror", lambda exc: errors.append(str(exc)))
    stack.login(context)
    page.goto("/")
    composer = page.get_by_role("textbox", name="Message")
    expect(composer).to_be_visible(timeout=20000)
    composer.fill("delegate")
    composer.press("Enter")
    expect(page.get_by_text("Subagent working").first).to_be_visible(timeout=20000)

    page.evaluate(RECORD)
    composer.fill("one more thing")
    composer.press("Enter")
    expect(page.get_by_role("button", name="Remove queued message")).to_be_visible()
    page.wait_for_timeout(500)
    opening = page.evaluate(TAKE)
    assert opening[-1] == 40 and opening == sorted(opening), f"did not open steadily: {opening}"
    assert len(set(opening)) >= 5, f"appeared at once: {opening}"
    assert page.evaluate("() => window.most") == 1, "the sent message and its queued copy both showed"

    page.get_by_role("button", name="Remove queued message").click()
    expect(page.get_by_role("list", name="Queued messages")).to_have_count(0)
    closing = page.evaluate(TAKE)
    assert closing == sorted(closing, reverse=True) and len(set(closing)) >= 5, f"did not close steadily: {closing}"
    assert errors == [], f"uncaught page errors: {errors}"
