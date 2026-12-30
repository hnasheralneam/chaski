"""A site can be looked at as it was, and go back to an earlier version, from its preview."""
import os

from playwright.sync_api import expect

from a11y import assert_accessible


def test_view_and_go_back_to_a_version(browser, stacks):
    stack = stacks(scenario="answer")
    context = browser.new_context(base_url=stack.base, viewport={"width": 1440, "height": 900})
    page = context.new_page()
    stack.login(context)
    folder = stack.home / "workspace" / "demo"  # sites are only served from the workspace or /projects
    folder.mkdir(parents=True)

    def publish(text):
        (folder / "index.html").write_text(f"<!doctype html><title>x</title><h1>{text}</h1>")
        response = context.request.post("/api/sites", headers={"Origin": stack.base}, data={
            "id": "demo", "title": "Demo", "kind": "static", "root_dir": str(folder)})
        assert response.status == 201, response.text()

    publish("First look")
    publish("Second look")
    page.goto("/")
    page.locator("nav").get_by_role("button", name="Sites").first.click()
    page.get_by_role("button", name="Preview Demo").click()
    panel = page.get_by_role("complementary", name="Site preview")
    site = panel.frame_locator("iframe")
    expect(site.get_by_role("heading", name="Second look")).to_be_visible(timeout=20000)

    panel.get_by_role("button", name="Versions").click()
    dialog = page.get_by_role("dialog", name="Versions of Demo")
    expect(dialog.get_by_role("listitem")).to_have_count(2)
    expect(dialog.get_by_role("listitem").first).to_contain_text("Current")
    assert_accessible(page, "site versions")
    if shot := os.environ.get("SHOT"):
        page.screenshot(path=shot)
    with context.expect_page() as opened:
        dialog.get_by_role("link", name="View version 1").click()
    expect(opened.value.get_by_role("heading", name="First look")).to_be_visible(timeout=20000)

    dialog.get_by_role("button", name="Go back to version 1").click()
    page.get_by_role("dialog", name="Go back to version 1?").get_by_role("button", name="Go back").click()
    expect(dialog.get_by_role("listitem")).to_have_count(3)
    expect(dialog.get_by_role("listitem").first).to_contain_text("Went back to version 1")
    expect(dialog.get_by_role("listitem").first).to_contain_text("Current")
    dialog.get_by_role("button", name="Done").click()
    expect(site.get_by_role("heading", name="First look")).to_be_visible(timeout=20000)
    assert "First look" in (folder / "index.html").read_text()
