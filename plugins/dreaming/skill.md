# Dreaming

The `dreaming_*` tools let you inspect and drive the Dreaming plugin. Dreaming uses a Chaski scheduled task (default every 6 hours) to review quiet sessions, summarize what happened, and automatically apply safe wiki updates in the background (when `auto_apply` is on, the default). Risky changes (large removals or possible secrets) and changes when `auto_apply` is off are held as pending recommendations for the user to accept or deny.

## Tools

- `dreaming_status` — current model, schedule cron/next run, quiet period, auto-apply setting, whether a scan is running, the last run, and how many recommendations are pending.
- `dreaming_runs` — recent runs with time, status, duration, sessions scanned, issues (`error`, `warnings`); pass `run_id` for session summaries and the recommendations that run produced.
- `dreaming_recommendations` — wiki changes by status (`pending` by default): `create` (new page with `content`) or `edit` (existing page with `old_string` → `new_string`), each with a `rationale`.
- `dreaming_prepare` — used by the scheduled task to collect quiet sessions with new messages and the current wiki pages.
- `dreaming_commit` — used by the scheduled task to record summaries, validate recommendations, and auto-apply safe changes using optimistic concurrency (`base`).
- `dreaming_scan` — trigger the scheduled task immediately (asks for approval).
- `dreaming_decide` — accept or deny a pending recommendation by `id`. Accepting writes the wiki page with optimistic concurrency (asks for approval); denying leaves the wiki alone.

## Rules

1. **Never accept or deny pending recommendations on your own.** If a recommendation is held as `pending` (for example, a large removal, a possible secret, or because `auto_apply` is off), show it to the user and let them say yes or no. Never copy a pending recommendation into the wiki with `wiki_write`/`wiki_edit`.
2. After the user accepts or denies, call `dreaming_decide` and report what changed on which page.
3. Accepting an `edit` requires `old_string` to still appear exactly once in the page and not change concurrently; if the page changed, tell the user and suggest denying or a fresh scan.
4. `dreaming_scan` starts a real scheduled run on the configured model. Only run it when the user asks.

## How it works

State lives in `$CHASKI_PLUGIN_STATE_DIR/dreaming.db` (SQLite): settings (model alias, interval, quiet period, auto-apply, linked `schedule_id`), per-session scan cursors, runs, and recommendations. Dreaming delegates scheduling and model calls to Chaski's built-in scheduled tasks (`/api/schedules`) and reads models from `/api/config/settings` using `CHASKI_API_URL` and `AUTH_TOKEN`.
