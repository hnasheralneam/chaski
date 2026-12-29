"""The pull-request browser smoke: a real binary, a real database, and the shared scripted model."""
from playwright.sync_api import expect

from a11y import assert_accessible


def test_pr_smoke_chat_approval_question_settings_reload(browser, stacks):
    stack = stacks(scenario="smoke")
    context = browser.new_context(base_url=stack.base)
    page = context.new_page()
    errors = []
    page.on("pageerror", lambda exc: errors.append(str(exc)))
    stack.login(context)

    page.goto("/")
    composer = page.get_by_role("textbox", name="Message")
    expect(composer).to_be_visible(timeout=20000)
    composer.fill("hello smoke")
    composer.press("Enter")

    # The scripted model asks permission to remove a file, which matches the default approval rule.
    approval = page.get_by_role("group", name="Approval needed")
    expect(approval).to_be_visible(timeout=20000)
    expect(approval).to_have_css("animation-name", "riseIn")
    expect(approval).to_contain_text("I need to clear a leftover test file.")
    assert_accessible(page, "approval card")
    approval.get_by_role("button", name="Allow once").click()

    # After the approved tool runs, the next scripted step asks a structured question.
    question = page.get_by_role("group", name="Question from Chaski")
    expect(question).to_be_visible(timeout=20000)
    expect(question).to_have_css("animation-name", "riseIn")
    assert_accessible(page, "question card")
    question.get_by_text("Blue", exact=True).click()
    question.get_by_role("button", name="Send answer").click()

    expect(page.get_by_text("Browser smoke passed.").first).to_be_visible(timeout=20000)
    assert_accessible(page, "chat conversation view")

    # The session, its events, and the final answer survive a full reload.
    page.reload()
    expect(page.get_by_text("Browser smoke passed.").first).to_be_visible(timeout=20000)

    page.locator("nav").get_by_role("button", name="Settings").click()
    expect(page.locator("nav").get_by_role("button", name="Settings")).to_have_attribute("aria-current", "page")
    assert errors == [], f"uncaught page errors: {errors}"
