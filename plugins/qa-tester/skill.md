# QA Tester Plugin

Use `qa_report` to file structured, redacted Chaski bug reports when you hit a real platform or tool bug during a session.

## When to call
- **Only after all requested work and verification are finished.** Do not interrupt an in-progress task to file a bug report.
- Collect verified bugs as you work and submit them at the end, once you are ready to conclude.

## What counts as a bug
- Report: unexpected crashes, broken Chaski tools or UI behavior, wrong API responses, or reproducible platform regressions.
- Skip: your own command typos, missing user-side dependencies, expected permission/approval denials, or transient network blips.

## Writing good reports
- Give a short, specific `title` and an accurate `severity` (`low`, `medium`, `high`, or `critical`).
- Include concise `repro_steps`, `expected`, `actual`, and an optional `error_excerpt` (kept short).
- Never include raw `.env` files, API keys, tokens, passwords, or unrelated user files. Secrets are also scrubbed automatically before saving or sending.

## Reviewing past reports
- Use `qa_list` to inspect previously saved reports in this plugin's local archive.
