"""Jumps within a chat scroll smoothly: from the question rail, to the latest message, and to a search result."""
from playwright.sync_api import expect

from harness import eventually

TURNS = 75

# Clicks a dot and records on every frame how far its question is from the top of the chat.
GLIDE = """async ([index, wheelAfter]) => {
  const dots = document.querySelectorAll('nav[aria-label="Your questions"] button');
  const dot = dots[index < 0 ? dots.length + index : index];
  const text = dot.getAttribute('aria-label').slice(0, 12);
  const find = () => [...document.querySelectorAll('[data-turn]')].find((t) => t.textContent.includes(text));
  const box = document.querySelector('[data-turn]').parentElement.parentElement;
  const seen = [];
  dot.click();
  const start = performance.now();
  let wheeled = false;
  while (performance.now() - start < 1100) {
    await new Promise(requestAnimationFrame);
    if (wheelAfter && !wheeled && performance.now() - start > wheelAfter) {
      wheeled = true;
      box.dispatchEvent(new WheelEvent('wheel', { bubbles: true, deltaY: 1 }));
    }
    const turn = find();
    if (turn) seen.push(turn.getBoundingClientRect().top - box.getBoundingClientRect().top);
  }
  return seen;
}"""


# Records the chat's distance from its end, and which turn is lit up, on every frame until stopped.
RECORD = """() => {
  const box = [...document.querySelectorAll('[data-turn]')].find((t) => t.offsetParent).parentElement.parentElement;
  window.record = { ends: [], lit: '', on: true };
  const tick = () => {
    window.record.ends.push(box.isConnected ? box.scrollHeight - box.scrollTop - box.clientHeight : -1);
    const lit = document.getAnimations().find((a) => a.effect.target?.closest?.('[data-turn]') && a.effect.getComputedTiming().duration === 1400);
    if (lit) window.record.lit = lit.effect.target.textContent;
    if (window.record.on) requestAnimationFrame(tick);
  };
  tick();
}"""
STOP = "() => { window.record.on = false; return window.record; }"


def search(page, text):
    page.locator("nav").get_by_role("button", name="Search").first.click()
    page.get_by_role("dialog").get_by_role("combobox").fill(text)
    hit = page.get_by_role("dialog").get_by_role("option").filter(has_text="You,").first
    expect(hit).to_be_visible(timeout=10000)
    return hit


def open_long_chat(browser, stack, **context_options):
    context = browser.new_context(base_url=stack.base, **context_options)
    stack.login(context)
    return context


def seed(context, stack) -> str:
    api = context.request
    headers = {"Origin": stack.base}
    at = "/api/sessions/" + api.post("/api/sessions", headers=headers).json()["id"]
    for i in range(TURNS):
        sent = api.post(f"{at}/messages", data={"text": f"question {i:03d}\n" + "more\n" * 5}, headers=headers)
        assert sent.status == 202, sent.text()

        def answered():
            detail = api.get(at).json()
            kinds = [e["kind"] for e in detail["events"]]
            asked = [e for e in detail["events"] if e["kind"] == "user/message"]
            return (detail["session"]["status"] == "idle" and kinds[-1] != "user/message"
                    and asked and f"question {i:03d}" in str(asked[-1]["payload"]))

        eventually(answered, interval=0.02, message=f"answer {i}")
    return at.rsplit("/", 1)[1]


def assert_smooth(seen, *, down):
    assert abs(seen[-1] - 16) < 2, f"did not land on the question: {seen[-1]}"
    assert len({round(x) for x in seen}) >= 8, f"jumped instead of scrolling: {seen}"
    steps = [b - a for a, b in zip(seen, seen[1:])]
    assert all(s <= 1 if down else s >= -1 for s in steps), f"moved back and forth: {seen}"


def test_question_rail_scrolls_smoothly(browser, stacks):
    stack = stacks(scenario="answer")
    context = open_long_chat(browser, stack)
    session = seed(context, stack)
    page = context.new_page()
    errors = []
    page.on("pageerror", lambda exc: errors.append(str(exc)))
    page.goto(f"/#/chat/{session}")
    rail = page.get_by_role("navigation", name="Your questions")
    expect(rail).to_be_visible(timeout=20000)
    page.wait_for_timeout(500)

    assert_smooth(page.evaluate(GLIDE, [-10, 0]), down=False)  # already drawn
    assert_smooth(page.evaluate(GLIDE, [-50, 0]), down=False)  # drawn on demand
    assert_smooth(page.evaluate(GLIDE, [2, 0]), down=False)
    assert_smooth(page.evaluate(GLIDE, [-12, 0]), down=True)  # too far to draw everything between

    stopped = page.evaluate(GLIDE, [-20, 200])
    assert abs(stopped[-1] - 16) > 50, "the glide ignored the reader's wheel"
    assert abs(stopped[-1] - stopped[-10]) < 2, "the glide went on after the reader's wheel"

    # The button glides to the end, also from turns that are not drawn together with it, and then goes away.
    page.evaluate(GLIDE, [2, 0])
    latest = page.get_by_role("button", name="Jump to latest")
    page.evaluate(RECORD)
    latest.click()
    page.wait_for_timeout(1200)
    ends = page.evaluate(STOP)["ends"]
    assert abs(ends[-1]) < 2 and len({round(x) for x in ends}) >= 8, ends
    expect(latest).to_have_count(0)

    # A result in the chat on screen scrolls there from where the reader is, and lights up.
    hit = search(page, "question 068")
    page.evaluate(RECORD)
    hit.click()
    page.wait_for_timeout(1200)
    seen = page.evaluate(STOP)
    assert len({round(x) for x in seen["ends"]}) >= 8 and -1 not in seen["ends"], seen
    assert "question 068" in seen["lit"] and "question 069" not in seen["lit"], seen["lit"]

    # From another view it is there at once.
    page.goto("/#/settings")
    page.wait_for_timeout(300)
    search(page, "question 030").click()
    question = page.locator("[data-turn]").filter(has_text="question 030")
    expect(question).to_be_in_viewport(timeout=5000)

    # So it is in a page that just loaded, where the result is found before its chat is.
    fresh = context.new_page()
    fresh.goto("/")
    search(fresh, "question 003").click()
    expect(fresh.locator("[data-turn]").filter(has_text="question 003")).to_be_in_viewport(timeout=10000)

    still = open_long_chat(browser, stack, reduced_motion="reduce").new_page()
    still.goto(f"/#/chat/{session}")
    expect(still.get_by_role("navigation", name="Your questions")).to_be_visible(timeout=20000)
    still.wait_for_timeout(500)
    seen = still.evaluate(GLIDE, [-10, 0])
    assert abs(seen[-1] - 16) < 2 and len({round(x) for x in seen}) <= 2, seen
    assert errors == [], f"uncaught page errors: {errors}"
