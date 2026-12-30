#!/usr/bin/env python3
"""Dreaming plugin: scans quiet Chaski sessions via a scheduled task and keeps the wiki up to date.

Standard library only. Uses Chaski's own HTTP API via CHASKI_API_URL and AUTH_TOKEN,
and delegates scheduling and model calls to Chaski's built-in scheduled tasks.
"""

import datetime
import json
import os
import re
import sqlite3
import sys
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

MAX_SESSIONS = 8
MAX_SESSION_CHARS = 9000
MAX_TOTAL_CHARS = 60000
MAX_WIKI_CHARS = 40000
MAX_RECS = 6
MAX_AUTO_DELETE_CHARS = 400
MAX_AUTO_PURE_DELETE_CHARS = 120
STALE_RUN_MINUTES = 30
DEFAULT_INTERVAL_HOURS = 6
DEFAULT_QUIET_MINUTES = 30
SCHEDULE_TITLE = "Dreaming wiki review"
USER_AGENT = "Chaski-Dreaming/2.0"
SLUG_RE = re.compile(r"^[a-z0-9][a-z0-9-]{0,40}$")
SECRET_RE = re.compile(
    r"(-----BEGIN [A-Z ]*PRIVATE KEY-----|"
    r"\b(?:sk-[A-Za-z0-9_-]{20,}|ghp_[A-Za-z0-9]{20,}|gho_[A-Za-z0-9]{20,}|xox[baprs]-[A-Za-z0-9-]{10,}|AKIA[0-9A-Z]{16})\b|"
    r"(?i:\b(?:password|passwd|api[_-]?key|auth[_-]?token|secret[_-]?key|access[_-]?token)\s*[:=]\s*['\"]?[^\s'\"#]{8,}))"
)

SCHEDULE_PROMPT = (
    "Run a Dreaming wiki review:\n"
    "1. Call dreaming_prepare.\n"
    "2. If sessions is empty, reply \"Nothing new to review.\" and stop without calling any other tool.\n"
    "3. Otherwise review the returned sessions against the returned wiki following its instructions, "
    "then call dreaming_commit with run_id, summary, sessions, and recommendations.\n"
    "4. Finish with a concise one-line summary of what changed."
)

INSTRUCTIONS = """You keep Chaski's wiki: a small set of present-tense Markdown pages that carry lasting knowledge from one session to the next. Review the sessions against the current wiki and pass concrete wiki improvements to dreaming_commit.

Rules:
- Keep only knowledge that helps in future, unrelated sessions: project facts, standing rules and preferences, where things live, how to do things. No task logs, no one-off requests, no dates or chronological narratives, no guesses.
- Never copy secrets, passwords, tokens or keys into the wiki.
- Prefer editing an existing page over creating a new one; the wiki should stay small and each page focused.
- For an edit, old_string must be an exact snippet that appears exactly once in that page, and new_string its replacement. For a new page, content is the full page in Markdown, starting with a "# Title" line and written in the present tense.
- Slugs use lowercase letters, digits and dashes. At most %d recommendations; pass an empty list when nothing is worth keeping.

Call dreaming_commit with:
- run_id: the run_id returned by dreaming_prepare
- summary: one or two sentences on what these sessions were about
- sessions: [{"session_id": "<id>", "summary": "one or two sentences"}]
- recommendations: [
    {"kind": "create", "slug": "new-page", "title": "Short title", "rationale": "why", "content": "# Title\\n\\n..."},
    {"kind": "edit", "slug": "existing-page", "title": "Short title", "rationale": "why", "old_string": "exact current text", "new_string": "replacement text"}
  ]""" % MAX_RECS


class DreamError(Exception):
    pass


class ApiError(DreamError):
    def __init__(self, status, message):
        super().__init__(message)
        self.status = status


# ------------------------------------------------------------------ time


def utcnow():
    return datetime.datetime.now(datetime.timezone.utc).isoformat(timespec="seconds").replace("+00:00", "Z")


def parse_time(value):
    if not value:
        return None
    try:
        dt = datetime.datetime.fromisoformat(str(value).replace("Z", "+00:00"))
        if dt.tzinfo is None:
            dt = dt.replace(tzinfo=datetime.timezone.utc)
        return dt
    except ValueError:
        return None


def seconds_between(start, end):
    a, b = parse_time(start), parse_time(end)
    if not a or not b:
        return None
    return round((b - a).total_seconds(), 1)


def one_line(text, limit=400):
    line = " ".join(str(text or "").split())
    return line if len(line) <= limit else line[: limit - 1].rstrip() + "…"


