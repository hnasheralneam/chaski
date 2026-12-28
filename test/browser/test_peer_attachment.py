"""A peer-supplied HTML attachment must never become a document on Chaski's origin."""
from urllib.parse import urlparse

from playwright.sync_api import Error as PlaywrightError
from playwright.sync_api import expect

from a11y import assert_accessible
from harness import eventually


def test_peer_html_attachment_never_executes_on_chaski_origin(browser, stacks):
    stack = stacks(relay=True)
    context = browser.new_context(base_url=stack.base)
    page = context.new_page()
    stack.login(context)

    canary_requests = []
    context.on(
        "request",
        lambda request: canary_requests.append(request.url)
        if urlparse(request.url).path == "/api/sessions" and "canary=1" in request.url
        else None,
    )

    # Join the fake relay through the real peer manager. The relay's backfill contains a message with an HTML and
    # a PNG attachment.
    relay_host = urlparse(stack.relay_url).netloc
    invite = f"chaski://{relay_host}?invite=browser"
    joined = context.request.post(
        stack.base + "/api/peers/servers/join",
        data={"invite_url": invite, "display_name": "Browser"},
        headers={"Origin": stack.base},
    )
    assert joined.ok, joined.text()
    server = joined.json()

    eventually(
        lambda: next(
            (s for s in context.request.get(stack.base + "/api/peers/servers").json()["servers"]
             if s["id"] == server["id"] and s["status"] == "connected"),
            None,
        ),
        message="the peer manager to connect to the fake relay",
    )
    channels = eventually(
        lambda: [c for c in context.request.get(
            stack.base + f"/api/peers/servers/{server['id']}/channels"
        ).json()["channels"] if c["remote_id"] == "general"] or None,
        message="the general channel to be stored",
    )
    channel = channels[0]
    eventually(
        lambda: any(m["body"] == "Look at these files" for m in context.request.get(
            stack.base + f"/api/peers/channels/{channel['id']}/messages"
        ).json()["messages"]),
        message="the relay backfill to store the peer message",
    )

    page.goto(f"/#/groups/{server['fingerprint']}/general")
    expect(page.get_by_text("Look at these files")).to_be_visible(timeout=20000)

    # The HTML attachment is offered as a download link, never as an inline document or frame.
    link = page.locator('a[href*="/attachments/evil-html"]')
    expect(link).to_be_visible()
    assert page.locator(
        'iframe[src*="evil-html"], object[src*="evil-html"], embed[src*="evil-html"]'
    ).count() == 0
    href = link.get_attribute("href")
    assert href

    fetched = page.evaluate(
        """async (url) => {
            const response = await fetch(url);
            return {
                status: response.status,
                type: response.headers.get('content-type'),
                disposition: response.headers.get('content-disposition'),
                nosniff: response.headers.get('x-content-type-options'),
            };
        }""",
        href,
    )
    assert fetched["status"] == 200, fetched
    assert fetched["type"] == "application/octet-stream", fetched
    assert (fetched["disposition"] or "").startswith("attachment"), fetched
    assert fetched["nosniff"] == "nosniff", fetched

    # Open the hostile file as a top-level navigation. The browser must download it rather than render it.
    attack = context.new_page()
    try:
        attack.goto(href, wait_until="load")
    except PlaywrightError:
        pass  # Chromium refused to navigate because a download started.
    if not attack.is_closed():
        attack.wait_for_load_state("networkidle")
        attack.evaluate("() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))")
        assert attack.evaluate("() => window.__PWNED__ || null") is None
        assert attack.evaluate("() => document.title") != "EXECUTED"
    page.wait_for_load_state("networkidle")
    assert canary_requests == [], f"an HTML attachment made an authenticated API call: {canary_requests}"

    # A raster image remains displayable inline, sandboxed, with the file name preserved.
    image = page.locator('img[alt="photo.png"]')
    expect(image).to_be_visible()
    page.wait_for_function(
        """() => {
            const img = document.querySelector('img[alt="photo.png"]');
            return Boolean(img && img.complete && img.naturalWidth > 0);
        }"""
    )
    assert_accessible(page, "peer channel view")
    image_fetch = page.evaluate(
        """async (url) => {
            const response = await fetch(url);
            return {
                status: response.status,
                type: response.headers.get('content-type'),
                disposition: response.headers.get('content-disposition'),
                csp: response.headers.get('content-security-policy'),
                nosniff: response.headers.get('x-content-type-options'),
            };
        }""",
        image.get_attribute("src"),
    )
    assert image_fetch["status"] == 200, image_fetch
    assert image_fetch["type"] == "image/png", image_fetch
    assert (image_fetch["disposition"] or "").startswith("inline"), image_fetch
    assert "sandbox" in (image_fetch["csp"] or ""), image_fetch
    assert image_fetch["nosniff"] == "nosniff", image_fetch
    assert canary_requests == [], f"an HTML attachment made an authenticated API call: {canary_requests}"
