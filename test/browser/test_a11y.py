"""Accessibility checks for key views using the vendored axe-core bundle.

Each test drives a real Chaski stack in Chromium, waits for the view to render, and runs
axe with the WCAG 2.x A/AA and best-practice rule set. See ``a11y.py`` for the severity
policy and ``vendor/README.md`` for the pinned axe-core version.
"""
from __future__ import annotations

from playwright.sync_api import expect

from a11y import assert_accessible


def _login_page(browser, stacks):
    stack = stacks()
    context = browser.new_context(base_url=stack.base)
    page = context.new_page()
    stack.login(context)
    return stack, context, page


def _nav(page, name: str):
    page.locator("nav").first.get_by_role("button", name=name).first.click()


def test_login_screen_has_no_accessibility_violations(browser, stacks):
    stack = stacks()
    context = browser.new_context(base_url=stack.base)
    page = context.new_page()
    try:
        page.goto("/")
        expect(page.get_by_role("dialog", name="Unlock Chaski")).to_be_visible(timeout=20000)
        # Wait for the dialog fade-in and autoFocus label color transition to settle before sampling contrast.
        page.wait_for_timeout(500)
        assert_accessible(page, "login screen")
    finally:
        context.close()


def test_main_views_have_no_accessibility_violations(browser, stacks):
    stack, context, page = _login_page(browser, stacks)
    try:
        page.goto("/")
        expect(page.get_by_role("textbox", name="Message")).to_be_visible(timeout=20000)
        expect(page.get_by_text("What needs doing?")).to_be_visible(timeout=20000)

        views = [
            ("chat start view", lambda: None),
            (
                "groups view",
                lambda: (
                    _nav(page, "Groups"),
                    expect(page.get_by_role("button", name="Join group", exact=True)).to_be_visible(timeout=20000),
                ),
            ),
            (
                "wiki view",
                lambda: (
                    _nav(page, "Wiki"),
                    expect(page.get_by_text("No pages yet.")).to_be_visible(timeout=20000),
                ),
            ),
            (
                "tasks view",
                lambda: (
                    _nav(page, "Tasks"),
                    expect(page.get_by_text("Nothing is scheduled.")).to_be_visible(timeout=20000),
                ),
            ),
            (
                "usage view",
                lambda: (
                    _nav(page, "Search"),
                    page.get_by_placeholder("Search or run a command").fill("Usage"),
                    page.get_by_role("option", name="Usage").first.click(),
                    expect(page.get_by_role("heading", name="Usage")).to_be_visible(timeout=20000),
                ),
            ),
            (
                "tools view",
                lambda: (
                    _nav(page, "Tools"),
                    expect(page.get_by_role("heading", name="Prompt and tools")).to_be_visible(timeout=20000),
                    expect(page.get_by_role("heading", name="System prompt")).to_be_visible(timeout=20000),
                ),
            ),
        ]

        failures: list[str] = []
        for label, prepare in views:
            prepare()
            try:
                assert_accessible(page, label)
            except AssertionError as exc:
                failures.append(str(exc))
        assert not failures, "\n\n".join(failures)
    finally:
        context.close()


def test_settings_view_has_no_accessibility_violations(browser, stacks):
    stack, context, page = _login_page(browser, stacks)
    try:
        page.goto("/")
        expect(page.get_by_role("textbox", name="Message")).to_be_visible(timeout=20000)
        _nav(page, "Settings")
        expect(page.get_by_role("heading", name="Settings")).to_be_visible(timeout=20000)
        expect(page.get_by_role("heading", name="Appearance")).to_be_visible(timeout=20000)
        assert_accessible(page, "settings view")
    finally:
        context.close()