def interval_to_cron(hours):
    hours = max(1, min(168, int(hours)))
    if hours == 1:
        return "0 * * * *"
    if hours < 24:
        return f"0 */{hours} * * *"
    if hours == 24:
        return "0 3 * * *"
    if hours == 168:
        return "0 3 * * 1"
    days = max(1, min(31, round(hours / 24)))
    return f"0 3 */{days} * *"


# ------------------------------------------------------------------ environment & api


def state_dir():
    d = os.environ.get("CHASKI_PLUGIN_STATE_DIR")
    return Path(d) if d else Path(__file__).resolve().parents[2] / "state"


def api_url():
    url = os.environ.get("CHASKI_API_URL", "").strip()
    if not url:
        raise DreamError("CHASKI_API_URL is not set; upgrade or restart Chaski so plugins receive the local API address")
    return url.rstrip("/")


def api(method, path, body=None, timeout=60):
    url = api_url() + path
    data = json.dumps(body).encode("utf-8") if body is not None else None
    headers = {"Accept": "application/json", "User-Agent": USER_AGENT}
    if data is not None:
        headers["Content-Type"] = "application/json"
    token = os.environ.get("AUTH_TOKEN", "").strip()
    if token:
        headers["Authorization"] = "Bearer " + token
    request = urllib.request.Request(url, data=data, method=method, headers=headers)
    try:
        with urllib.request.urlopen(request, timeout=timeout) as resp:
            raw = resp.read()
    except urllib.error.HTTPError as e:
        detail = ""
        try:
            detail = e.read().decode("utf-8", "replace")[:300]
        except Exception:  # noqa: BLE001
            pass
        if e.code == 401:
            raise ApiError(e.code, "Chaski rejected the request: AUTH_TOKEN is missing or wrong") from None
        raise ApiError(e.code, f"Chaski API {method} {path}: HTTP {e.code} {detail}".strip()) from None
    except (urllib.error.URLError, TimeoutError, OSError) as e:
        raise DreamError(f"cannot reach Chaski at {api_url()}: {e}") from None
    if not raw:
        return {}
    try:
        return json.loads(raw.decode("utf-8"))
    except ValueError as e:
        raise DreamError(f"Chaski API {method} {path} returned invalid JSON: {e}") from None


def fetch_models():
    """Returns (default_alias, {alias: model_name}) from Chaski's settings API."""
    payload = api("GET", "/api/config/settings")
    st = payload.get("settings") or {}
    raw_models = st.get("models") or {}
    out = {}
    if isinstance(raw_models, dict):
        for alias, entry in raw_models.items():
            if isinstance(entry, dict):
                model = str(entry.get("model") or "").strip()
            else:
                model = str(entry or "").strip()
            if model:
                out[str(alias)] = model
    default_alias = str(st.get("default_alias") or "").strip() or next(iter(out), "")
    return default_alias, out


# ------------------------------------------------------------------ storage


def db():
    path = state_dir() / "dreaming.db"
    path.parent.mkdir(parents=True, exist_ok=True)
    con = sqlite3.connect(str(path), timeout=30, isolation_level=None)
    con.row_factory = sqlite3.Row
    con.execute("PRAGMA journal_mode=WAL")
    con.execute("PRAGMA busy_timeout=30000")
    con.executescript(
        """
        CREATE TABLE IF NOT EXISTS settings(key TEXT PRIMARY KEY, value TEXT NOT NULL);
        CREATE TABLE IF NOT EXISTS cursors(session_id TEXT PRIMARY KEY, last_seq INTEGER NOT NULL, updated_at TEXT NOT NULL);
        CREATE TABLE IF NOT EXISTS runs(
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            started_at TEXT NOT NULL, finished_at TEXT,
            status TEXT NOT NULL, trigger TEXT NOT NULL DEFAULT 'schedule',
            model_alias TEXT NOT NULL DEFAULT '', model TEXT NOT NULL DEFAULT '',
            sessions_scanned INTEGER NOT NULL DEFAULT 0,
            messages_scanned INTEGER NOT NULL DEFAULT 0,
            recommendations INTEGER NOT NULL DEFAULT 0,
            summary TEXT NOT NULL DEFAULT '', error TEXT NOT NULL DEFAULT '',
            warnings TEXT NOT NULL DEFAULT '[]');
        CREATE TABLE IF NOT EXISTS run_sessions(
            run_id INTEGER NOT NULL, session_id TEXT NOT NULL,
            title TEXT NOT NULL DEFAULT '', summary TEXT NOT NULL DEFAULT '');
        CREATE TABLE IF NOT EXISTS recommendations(
            id INTEGER PRIMARY KEY AUTOINCREMENT, run_id INTEGER NOT NULL,
            kind TEXT NOT NULL, slug TEXT NOT NULL, title TEXT NOT NULL DEFAULT '',
            rationale TEXT NOT NULL DEFAULT '', content TEXT NOT NULL DEFAULT '',
            old_string TEXT NOT NULL DEFAULT '', new_string TEXT NOT NULL DEFAULT '',
            status TEXT NOT NULL DEFAULT 'pending', decided_at TEXT, note TEXT NOT NULL DEFAULT '',
            last_error TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL);
        CREATE TABLE IF NOT EXISTS pending_runs(
            run_id INTEGER PRIMARY KEY,
            picked_json TEXT NOT NULL,
            warnings_json TEXT NOT NULL,
            created_at TEXT NOT NULL);
        CREATE INDEX IF NOT EXISTS recommendations_status ON recommendations(status);
        CREATE INDEX IF NOT EXISTS recommendations_run ON recommendations(run_id);
        """
    )
    return con


