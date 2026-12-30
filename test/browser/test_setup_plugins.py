"""Setup ends with recommended plugins, which can be installed or skipped. What GitHub would answer is scripted."""
from playwright.sync_api import expect

from a11y import assert_accessible

NAMES = {"office": "Office", "desktop": "Desktop", "playwright": "Playwright", "qa-tester": "QA Tester"}


def open_last_step(browser, stack, catalog):
    context = browser.new_context(base_url=stack.base, reduced_motion="reduce")
    page = context.new_page()
    stack.login(context)

    def without_model(route):
        response = route.fetch()
        body = response.json()
        body["settings"]["system"]["model_problem"] = "there is no default model"
        route.fulfill(response=response, json=body)

    page.route("**/api/bootstrap*", without_model)
    page.route("**/api/plugins/catalog*", catalog)
    page.goto("/")
    expect(page.get_by_text("Step 1 of 4")).to_be_visible(timeout=20000)
    page.locator("section[aria-labelledby=setup-step] .MuiListItemButton-root").first.click()
    page.get_by_role("button", name="test-model").first.click()
    page.get_by_role("button", name="Continue").click()
    expect(page.get_by_role("heading", name="Add recommended plugins")).to_be_visible()
    return page


def test_setup_installs_a_recommended_plugin(browser, stacks):
    stack = stacks(scenario="answer")

    def entry(plugin):
        return {"id": plugin, "name": NAMES[plugin], "description": f"About {NAMES[plugin]}", "version": "1.0.0", "icon": "extension",
                "nav": NAMES[plugin], "has_ui": False, "has_skill": False, "tools": [], "actions": [], "env": [],
                "installed": False, "update_available": False}

    page = open_last_step(browser, stack, lambda r: r.fulfill(
        json={"repo": "o/r", "ref": "main", "path": "plugins", "plugins": [entry(p) for p in NAMES]}))
    page.route("**/api/plugins/install", lambda r: r.fulfill(json={"plugins": [
        {**entry(r.request.post_data_json["id"]), "enabled": True, "opens": [], "missing_env": []}]}))

    expect(page.get_by_role("button", name="Install ")).to_have_count(3)
    expect(page.get_by_text("QA Tester")).to_have_count(0)
    assert_accessible(page, "recommended plugins in setup")
    page.get_by_role("button", name="Install Office").click()
    expect(page.get_by_text("Installed", exact=True)).to_be_visible()
    expect(page.get_by_role("button", name="Install ")).to_have_count(2)

    page.get_by_role("button", name="Start using Chaski").click()
    expect(page.get_by_role("heading", name="Add recommended plugins")).to_have_count(0)


def test_setup_can_be_finished_offline(browser, stacks):
    page = open_last_step(browser, stacks(scenario="answer"), lambda r: r.fulfill(status=502, json={"error": "GitHub cannot be reached"}))
    expect(page.get_by_text("The plugins could not be loaded: GitHub cannot be reached")).to_be_visible()
    expect(page.get_by_role("button", name="Try again")).to_be_visible()
    page.get_by_role("button", name="Start using Chaski").click()
    expect(page.get_by_role("heading", name="Add recommended plugins")).to_have_count(0)
