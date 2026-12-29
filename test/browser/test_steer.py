"""Messages sent while Chaski works, and the setting for long runs."""
import re

from playwright.sync_api import expect

from a11y import assert_accessible


def test_a_message_reaches_the_running_turn(browser, stacks):
    stack = stacks(scenario="steer")
    context = browser.new_context(base_url=stack.base)
    page = context.new_page()
    stack.login(context)
    page.goto("/")
    composer = page.get_by_role("textbox", name="Message")
    composer.fill("draw a circle")
    composer.press("Enter")
    expect(page.get_by_role("button", name="Stop")).to_be_visible(timeout=20000)

    composer.fill("make it blue")
    page.get_by_role("button", name="When to send").click()
    for label in ("With the next tool call", "When Chaski finishes", "Stop and send now"):
        expect(page.get_by_role("menuitem", name=re.compile(label))).to_be_visible()
    assert_accessible(page, "send menu", rules={"region": {"enabled": False}})  # menus open outside the landmarks
    page.keyboard.press("Escape")
    composer.press("Enter")
    expect(page.get_by_role("list", name="Queued messages").get_by_text("With the next tool call")).to_be_visible()

    expect(page.get_by_text("Blue it is.").first).to_be_visible(timeout=20000)
    expect(page.get_by_role("list", name="Queued messages")).to_have_count(0)
    expect(page.get_by_text("Stopped", exact=True)).to_have_count(0)


def test_step_check_setting(browser, stacks):
    stack = stacks(scenario="answer")
    context = browser.new_context(base_url=stack.base)
    page = context.new_page()
    stack.login(context)
    page.goto("/#/settings")
    mode = page.get_by_role("combobox", name="During long runs")
    expect(mode).to_have_text("Keep working without a limit", timeout=20000)
    mode.click()
    page.get_by_role("option", name="Pause and wait for me").click()
    expect(page.get_by_role("spinbutton", name="Pause after this many steps")).to_have_value("250")
    expect(page.get_by_text("Keep going while the plan is unfinished")).to_be_visible()
