"""Live acceptance test for a disposable Enterprise stack with a working model.

Run with embedded chat, then again with external Relay and fresh users.
Set SMOKE_URL, SMOKE_USER_COOKIE and SMOKE_ADMIN_COOKIE (session values from
two signed-in browsers), SMOKE_CHANNELS=general,engineering and
SMOKE_DELETE_USER=smoke-... matching the disposable non-admin login.
Requires Playwright for Python and Chromium. The last step deletes this account.
"""
import os
import time
import uuid
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright


def eventually(check):
    deadline = time.monotonic() + 60
    while time.monotonic() < deadline:
        result = check()
        if result:
            return result
        time.sleep(1)
    raise AssertionError(f"Timed out waiting for {check.__name__}")


def run(browser):
    url = os.environ["SMOKE_URL"].rstrip("/")
    victim = os.environ["SMOKE_DELETE_USER"]
    if not victim.startswith("smoke-"):
        raise ValueError("Use a disposable smoke- account")

    def signed_in(role):
        context = browser.new_context(base_url=url)
        context.add_cookies([dict(name="chaski_relay_session", url=url,
                                  value=os.environ[f"SMOKE_{role}_COOKIE"])])
        return context

    user = signed_in("USER")
    admin = signed_in("ADMIN")

    def get(context, path):
        return context.request.get(path, fail_on_status_code=True).json()

    me = get(user, "/console/api/me")["user"]
    actor = get(admin, "/console/api/me")["user"]
    assert me["username"] == victim and not me["is_admin"] and actor["is_admin"]
    assert actor["id"] != me["id"]
    page = user.new_page()
    page.goto("/")
    admin.new_page().goto("/")
    for ctx in (user, admin):
        eventually(lambda c=ctx: get(c, "/console/api/my/ready")["ready"])

    def connected(context):
        address = get(context, "/api/config/settings")["system"]["team"]["chat_url"]
        endpoint = urlparse(address)
        return next((s for s in get(context, "/api/peers/servers")["servers"] or []
                     if s["status"] == "connected" and urlparse(s["url"]).netloc == endpoint.netloc
                     and urlparse(s["url"]).path.rstrip("/") == endpoint.path.rstrip("/")), None)

    server = eventually(lambda: connected(user))
    observer = eventually(lambda: connected(admin))
    assert server["fingerprint"] == observer["fingerprint"]
    path = "/api/peers/servers/" + observer["id"] + "/channels"

    def member_present():
        return any(m["id"] == server["member_id"] for m in get(admin, path)["members"])

    eventually(member_present)
    channels = get(user, "/api/peers/servers/" + server["id"] + "/channels")["channels"]
    expected = set(os.environ["SMOKE_CHANNELS"].split(","))
    assert "general" in expected and len(expected) > 1
    assert expected == {c["name"] for c in channels if c["kind"] == "channel"}
    channel = next(c for c in channels if c["name"] == "general")
    endpoint = "/api/peers/channels/" + channel["id"] + "/messages"
    marker = "smoke-" + uuid.uuid4().hex
    user.request.post(endpoint, data={"body": marker, "mode": "human"}, fail_on_status_code=True)
    page.goto("/#/groups/" + server["fingerprint"] + "/general")
    row = page.locator('[id^="peer-"]').filter(has_text=marker).first
    row.get_by_label("Discuss in a new personal session").click(timeout=30000)
    page.get_by_text("Start private session", exact=True).click()
    share = page.get_by_role("button", name="Share draft back", exact=False)
    expect(share).to_be_enabled(timeout=90000)
    share.click()
    dialog = page.get_by_role("dialog")
    reply = "Reviewed " + marker
    dialog.get_by_label("Draft", exact=True).first.fill(reply)
    dialog.get_by_role("button", name="Send as you").click()
    eventually(lambda: any(m["body"] == reply and m["sender_type"] == "human"
                           for m in get(user, endpoint)["messages"]))
    admin.request.delete("/console/api/admin/users/" + me["id"], fail_on_status_code=True)
    eventually(lambda: not member_present())
    assert user.request.get("/api/peers/servers", max_redirects=0).status in (401, 403)


if __name__ == "__main__":
    with sync_playwright() as playwright:
        run(playwright.chromium.launch())