def get_setting(con, key, default):
    row = con.execute("SELECT value FROM settings WHERE key=?", (key,)).fetchone()
    if row is None:
        return default
    try:
        return json.loads(row["value"])
    except ValueError:
        return default


def set_setting(con, key, value):
    con.execute(
        "INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value",
        (key, json.dumps(value)),
    )


def settings(con):
    out = {
        "interval_hours": max(1, min(168, int(get_setting(con, "interval_hours", DEFAULT_INTERVAL_HOURS)))),
        "quiet_minutes": max(0, min(1440, int(get_setting(con, "quiet_minutes", DEFAULT_QUIET_MINUTES)))),
        "enabled": bool(get_setting(con, "enabled", True)),
        "auto_apply": bool(get_setting(con, "auto_apply", True)),
        "model_alias": str(get_setting(con, "model_alias", "") or ""),
        "schedule_id": str(get_setting(con, "schedule_id", "") or ""),
    }
    return out


def cursor_for(con, session_id):
    row = con.execute("SELECT last_seq FROM cursors WHERE session_id=?", (session_id,)).fetchone()
    return int(row["last_seq"]) if row else 0


def set_cursor(con, session_id, seq):
    con.execute(
        "INSERT INTO cursors(session_id, last_seq, updated_at) VALUES(?, ?, ?) "
        "ON CONFLICT(session_id) DO UPDATE SET last_seq=excluded.last_seq, updated_at=excluded.updated_at",
        (session_id, int(seq), utcnow()),
    )


def run_to_dict(row):
    if row is None:
        return None
    warnings = []
    try:
        warnings = json.loads(row["warnings"] or "[]")
    except ValueError:
        pass
    return {
        "id": row["id"],
        "started_at": row["started_at"],
        "finished_at": row["finished_at"],
        "duration_sec": seconds_between(row["started_at"], row["finished_at"]),
        "status": row["status"],
        "trigger": row["trigger"],
        "model_alias": row["model_alias"],
        "model": row["model"],
        "sessions_scanned": row["sessions_scanned"],
        "messages_scanned": row["messages_scanned"],
        "recommendations": row["recommendations"],
        "summary": row["summary"],
        "error": row["error"],
        "warnings": warnings,
    }


def rec_to_dict(row):
    return {
        "id": row["id"],
        "run_id": row["run_id"],
        "kind": row["kind"],
        "slug": row["slug"],
        "title": row["title"],
        "rationale": row["rationale"],
        "content": row["content"],
        "old_string": row["old_string"],
        "new_string": row["new_string"],
        "status": row["status"],
        "decided_at": row["decided_at"],
        "note": row["note"],
        "last_error": row["last_error"],
        "created_at": row["created_at"],
    }


def cleanup_stale_runs(con):
    cutoff = datetime.datetime.now(datetime.timezone.utc) - datetime.timedelta(minutes=STALE_RUN_MINUTES)
    rows = con.execute("SELECT id, started_at FROM runs WHERE status='running'").fetchall()
    for row in rows:
        started = parse_time(row["started_at"])
        if started and started < cutoff:
            con.execute(
                "UPDATE runs SET status='failed', finished_at=?, error=? WHERE id=?",
                (utcnow(), "the scan stopped before finishing (interrupted or timed out)", row["id"]),
            )
            con.execute("DELETE FROM pending_runs WHERE run_id=?", (row["id"],))


def latest_run(con, statuses=None):
    if statuses:
        marks = ",".join("?" for _ in statuses)
        return con.execute(f"SELECT * FROM runs WHERE status IN ({marks}) ORDER BY id DESC LIMIT 1", statuses).fetchone()
    return con.execute("SELECT * FROM runs ORDER BY id DESC LIMIT 1").fetchone()


def finish_run(con, run_id, **fields):
    columns = ", ".join(f"{k}=?" for k in fields)
    con.execute(f"UPDATE runs SET {columns} WHERE id=?", (*fields.values(), run_id))


