"""Automatic patches are switched in Settings, or the page says why they cannot be."""
import os

from a11y import assert_accessible
from playwright.sync_api import expect


def test_automatic_patches(browser, stacks):
    stack = stacks(scenario="smoke")
    context = browser.new_context(base_url=stack.base)
    page = context.new_page()
    stack.login(context)

    # The build under test is no release, so the server itself refuses.
    page.goto("/#/settings/updates")
    switch = page.get_by_role("switch", name="Automatic patches").or_(page.get_by_role("checkbox", name="Automatic patches"))
    expect(switch).to_be_disabled(timeout=20000)
    expect(page.get_by_text("Only versioned releases can install patches by themselves.")).to_be_visible()

    status = {"installed": "v1.0.0", "channel": "release", "state": "available", "available": "v1.0.1", "patch": "v1.0.1", "automatic": False}
    sent = []

    def switched(route):
        sent.append(route.request.post_data_json)
        status["automatic"] = route.request.post_data_json["on"]
        route.fulfill(json=status)

    def bootstrap(route):
        response = route.fetch()
        route.fulfill(response=response, json={**response.json(), "updates": status})

    page.route("**/api/bootstrap*", bootstrap)
    page.route("**/api/updates", lambda route: route.fulfill(json=status))
    page.route("**/api/updates/automatic", switched)
    page.reload()
    expect(switch).to_be_enabled(timeout=20000)
    expect(switch).not_to_be_checked()
    switch.click()
    expect(switch).to_be_checked()
    expect(page.get_by_text("v1.0.1 will be installed tonight.")).to_be_visible()
    assert_accessible(page, "automatic patches")
    if shots := os.getenv("SHOTS"):
        page.screenshot(path=f"{shots}/automatic-patches.png")
    switch.click()
    expect(switch).not_to_be_checked()
    assert sent == [{"on": True}, {"on": False}]

    # Chaski Enterprise updates the instances it manages.
    status.update(managed=True, automatic=False, automatic_blocked="Chaski Enterprise updates this instance.")
    page.reload()
    expect(page.get_by_text("Updated by Chaski Enterprise")).to_be_visible(timeout=20000)
    expect(page.get_by_text("v1.0.1 is available")).to_be_visible()
    expect(switch).to_have_count(0)
    expect(page.get_by_role("button", name="Upgrade to")).to_have_count(0)
    expect(page.get_by_text("Upgrade by hand")).to_have_count(0)
    if shots := os.getenv("SHOTS"):
        page.screenshot(path=f"{shots}/managed.png")
