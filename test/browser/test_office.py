"""Office files open beside the chat, follow the agent's changes, and can be edited, with the real plugin."""
import json
import subprocess

from playwright.sync_api import expect

from a11y import assert_accessible
from harness import ROOT, eventually

TOOL = ROOT / "plugins" / "office" / "tools" / "bin" / "office.mjs"


def office(command, **args):
    subprocess.run(["node", str(TOOL), command], input=json.dumps(args), text=True, check=True, capture_output=True)


def tiny_pdf(*pages):
    """A PDF with one line of text on each page."""
    objects = ["<< /Type /Catalog /Pages 2 0 R >>",
               f"<< /Type /Pages /Count {len(pages)} /Kids [{' '.join(f'{4 + 2 * i} 0 R' for i in range(len(pages)))}] >>",
               "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"]
    for i, text in enumerate(pages):
        stream = f"BT /F1 24 Tf 40 300 Td ({text}) Tj ET"
        objects += [f"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 400 400] /Resources << /Font << /F1 3 0 R >> >> /Contents {5 + 2 * i} 0 R >>",
                    f"<< /Length {len(stream)} >>\nstream\n{stream}\nendstream"]
    out, offsets = "%PDF-1.4\n", []
    for i, body in enumerate(objects, 1):
        offsets.append(len(out))
        out += f"{i} 0 obj\n{body}\nendobj\n"
    table = "".join(f"{o:010d} 00000 n \n" for o in offsets)
    return (out + f"xref\n0 {len(objects) + 1}\n0000000000 65535 f \n{table}trailer\n<< /Size {len(objects) + 1} /Root 1 0 R >>\nstartxref\n{len(out)}\n%%EOF\n").encode()


def send(page, text):
    composer = page.get_by_role("textbox", name="Message")
    composer.fill(text)
    composer.press("Enter")


def test_spreadsheet_follows_the_agent_and_the_user(browser, stacks, tmp_path):
    stack = stacks(scenario="office", plugins=("office",))
    context = browser.new_context(base_url=stack.base, viewport={"width": 1440, "height": 900})
    page = context.new_page()
    errors = []
    page.on("pageerror", lambda exc: errors.append(str(exc)))
    stack.login(context)
    page.goto("/")
    expect(page.get_by_role("textbox", name="Message")).to_be_visible(timeout=20000)

    # What the agent makes comes into view by itself.
    send(page, "make a budget")
    panel = page.get_by_role("complementary", name="Document Budget.xlsx")
    expect(panel).to_be_visible(timeout=20000)
    expect(panel).to_have_css("animation-name", "slideIn")
    sheet = page.frame_locator("iframe[title='Office']")
    expect(sheet.get_by_role("gridcell", name="Rent", exact=True)).to_be_visible(timeout=20000)
    expect(sheet.get_by_role("gridcell", name="1200", exact=True)).to_be_visible()

    # A change shows up in place, marked, with the earlier value.
    expect(page.get_by_role("link", name="your budget")).to_be_visible(timeout=20000)
    send(page, "raise the rent")
    changed = sheet.get_by_role("gridcell", name="1300", exact=True)
    expect(changed).to_be_visible(timeout=20000)
    expect(changed).to_have_attribute("title", "Was: 1200")
    expect(sheet.get_by_role("button", name="1 changed cell")).to_be_visible()
    page.screenshot(path=str(tmp_path / "sheet.png"))
    expect(page.get_by_role("link", name="your budget")).to_have_count(2, timeout=20000)

    # The user edits a cell; the chat records it, and it can be undone.
    sheet.get_by_role("gridcell", name="90", exact=True).dblclick()
    box = sheet.get_by_role("textbox", name="Value of B3")
    box.fill("95.5")
    box.press("Enter")
    expect(sheet.get_by_role("gridcell", name="95.5", exact=True)).to_be_visible(timeout=20000)
    expect(page.get_by_text("You edited", exact=False)).to_be_visible(timeout=20000)

    session = page.url.split("/chat/")[1].split("?")[0]
    changes = context.request.get(f"{stack.base}/api/sessions/{session}/changes").json()["changes"]
    assert [c["undone"] for c in changes] == [False] * 3
    undone = context.request.post(f"{stack.base}/api/sessions/{session}/changes/{changes[-1]['seq']}/undo", headers={"Origin": stack.base})
    assert undone.ok, undone.text()
    expect(sheet.get_by_role("gridcell", name="90", exact=True)).to_be_visible(timeout=20000)

    # A selection becomes a reference in the message.
    sheet.get_by_role("gridcell", name="Rent", exact=True).click()
    sheet.get_by_role("gridcell", name="1300", exact=True).click(modifiers=["Shift"])
    sheet.get_by_role("button", name="Ask Chaski").click()
    expect(page.get_by_role("textbox", name="Message")).to_have_value("In Budget.xlsx, Budget!A2:B2: ")
    assert_accessible(page, "the document panel", include=["aside[aria-label^='Document']"])

    # Closed, it opens again from the link in the answer.
    panel.get_by_role("button", name="Close").click()
    expect(panel).to_have_count(0)
    page.get_by_role("link", name="your budget").first.click()
    expect(sheet.get_by_role("gridcell", name="Rent", exact=True)).to_be_visible(timeout=20000)

    # So it does from its name in an answer, if there is such a file, and from the step that changed it.
    send(page, "where is it")
    expect(page.get_by_text("nothing is in")).to_be_visible(timeout=20000)
    expect(page.get_by_role("link", name="Other.xlsx")).to_have_count(0)
    page.get_by_role("button", name="Worked for").first.click()
    for opener in (page.get_by_role("link", name="Budget.xlsx", exact=True), page.get_by_role("button", name="Open Budget.xlsx").first):
        panel.get_by_role("button", name="Close").click()
        expect(panel).to_have_count(0)
        opener.click()
        expect(sheet.get_by_role("gridcell", name="Rent", exact=True)).to_be_visible(timeout=20000)
    assert errors == [], f"uncaught page errors: {errors}"


