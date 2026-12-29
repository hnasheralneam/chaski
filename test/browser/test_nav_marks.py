"""Sessions is marked while something waits for the user, and Settings while an update is available."""
import os

from a11y import assert_accessible
from playwright.sync_api import expect

UPDATE = {"installed": "v1.0.0", "channel": "release", "state": "available", "available": "v1.1.0", "automatic": False}


def test_sessions_and_settings_marks(browser, stacks):
    stack = stacks(scenario="smoke")
    context = browser.new_context(base_url=stack.base)
    page = context.new_page()

    def bootstrap(route):
        response = route.fetch()
        route.fulfill(response=response, json={**response.json(), "updates": UPDATE})

    page.route("**/api/bootstrap*", bootstrap)
    page.route("**/api/updates", lambda route: route.fulfill(json=UPDATE))
    stack.login(context)
    page.goto("/")
    nav = page.locator("nav")
    expect(nav.get_by_role("button", name="Settings, update available")).to_be_visible(timeout=20000)
    marked = "Sessions, needs your attention"
    expect(nav.get_by_role("button", name=marked)).to_have_count(0)

    composer = page.get_by_role("textbox", name="Message")
    composer.fill("hello smoke")
    composer.press("Enter")
    approval = page.get_by_role("group", name="Approval needed")
    expect(approval).to_be_visible(timeout=20000)
    expect(nav.get_by_role("button", name=marked)).to_be_visible()
    assert_accessible(page, "marked navigation")
    if shots := os.getenv("SHOTS"):
        page.screenshot(path=f"{shots}/desktop.png")

    page.set_viewport_size({"width": 390, "height": 844})
    expect(page.get_by_role("button", name=marked)).to_be_visible()
    page.get_by_role("button", name="More", exact=True).click()
    expect(page.get_by_role("menuitem", name="Settings, update available")).to_be_visible()
    if shots:
        page.wait_for_timeout(400)
        page.screenshot(path=f"{shots}/phone.png")
    page.keyboard.press("Escape")

    # Answering everything clears the mark.
    approval.get_by_role("button", name="Allow once").click()
    question = page.get_by_role("group", name="Question from Chaski")
    expect(question).to_be_visible(timeout=20000)
    expect(page.get_by_role("button", name=marked)).to_be_visible()
    question.get_by_text("Blue", exact=True).click()
    question.get_by_role("button", name="Send answer").click()
    expect(page.get_by_text("Browser smoke passed.").first).to_be_visible(timeout=20000)
    expect(page.get_by_role("button", name=marked)).to_have_count(0)
