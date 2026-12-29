"""axe-core accessibility checks for Playwright pages.

The pinned axe-core bundle is vendored in ``vendor/axe.min.js`` (see ``vendor/README.md``),
so checks work offline and never execute a floating CDN script.

Severity policy: violations with ``moderate``, ``serious`` or ``critical`` impact fail the
test. ``serious``/``critical`` block assistive technology users (missing names, invalid roles,
bad contrast, broken ARIA); the covered views also pass axe's ``moderate`` checks (landmarks,
list structure, heading order), so those are kept as regressions too. ``minor`` results fail
only when ``report_all=True`` is passed for diagnostics; ``allowed`` contains narrowly-scoped
``(rule_id, target_substring)`` exemptions that must carry a comment at the call site.
"""
from __future__ import annotations

import json
from pathlib import Path
from typing import Iterable, Sequence

from playwright.sync_api import Page

VENDOR = Path(__file__).resolve().parent / "vendor"
AXE_PATH = VENDOR / "axe.min.js"

# WCAG 2.0/2.1/2.2 A+AA rules plus axe's best-practice checks.
AXE_TAGS = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa", "best-practice"]
# Rule impacts that fail the tests. The covered views are clean at every level above minor.
BLOCKING_IMPACTS = {"moderate", "serious", "critical"}


def _inject_axe(page: Page) -> None:
    if page.evaluate("() => typeof window.axe !== 'undefined'"):
        return
    page.add_script_tag(path=str(AXE_PATH))


def run_axe(
    page: Page,
    *,
    include: Sequence[str] | None = None,
    exclude: Sequence[str] | None = None,
    tags: Sequence[str] = AXE_TAGS,
    rules: dict[str, dict] | None = None,
) -> list[dict]:
    """Run axe in the page and return a compact list of violations."""
    _inject_axe(page)
    # Something still fading in has less contrast than it ends up with.
    page.evaluate("""() => Promise.allSettled(document.getAnimations()
        .filter((a) => a.effect.getComputedTiming().endTime !== Infinity).map((a) => a.finished))""")
    context: dict | None = None
    if include or exclude:
        context = {}
        if include:
            context["include"] = [[selector] for selector in include]
        if exclude:
            context["exclude"] = [[selector] for selector in exclude]
    options: dict = {"runOnly": {"type": "tag", "values": list(tags)}}
    if rules:
        options["rules"] = rules
    raw = page.evaluate(
        """async (args) => {
            const results = args.context
                ? await window.axe.run(args.context, args.options)
                : await window.axe.run(args.options);
            return results.violations.map((v) => ({
                id: v.id,
                impact: v.impact || 'minor',
                help: v.help,
                helpUrl: v.helpUrl,
                description: v.description,
                tags: v.tags,
                nodes: v.nodes.map((n) => ({
                    target: n.target,
                    html: n.html,
                    failureSummary: n.failureSummary || '',
                    impact: n.impact || v.impact || 'minor',
                })),
            }));
        }""",
        {"context": context, "options": options},
    )
    return raw


def format_violations(violations: Iterable[dict]) -> str:
    lines: list[str] = []
    for violation in violations:
        lines.append(
            f"[{violation['impact']}] {violation['id']}: {violation['help']} ({violation['helpUrl']})"
        )
        for node in violation["nodes"]:
            target = " ".join(str(t) for t in node["target"])
            summary = " ".join(str(node.get("failureSummary", "")).split())
            html = " ".join(str(node.get("html", "")).split())
            if len(html) > 160:
                html = html[:157] + "..."
            lines.append(f"  - {target}: {summary}")
            if html:
                lines.append(f"    html: {html}")
    return "\n".join(lines)


def _allowed(violation: dict, allowed: Iterable[tuple[str, str]]) -> tuple[bool, list[dict]]:
    """Drop nodes matching a documented (rule_id, target-substring) exemption."""
    exemptions = list(allowed)
    kept: list[dict] = []
    for node in violation["nodes"]:
        target = " ".join(str(t) for t in node["target"])
        if any(rule == violation["id"] and needle in target for rule, needle in exemptions):
            continue
        kept.append(node)
    return (len(kept) == 0, kept)


def assert_accessible(
    page: Page,
    label: str = "page",
    *,
    include: Sequence[str] | None = None,
    exclude: Sequence[str] | None = None,
    tags: Sequence[str] = AXE_TAGS,
    rules: dict[str, dict] | None = None,
    allowed: Sequence[tuple[str, str]] = (),
    report_all: bool = False,
) -> list[dict]:
    """Assert the page has no blocking axe violations.

    Returns the full violation list (including non-blocking ones) so callers can log it.
    """
    violations = run_axe(page, include=include, exclude=exclude, tags=tags, rules=rules)
    blocking: list[dict] = []
    for violation in violations:
        exempt, kept = _allowed(violation, allowed)
        if exempt:
            continue
        if violation["impact"] in BLOCKING_IMPACTS or report_all:
            blocking.append({**violation, "nodes": kept})
        elif any(node.get("impact") in BLOCKING_IMPACTS for node in kept):
            blocking.append({**violation, "nodes": kept})
    if blocking:
        raise AssertionError(
            f"{label}: axe found {len(blocking)} accessibility violation(s):\n"
            + format_violations(blocking)
        )
    return violations