def test_attached_documents_open_outside_the_project_folder(browser, stacks, tmp_path):
    stack = stacks(scenario="answer", plugins=("office",))
    context = browser.new_context(base_url=stack.base, viewport={"width": 1440, "height": 900})
    stack.login(context)
    headers = {"Origin": stack.base}
    office("word", path=str(tmp_path / "Offer.docx"), markdown="# Our offer\n\nDear **Ms Lee**, the price is 10.\n")
    files = {"Report.pdf": tiny_pdf("First page", "Second page", "Third page"), "Offer.docx": (tmp_path / "Offer.docx").read_bytes(), "Broken.pdf": b"not a pdf"}
    attachments = []
    for name, data in files.items():
        saved = context.request.post(f"{stack.base}/api/uploads?name={name}", data=data, headers={**headers, "Content-Type": "application/octet-stream"})
        assert saved.ok, saved.text()
        attachments.append(saved.json())
    project = tmp_path / "project"
    project.mkdir()
    session = context.request.post(f"{stack.base}/api/sessions", data={"workspace_path": str(project)}, headers=headers).json()["id"]
    sent = context.request.post(f"{stack.base}/api/sessions/{session}/messages", data={"text": "look", "mode": "queue", "attachments": attachments}, headers=headers)
    assert sent.ok, sent.text()
    eventually(lambda: "Browser answer." in context.request.get(f"{stack.base}/api/sessions/{session}").text(), message="the answer")

    page = context.new_page()
    errors = []
    page.on("pageerror", lambda exc: errors.append(str(exc)))
    page.goto(f"/#/chat/{session}")
    view = page.frame_locator("iframe[title='Office']")
    page.get_by_role("button", name="Report.pdf").click(timeout=20000)
    expect(view.get_by_text("Page 1 of 3")).to_be_visible(timeout=20000)
    expect(view.locator(".textLayer").get_by_text("First page")).to_be_attached(timeout=20000)
    page.screenshot(path=str(tmp_path / "pdf.png"))
    find = view.get_by_role("searchbox", name="Find in document")
    find.fill("third")
    find.press("Enter")
    expect(view.get_by_text("Page 3 of 3")).to_be_visible(timeout=20000)
    view.get_by_role("button", name="Ask Chaski").click()
    expect(page.get_by_role("textbox", name="Message")).to_have_value("In Report.pdf, page 3: ")

    page.get_by_role("button", name="Offer.docx").click()
    expect(view.get_by_role("article").get_by_text("Our offer")).to_be_visible(timeout=20000)
    page.screenshot(path=str(tmp_path / "word.png"))

    page.get_by_role("button", name="Broken.pdf").click()
    expect(view.get_by_text("This PDF is damaged and cannot be shown.")).to_be_visible(timeout=20000)
    assert errors == [], f"uncaught page errors: {errors}"


def test_slides_open_with_notes_and_follow_the_agent(browser, stacks, tmp_path):
    # The slides are drawn by LibreOffice where there is one, and by the page where there is none. The version before a
    # change is always drawn by the page.
    stack = stacks(scenario="slides", plugins=("office",))
    context = browser.new_context(base_url=stack.base, viewport={"width": 1440, "height": 900})
    page = context.new_page()
    errors = []
    page.on("pageerror", lambda exc: errors.append(str(exc)))
    stack.login(context)
    page.goto("/")
    expect(page.get_by_role("textbox", name="Message")).to_be_visible(timeout=20000)
    send(page, "make a deck")
    expect(page.get_by_role("complementary", name="Document Plan.pptx")).to_be_visible(timeout=20000)
    view = page.frame_locator("iframe[title='Office']")
    expect(view.get_by_text("Slide 1 of 2")).to_be_visible(timeout=40000)
    expect(view.get_by_role("note", name="Speaker notes")).to_have_text("Say hello.")
    expect(page.get_by_role("link", name="your deck")).to_be_visible(timeout=20000)

    send(page, "rename it")
    before = view.get_by_role("button", name="Before")
    expect(before).to_be_visible(timeout=40000)
    expect(view.locator(".page").get_by_text("Second title")).to_be_attached(timeout=20000)
    before.click()
    slide = view.get_by_role("group", name="Slide 1", exact=True)
    expect(slide.get_by_text("First title")).to_be_visible(timeout=20000)
    page.screenshot(path=str(tmp_path / "slides.png"))
    view.get_by_role("group", name="Slide 2", exact=True).click()
    expect(view.get_by_text("Slide 2 of 2")).to_be_visible()
    chart = view.get_by_role("group", name="Slide 2", exact=True).get_by_role("img", name="Chart. Cost: May 3, June 5")
    expect(chart).to_be_visible(timeout=20000)
    assert_accessible(page, "slides beside the chat", include=["aside[aria-label^='Document']"])
    view.get_by_role("button", name="Ask Chaski").click()
    expect(page.get_by_role("textbox", name="Message")).to_have_value("In Plan.pptx, slide 2: ")
    assert errors == [], f"uncaught page errors: {errors}"