# ------------------------------------------------------------------ Chaski schedules


def find_schedule(schedule_id):
    schedules = api("GET", "/api/schedules").get("schedules") or []
    if schedule_id:
        for sc in schedules:
            if str(sc.get("id") or "") == schedule_id:
                return sc
    for sc in schedules:
        if str(sc.get("title") or "").strip() == SCHEDULE_TITLE:
            return sc
    return None


def sync_schedule(con):
    """Creates or updates Dreaming's Chaski scheduled task to match current settings."""
    st = settings(con)
    default_alias, models = fetch_models()
    alias = st["model_alias"] or default_alias
    if alias and alias not in models:
        raise DreamError(f"model {alias!r} is not configured in Chaski; pick another model on the Dreaming page")
    body = {
        "title": SCHEDULE_TITLE,
        "prompt": SCHEDULE_PROMPT,
        "cron": interval_to_cron(st["interval_hours"]),
        "model_alias": alias,
        "enabled": st["enabled"],
    }
    existing = find_schedule(st["schedule_id"])
    if existing:
        sc = api("PUT", "/api/schedules/" + urllib.parse.quote(str(existing["id"])), body)
    else:
        sc = api("POST", "/api/schedules", body)
    sid = str(sc.get("id") or "")
    if sid:
        set_setting(con, "schedule_id", sid)
    return sc


# ------------------------------------------------------------------ session reading & validation


def active_events(events):
    """Drops events taken back by session/rewind, like Chaski's own ActiveEvents."""
    rewinds = []
    for ev in events:
        if ev.get("kind") == "session/rewind":
            payload = ev.get("payload") or {}
            from_seq = payload.get("from_seq") if isinstance(payload, dict) else None
            if isinstance(from_seq, int) and from_seq > 0:
                rewinds.append(from_seq)
    out = []
    for ev in events:
        if ev.get("kind") == "session/rewind":
            continue
        seq = int(ev.get("seq") or 0)
        if any(seq >= r for r in rewinds):
            continue
        out.append(ev)
    return out


def conversation_text(events):
    lines = []
    messages = 0
    total = 0
    for ev in events:
        kind = ev.get("kind")
        if kind not in ("user/message", "assistant/message"):
            continue
        payload = ev.get("payload") or {}
        content = str(payload.get("content") or "").strip() if isinstance(payload, dict) else ""
        if not content:
            continue
        if len(content) > 1500:
            content = content[:1500].rstrip() + " …"
        who = "User" if kind == "user/message" else "Assistant"
        line = f"{who}: {content}"
        if total + len(line) > MAX_SESSION_CHARS:
            lines.append("… (more messages; the next scan continues from here)")
            break
        lines.append(line)
        total += len(line) + 1
        messages += 1
    return "\n".join(lines), messages


def read_wiki_pages(warnings):
    pages = {}
    try:
        slugs = api("GET", "/api/wiki").get("pages") or []
    except ApiError as e:
        raise DreamError(f"cannot read the wiki: {e}") from None
    used = 0
    for slug in slugs:
        if used >= MAX_WIKI_CHARS:
            warnings.append("wiki pages past the size limit were left out of the review")
            break
        try:
            content = api("GET", "/api/wiki/" + urllib.parse.quote(str(slug))).get("content", "")
        except ApiError as e:
            warnings.append(f"wiki page {slug}: {e}")
            continue
        pages[str(slug)] = str(content)
        used += len(str(content))
    return pages


def validate_recs(raw, pages, warnings):
    out = []
    seen = set()
    if not isinstance(raw, list):
        return out
    for i, rec in enumerate(raw):
        if len(out) >= MAX_RECS:
            warnings.append(f"dropped recommendations after the first {MAX_RECS}")
            break
        if not isinstance(rec, dict):
            continue
        kind = str(rec.get("kind") or "").strip().lower()
        slug = re.sub(r"[^a-z0-9-]+", "-", str(rec.get("slug") or "").strip().lower()).strip("-")
        title = one_line(rec.get("title") or slug, 120)
        rationale = one_line(rec.get("rationale") or "", 500)
        if not SLUG_RE.match(slug):
            warnings.append(f"skipped recommendation {i + 1}: invalid slug {slug!r}")
            continue
        if kind == "create":
            content = str(rec.get("content") or "").strip()
            if slug in pages:
                warnings.append(f"skipped new page {slug}: that page already exists")
                continue
            if not content:
                warnings.append(f"skipped new page {slug}: no content")
                continue
            if len(content) > 20000:
                warnings.append(f"skipped new page {slug}: content is too long")
                continue
            key = (kind, slug, content)
            if key in seen:
                continue
            seen.add(key)
            out.append({"kind": kind, "slug": slug, "title": title, "rationale": rationale, "content": content})
        elif kind == "edit":
            old = str(rec.get("old_string") or "")
            new = str(rec.get("new_string") or "")
            if slug not in pages:
                warnings.append(f"skipped edit of {slug}: no such wiki page")
                continue
            if not old.strip():
                warnings.append(f"skipped edit of {slug}: old_string is empty")
                continue
            if old == new:
                warnings.append(f"skipped edit of {slug}: nothing would change")
                continue
            count = pages[slug].count(old)
            if count != 1:
                warnings.append(f"skipped edit of {slug}: old_string matched {count} times in the page")
                continue
            key = (kind, slug, old, new)
            if key in seen:
                continue
            seen.add(key)
            out.append({"kind": kind, "slug": slug, "title": title, "rationale": rationale, "old_string": old, "new_string": new})
        else:
            warnings.append(f"skipped recommendation {i + 1}: unknown kind {kind!r}")
    return out


