"""The Tools page says which plugins have a newer version, and updates them. What GitHub would answer is scripted."""
from playwright.sync_api import expect

from a11y import assert_accessible


def test_plugin_update_is_offered_and_installed(browser, stacks):
    stack = stacks(plugins=("office", "wayagent"))
    context = browser.new_context(base_url=stack.base)
    page = context.new_page()
    stack.login(context)
    plugins = context.request.get("/api/plugins").json()["plugins"]
    office = next(p for p in plugins if p["id"] == "office")
    way = next(p for p in plugins if p["id"] == "wayagent")
    old = office["version"]
    published = {"office": "99.1.0", "wayagent": way["version"]}

    def entry(p):
        return {**{k: p[k] for k in ("id", "name", "description", "icon", "nav", "has_ui", "has_skill", "tools", "actions", "env")},
                "version": published[p["id"]], "installed": True, "installed_version": p["version"],
                "update_available": p["version"] != published[p["id"]]}

    def install(route):
        chosen = next(p for p in plugins if p["id"] == route.request.post_data_json["id"])
        chosen["version"] = published[chosen["id"]]
        route.fulfill(json={"plugins": plugins})

    page.route("**/api/plugins/updates", lambda r: r.fulfill(
        json={"updates": {p["id"]: published[p["id"]] for p in plugins if p["version"] != published[p["id"]]}}))
    page.route("**/api/plugins/catalog*", lambda r: r.fulfill(
        json={"repo": "o/r", "ref": "main", "path": "plugins", "plugins": [entry(p) for p in plugins]}))
    page.route("**/api/plugins/install", install)

    page.goto("/#/tools")
    update = page.get_by_role("button", name="Update to 99.1.0")
    expect(update).to_have_count(1, timeout=20000)
    assert_accessible(page, "plugins with an update")

    page.get_by_role("button", name="Official plugins", exact=True).click()
    dialog = page.get_by_role("dialog")
    expect(dialog.get_by_text(f"{old} → 99.1.0")).to_be_visible()
    # Only the one with a newer version says so.
    expect(dialog.get_by_role("button", name="Reinstall")).to_have_count(1)
    assert_accessible(page, "official plugins with an update")
    dialog.get_by_role("button", name="Update", exact=True).click()
    expect(dialog.get_by_role("status")).to_have_text("Office 99.1.0 is installed.")
    expect(dialog.get_by_role("button", name="Reinstall")).to_have_count(2)
    dialog.get_by_role("button", name="Close").click()
    expect(update).to_have_count(0)

    # The button in the list does the same without the dialog.
    published["wayagent"] = "99.2.0"
    page.reload()
    page.get_by_role("button", name="Update to 99.2.0").click()
    expect(page.get_by_text("99.2.0", exact=True)).to_be_visible()
    expect(page.get_by_role("button", name="Update to 99.2.0")).to_have_count(0)


def test_missing_variables_are_readable_in_both_schemes(browser, stacks):
    stack = stacks(plugins=("qa-tester",))
    for scheme in ("light", "dark"):
        context = browser.new_context(base_url=stack.base, color_scheme=scheme, reduced_motion="reduce")
        page = context.new_page()
        stack.login(context)
        page.route("**/api/plugins/updates", lambda r: r.fulfill(json={"updates": {}}))
        page.goto("/#/tools")
        label = page.get_by_text("missing QA_REPORT_URL")
        expect(label).to_be_visible(timeout=20000)
        label.scroll_into_view_if_needed()
        expect(page.locator("html")).to_have_attribute("data-theme", scheme)
        assert_accessible(page, f"plugin with missing variables, {scheme}")
        context.close()