def test_files_from_commands_open_and_the_agent_can_show_them(browser, stacks):
    stack = stacks(scenario="office-command", plugins=("office",))
    context = browser.new_context(base_url=stack.base, viewport={"width": 1440, "height": 900})
    page = context.new_page()
    stack.login(context)
    page.goto("/")
    expect(page.get_by_role("textbox", name="Message")).to_be_visible(timeout=20000)
    panel = page.get_by_role("complementary", name="Document List.csv")
    cell = page.frame_locator("iframe[title='Office']").get_by_role("gridcell", name="Emma", exact=True)
    for number, text in enumerate(("make a list", "show me"), 1):
        send(page, text)
        expect(cell).to_be_visible(timeout=20000)
        expect(page.get_by_text("Done.", exact=True)).to_have_count(number, timeout=20000)
        if number == 1:
            panel.get_by_role("button", name="Close").click()
            expect(panel).to_have_count(0)

    # The panel is still there after a visit to another page or session, and after a reload.
    here = page.evaluate("location.hash")
    other = context.request.post(f"{stack.base}/api/sessions", data={}, headers={"Origin": stack.base}).json()
    for away in ("#/wiki", f"#/chat/{other.get('session', other)['id']}"):
        page.evaluate("(hash) => { location.hash = hash; }", away)
        expect(cell).to_be_hidden()
        page.evaluate("(hash) => { location.hash = hash; }", here)
        expect(cell).to_be_visible(timeout=20000)
    page.reload()
    expect(cell).to_be_visible(timeout=20000)

    # Closed by the user, it stays closed.
    panel.get_by_role("button", name="Close").click()
    page.reload()
    expect(page.get_by_text("Done.", exact=True)).to_have_count(2, timeout=20000)
    page.wait_for_timeout(1000)
    expect(panel).to_have_count(0)

    # The toggle brings it back, also in a new tab, which remembers whether it was open.
    page.get_by_role("button", name="Show side panel").click()
    expect(cell).to_be_visible(timeout=20000)
    page.close()
    page = context.new_page()
    page.goto(f"/{here}")
    panel = page.get_by_role("complementary", name="Document List.csv")
    expect(panel).to_be_visible(timeout=20000)
    page.get_by_role("button", name="Hide side panel").click()
    expect(panel).to_have_count(0)

    # A phone does not cover the chat by itself, but has the toggle.
    page.set_viewport_size({"width": 390, "height": 800})
    page.reload()
    page.get_by_role("button", name="Show side panel").click(timeout=20000)
    expect(page.frame_locator("iframe[title='Office']").get_by_role("gridcell", name="Emma", exact=True)).to_be_visible(timeout=20000)

    # A browser that has not seen the session offers what the agent last worked on.
    fresh = browser.new_context(base_url=stack.base, viewport={"width": 1440, "height": 900})
    stack.login(fresh)
    page = fresh.new_page()
    page.goto(f"/{here}")
    page.get_by_role("button", name="Show side panel").click(timeout=20000)
    expect(page.get_by_role("complementary", name="Document List.csv")).to_be_visible(timeout=20000)


def test_suggestions_wait_for_a_file(browser, stacks):
    stack = stacks(scenario="answer", plugins=("office",))
    context = browser.new_context(base_url=stack.base, viewport={"width": 1440, "height": 900})
    stack.login(context)
    page = context.new_page()
    page.goto("/#/plugin/office")
    page.frame_locator("iframe[title='Office']").get_by_role("button", name="Summarize a PDF").click(timeout=20000)

    # The prompt is in the message, unsent, and a file can join it.
    message = page.get_by_role("textbox", name="Message")
    expect(message).to_have_value("Summarize the PDF I attach: the main points, decisions, dates, and amounts, each with its page.", timeout=20000)
    page.locator("input[type=file]").first.set_input_files({"name": "Report.pdf", "mimeType": "application/pdf", "buffer": tiny_pdf("First page")})
    expect(page.get_by_text("Report.pdf")).to_be_visible(timeout=20000)
    assert not context.request.get(f"{stack.base}/api/sessions").json().get("sessions")
    message.press("Enter")
    expect(page.get_by_text("Browser answer.")).to_be_visible(timeout=20000)
    expect(page.get_by_role("button", name="Report.pdf")).to_be_visible()