def auto_apply_block_reason(rec):
    """Returns why a validated recommendation should wait for human review, or None if safe to apply."""
    text = rec.get("content", "") if rec["kind"] == "create" else rec.get("new_string", "")
    if SECRET_RE.search(text):
        return "held for review: looks like it may contain a secret"
    if rec["kind"] == "edit":
        old = rec.get("old_string", "")
        new = rec.get("new_string", "")
        if not new.strip() and len(old.strip()) > MAX_AUTO_PURE_DELETE_CHARS:
            return "held for review: removes a large block of text"
        if len(old) - len(new) > MAX_AUTO_DELETE_CHARS:
            return "held for review: large net deletion"
    return None


def apply_recommendation(rec):
    """Applies a recommendation with optimistic concurrency (base) so concurrent edits are never overwritten."""
    slug = rec["slug"]
    quoted = urllib.parse.quote(slug)
    if rec["kind"] == "create":
        try:
            api("GET", "/api/wiki/" + quoted)
            raise DreamError(f"wiki page {slug} already exists now; deny this recommendation or let a fresh scan suggest an edit")
        except ApiError as e:
            if e.status != 404:
                raise
        try:
            api("PUT", "/api/wiki/" + quoted, {"content": rec["content"], "base": ""})
        except ApiError as e:
            if e.status == 409:
                raise DreamError(f"wiki page {slug} was created concurrently; nothing was overwritten") from None
            raise
        return f"created wiki page {slug}"
    if rec["kind"] == "edit":
        try:
            content = str(api("GET", "/api/wiki/" + quoted).get("content") or "")
        except ApiError as e:
            if e.status == 404:
                raise DreamError(f"wiki page {slug} no longer exists") from None
            raise
        count = content.count(rec["old_string"])
        if count != 1:
            raise DreamError(
                f"old_string matches {count} times in {slug} now; the page changed. Deny this recommendation or run a fresh scan"
            )
        updated = content.replace(rec["old_string"], rec["new_string"], 1)
        try:
            api("PUT", "/api/wiki/" + quoted, {"content": updated, "base": content})
        except ApiError as e:
            if e.status == 409:
                raise DreamError(f"wiki page {slug} changed concurrently; nothing was overwritten") from None
            raise
        return f"edited wiki page {slug}"
    raise DreamError(f"unknown recommendation kind {rec['kind']!r}")


# ------------------------------------------------------------------ actions


