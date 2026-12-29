"""A working subagent shows as a card with its running time and turns, and as an ordinary step once it is done."""
import re

from playwright.sync_api import expect

from a11y import assert_accessible


def test_working_subagents_show_time_and_turns(browser, stacks):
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

    foreground = page.get_by_role("button", name=re.compile(r"Count files\s*Subagent working"))
    background = page.get_by_role("button", name=re.compile(r"Read notes\s*Subagent working"))
    for card in (foreground, background):
        expect(card).to_contain_text(re.compile(r"\ds · 1 turn(?!s)"), timeout=20000)
    # Later turns and seconds arrive without a reload.
    for card in (foreground, background):
        expect(card).to_contain_text(re.compile(r"[2-9]s · 2 turns"), timeout=10000)
    assert_accessible(page, "working subagents")

    # Turns taken while its transcript is open show as soon as the reader is back.
    background.click()
    expect(page.get_by_text("Subagent in ")).to_be_visible(timeout=10000)
    expect(page.get_by_text("sleep 2; echo 2").first).to_be_visible(timeout=10000)
    page.get_by_role("button", name="Main session", exact=True).click()
    expect(background).to_contain_text("3 turns", timeout=1500)

    expect(page.get_by_text("All delegated work is done.").first).to_be_visible(timeout=20000)
    expect(foreground).to_have_count(0)
    expect(background).to_have_count(0, timeout=20000)
    assert errors == [], f"uncaught page errors: {errors}"