def action_prepare(_args):
    con = db()
    cleanup_stale_runs(con)
    st = settings(con)
    default_alias, models = fetch_models()
    alias = st["model_alias"] or default_alias
    model = models.get(alias, "")

    now_dt = datetime.datetime.now(datetime.timezone.utc)
    quiet_cutoff = now_dt - datetime.timedelta(minutes=st["quiet_minutes"])
    listed = api("GET", "/api/sessions").get("sessions") or []
    warnings = []
    picked = []
    total_chars = 0

    for s in listed:
        if len(picked) >= MAX_SESSIONS:
            break
        if s.get("hidden"):
            continue
        sid = str(s.get("id") or "")
        if not sid:
            continue
        updated_dt = parse_time(s.get("updated_at"))
        if st["quiet_minutes"] > 0 and updated_dt is not None and updated_dt > quiet_cutoff:
            continue
        title = s.get("title") or "(untitled)"
        last = int(s.get("last_seq") or 0)
        cursor = cursor_for(con, sid)
        if last <= cursor:
            continue
        try:
            export = api("GET", f"/api/sessions/{urllib.parse.quote(sid)}/export?format=json", timeout=60)
        except DreamError as e:
            warnings.append(f"session {title}: {e}")
            continue
        events = active_events(export.get("events") or [])
        fresh = [ev for ev in events if int(ev.get("seq") or 0) > cursor]
        text, messages = conversation_text(fresh)
        if not text.strip():
            set_cursor(con, sid, last)
            continue
        if total_chars + len(text) > MAX_TOTAL_CHARS and picked:
            break
        text = text[:MAX_TOTAL_CHARS]
        picked.append({
            "id": sid,
            "title": title,
            "updated": str(s.get("updated_at") or "")[:16].replace("T", " "),
            "text": text,
            "last": last,
            "messages": messages,
        })
        total_chars += len(text)

    started = utcnow()
    if not picked:
        cur = con.execute(
            "INSERT INTO runs(started_at, finished_at, status, trigger, model_alias, model, summary, warnings) "
            "VALUES(?, ?, 'ok', 'schedule', ?, ?, ?, ?)",
            (started, started, alias, model, "No new quiet conversation content to review.", json.dumps(warnings)),
        )
        return {"run_id": cur.lastrowid, "sessions": [], "wiki": {}, "message": "No new quiet conversation content to review."}

    pages = read_wiki_pages(warnings)
    cur = con.execute(
        "INSERT INTO runs(started_at, status, trigger, model_alias, model, warnings) VALUES(?, 'running', 'schedule', ?, ?, ?)",
        (started, alias, model, json.dumps(warnings)),
    )
    run_id = cur.lastrowid
    con.execute(
        "INSERT INTO pending_runs(run_id, picked_json, warnings_json, created_at) VALUES(?, ?, ?, ?)",
        (run_id, json.dumps(picked), json.dumps(warnings), started),
    )
    return {
        "run_id": run_id,
        "instructions": INSTRUCTIONS,
        "wiki": pages,
        "sessions": [{"id": s["id"], "title": s["title"], "updated": s["updated"], "text": s["text"]} for s in picked],
    }


def action_commit(args):
    con = db()
    try:
        run_id = int(args.get("run_id"))
    except (TypeError, ValueError):
        raise DreamError("run_id is required") from None
    pending = con.execute("SELECT * FROM pending_runs WHERE run_id=?", (run_id,)).fetchone()
    if pending is None:
        raise DreamError(f"no pending dreaming run with id {run_id}")

    picked = json.loads(pending["picked_json"])
    warnings = json.loads(pending["warnings_json"])
    pages = read_wiki_pages(warnings)

    replies = args.get("sessions")
    session_summaries = {}
    if isinstance(replies, list):
        for item in replies:
            if isinstance(item, dict) and item.get("session_id"):
                session_summaries[str(item["session_id"])] = one_line(item.get("summary") or "", 600)

    recs = validate_recs(args.get("recommendations"), pages, warnings)
    auto_apply = settings(con)["auto_apply"]
    now = utcnow()
    applied_count = 0
    held_count = 0
    outcomes = []
    for r in recs:
        if not auto_apply:
            outcomes.append((r, "pending", None, "", ""))
            held_count += 1
            continue
        reason = auto_apply_block_reason(r)
        if reason:
            warnings.append(f"{r['slug']}: {reason}")
            outcomes.append((r, "pending", None, reason, ""))
            held_count += 1
            continue
        try:
            apply_recommendation(r)
        except DreamError as e:
            err_msg = one_line(str(e), 500)
            warnings.append(f"{r['slug']}: could not auto-apply ({err_msg})")
            outcomes.append((r, "pending", None, "auto-apply failed; waiting for review", err_msg))
            held_count += 1
        else:
            outcomes.append((r, "accepted", now, "auto-applied", ""))
            applied_count += 1

    total_messages = sum(int(s.get("messages") or 0) for s in picked)
    con.execute("BEGIN")
    try:
        for s in picked:
            con.execute(
                "INSERT INTO run_sessions(run_id, session_id, title, summary) VALUES(?, ?, ?, ?)",
                (run_id, s["id"], s["title"], session_summaries.get(s["id"], "")),
            )
            set_cursor(con, s["id"], s["last"])
        for r, status, decided_at, note, last_error in outcomes:
            con.execute(
                "INSERT INTO recommendations(run_id, kind, slug, title, rationale, content, old_string, new_string, status, decided_at, note, last_error, created_at) "
                "VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
                (run_id, r["kind"], r["slug"], r["title"], r["rationale"], r.get("content", ""),
                 r.get("old_string", ""), r.get("new_string", ""), status, decided_at, note, last_error, now),
            )
        default_summary = f"Reviewed {len(picked)} session(s)"
        if applied_count and held_count:
            default_summary += f"; auto-applied {applied_count} wiki change(s), held {held_count} for review."
        elif applied_count:
            default_summary += f"; auto-applied {applied_count} wiki change(s)."
        elif held_count:
            default_summary += f"; proposed {held_count} wiki change(s)."
        else:
            default_summary += "; no wiki changes needed."
        summary = one_line(args.get("summary") or "", 800) or default_summary
        finish_run(
            con, run_id,
            finished_at=now, status="ok",
            sessions_scanned=len(picked), messages_scanned=total_messages,
            recommendations=len(recs), summary=summary, error="", warnings=json.dumps(warnings),
        )
        con.execute("DELETE FROM pending_runs WHERE run_id=?", (run_id,))
        con.execute("COMMIT")
    except Exception:
        con.execute("ROLLBACK")
        raise

    return {
        "run_id": run_id,
        "sessions_scanned": len(picked),
        "applied": applied_count,
        "held_for_review": held_count,
        "warnings": warnings,
        "summary": summary,
    }


def action_status(_args):
    con = db()
    cleanup_stale_runs(con)
    st = settings(con)
    default_alias, models = fetch_models()
    alias = st["model_alias"] or default_alias
    running = con.execute("SELECT * FROM runs WHERE status='running' ORDER BY id DESC LIMIT 1").fetchone()
    last = latest_run(con, ("ok", "failed"))
    pending = con.execute("SELECT COUNT(*) AS n FROM recommendations WHERE status='pending'").fetchone()["n"]

    sc = None
    next_run = None
    try:
        sc = find_schedule(st["schedule_id"])
        if sc:
            if str(sc.get("id") or "") != st["schedule_id"]:
                set_setting(con, "schedule_id", str(sc["id"]))
            next_run = sc.get("next_run") if sc.get("enabled") else None
    except DreamError:
        sc = None

    return {
        "enabled": st["enabled"],
        "auto_apply": st["auto_apply"],
        "interval_hours": st["interval_hours"],
        "quiet_minutes": st["quiet_minutes"],
        "cron": interval_to_cron(st["interval_hours"]),
        "schedule_id": str(sc["id"]) if sc else st["schedule_id"],
        "schedule_exists": sc is not None,
        "model_alias": alias,
        "model": models.get(alias, ""),
        "model_known": alias in models,
        "next_run_at": next_run,
        "running_run_id": running["id"] if running else None,
        "last_run": run_to_dict(last),
        "pending_recommendations": pending,
    }


def action_runs(args):
    con = db()
    run_id = args.get("run_id")
    if run_id is not None:
        try:
            run_id = int(run_id)
        except (TypeError, ValueError):
            raise DreamError("run_id must be a number") from None
        row = con.execute("SELECT * FROM runs WHERE id=?", (run_id,)).fetchone()
        if row is None:
            raise DreamError(f"no run with id {run_id}")
        out = run_to_dict(row)
        out["sessions"] = [
            {"session_id": r["session_id"], "title": r["title"], "summary": r["summary"]}
            for r in con.execute("SELECT * FROM run_sessions WHERE run_id=? ORDER BY rowid", (run_id,)).fetchall()
        ]
        out["recommendation_ids"] = [
            r["id"] for r in con.execute("SELECT id FROM recommendations WHERE run_id=? ORDER BY id", (run_id,)).fetchall()
        ]
        return out
    limit = max(1, min(100, int(args.get("limit") or 20)))
    rows = con.execute("SELECT * FROM runs ORDER BY id DESC LIMIT ?", (limit,)).fetchall()
    return {"runs": [run_to_dict(r) for r in rows]}


def action_recommendations(args):
    con = db()
    status = str(args.get("status") or "pending").lower()
    if status not in ("pending", "accepted", "denied", "all"):
        raise DreamError("status must be pending, accepted, denied or all")
    limit = max(1, min(100, int(args.get("limit") or 30)))
    if status == "all":
        rows = con.execute("SELECT * FROM recommendations ORDER BY id DESC LIMIT ?", (limit,)).fetchall()
    else:
        rows = con.execute(
            "SELECT * FROM recommendations WHERE status=? ORDER BY id DESC LIMIT ?", (status, limit)
        ).fetchall()
    counts = {r["status"]: r["n"] for r in con.execute(
        "SELECT status, COUNT(*) AS n FROM recommendations GROUP BY status").fetchall()}
    return {"recommendations": [rec_to_dict(r) for r in rows], "counts": counts}


def action_scan(_args):
    con = db()
    sc = sync_schedule(con)
    sid = str(sc["id"])
    api("POST", f"/api/schedules/{urllib.parse.quote(sid)}/run")
    return {"started": True, "schedule_id": sid}


def action_decide(args):
    con = db()
    try:
        rec_id = int(args.get("id"))
    except (TypeError, ValueError):
        raise DreamError("id is required") from None
    decision = str(args.get("decision") or "").strip().lower()
    if decision not in ("accept", "deny"):
        raise DreamError("decision must be accept or deny")
    rec = con.execute("SELECT * FROM recommendations WHERE id=?", (rec_id,)).fetchone()
    if rec is None:
        raise DreamError(f"no recommendation with id {rec_id}")
    if rec["status"] != "pending":
        raise DreamError(f"recommendation {rec_id} was already {rec['status']}")
    note = one_line(args.get("note") or "", 500)
    now = utcnow()
    result_text = ""
    if decision == "accept":
        try:
            result_text = apply_recommendation(rec)
        except DreamError as e:
            con.execute("UPDATE recommendations SET last_error=? WHERE id=?", (one_line(str(e), 500), rec_id))
            raise
        con.execute(
            "UPDATE recommendations SET status='accepted', decided_at=?, note=?, last_error='' WHERE id=?",
            (now, note, rec_id),
        )
    else:
        con.execute(
            "UPDATE recommendations SET status='denied', decided_at=?, note=?, last_error='' WHERE id=?",
            (now, note, rec_id),
        )
    row = con.execute("SELECT * FROM recommendations WHERE id=?", (rec_id,)).fetchone()
    out = rec_to_dict(row)
    if result_text:
        out["applied"] = result_text
    return out


def models_payload():
    con = db()
    st = settings(con)
    default_alias, models = fetch_models()
    alias = st["model_alias"] or default_alias
    return {
        "current": alias,
        "chosen": st["model_alias"],
        "default_alias": default_alias,
        "model": models.get(alias, ""),
        "models": [{"alias": a, "model": m} for a, m in models.items()],
    }


def action_models(_args):
    return models_payload()


def action_set_model(args):
    alias = str(args.get("model_alias") or "").strip()
    con = db()
    if alias:
        _, models = fetch_models()
        if alias not in models:
            raise DreamError(f"unknown model alias {alias!r}")
        set_setting(con, "model_alias", alias)
    else:
        set_setting(con, "model_alias", "")
    sync_schedule(con)
    return models_payload()


def _parse_bool(value):
    if isinstance(value, str):
        return value.strip().lower() in ("1", "true", "yes", "on")
    return bool(value)


def action_settings(args):
    con = db()
    schedule_changed = False
    if "interval_hours" in args and args["interval_hours"] is not None:
        try:
            hours = int(args["interval_hours"])
        except (TypeError, ValueError):
            raise DreamError("interval_hours must be a number") from None
        if hours < 1 or hours > 168:
            raise DreamError("interval_hours must be between 1 and 168")
        set_setting(con, "interval_hours", hours)
        schedule_changed = True
    if "quiet_minutes" in args and args["quiet_minutes"] is not None:
        try:
            mins = int(args["quiet_minutes"])
        except (TypeError, ValueError):
            raise DreamError("quiet_minutes must be a number") from None
        if mins < 0 or mins > 1440:
            raise DreamError("quiet_minutes must be between 0 and 1440")
        set_setting(con, "quiet_minutes", mins)
    if "enabled" in args and args["enabled"] is not None:
        set_setting(con, "enabled", _parse_bool(args["enabled"]))
        schedule_changed = True
    if "auto_apply" in args and args["auto_apply"] is not None:
        set_setting(con, "auto_apply", _parse_bool(args["auto_apply"]))
    if schedule_changed:
        sync_schedule(con)
    st = settings(con)
    st["cron"] = interval_to_cron(st["interval_hours"])
    return st


ACTIONS = {
    "status": action_status,
    "runs": action_runs,
    "recommendations": action_recommendations,
    "scan": action_scan,
    "prepare": action_prepare,
    "commit": action_commit,
    "decide": action_decide,
    "models": action_models,
    "set_model": action_set_model,
    "settings": action_settings,
}


def read_args():
    try:
        raw = sys.stdin.read()
    except OSError:
        return {}
    raw = raw.strip()
    if not raw:
        return {}
    try:
        data = json.loads(raw)
    except ValueError:
        raise DreamError("arguments must be JSON") from None
    if not isinstance(data, dict):
        raise DreamError("arguments must be a JSON object")
    return data


def main(argv):
    action = argv[1] if len(argv) > 1 else ""
    handler = ACTIONS.get(action)
    if handler is None:
        print(f"unknown dreaming action {action!r}", file=sys.stderr)
        return 2
    try:
        args = read_args()
        result = handler(args)
    except DreamError as e:
        print(str(e), file=sys.stderr)
        return 1
    except Exception as e:  # noqa: BLE001 - one clean line for the caller
        print(f"dreaming {action} failed: {e}", file=sys.stderr)
        return 1
    print(json.dumps(result, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
