# Chaski Architecture Specification

Chaski (Inca messengers) is a minimal, single-binary Go + PostgreSQL 17 + Material 3 React PWA + Discord agent platform. Every decision optimizes for minimal prompt surface, rock-solid KV-cache stability, true multi-session concurrency, and zero-bloat extensibility.

## Code Governance Rules

Every file in this repository must adhere to these rules:

1. **Single source of truth**: Every package, tool, endpoint, and UI view maps directly to this document.
2. **No past-state comments**: Comments describe present behavior or non-obvious *why* only—never removed code, migrations, or prior state.
3. **No excessive code**: Direct, idiomatic Go and React/TS. No speculative abstractions, unused interfaces, or unnecessary wrappers.
4. **No massive files**: Keep source files focused and cohesive (target <= 250-300 lines per file).
5. **No unapproved features**: Add nothing outside this specification unless explicitly approved for majority-user value.

## 1. Tech Stack

| Layer | Technology |
|---|---|
| Backend | Go 1.27+ (single static binary with `//go:embed web/dist`) |
| Database & Search | PostgreSQL 17 (`pgx/v5`, native `tsvector` GIN, `LISTEN/NOTIFY`) |
| LLM Gateway | LiteLLM and any number of other endpoints (OpenAI-compatible `/v1/chat/completions` SSE, `stream_options: {"include_usage": true}`) |
| Discord Adapter | `discordgo` (dedicated guild text channel only; DMs ignored; 1-to-1 auto-threads) |
| Coding Sub-Agents | Pi, Claude Code, Codex, Mistral Vibe and OpenCode |
| Web Search / Fetch | SearXNG (`/search?format=json`) + Firecrawl (`/v2/scrape`) |
| Browser | `agent-browser` CLI, one browser session per Chaski session |
| External tools | Model Context Protocol servers (`modelcontextprotocol/go-sdk`, stdio and streamable HTTP) |
| Notifications | Web Push (VAPID) through the PWA's service worker |
| Web / Mobile UI | React 19 + TypeScript + Vite + `@mui/material` (Material Design 3 tokens) + PWA |
| Auth | Optional single-token Bearer / `HttpOnly` cookie (`AUTH_TOKEN`; open when unset, on loopback by default; login attempts rate-limited per IP) |

## 2. Single Data Directory (`CHASKI_HOME`), Config & KV-Cache Invariance

All config and agent-related state lives inside one directory (`CHASKI_HOME`, `--home` flag, default `./data`), strictly separate from the binary and source code:

```text
$CHASKI_HOME/
├── .env                # Optional local secrets (LITELLM_API_KEY, DISCORD_BOT_TOKEN, AUTH_TOKEN)
├── .defaults.json      # Hashes of the shipped prompt and tools, as last written
├── endpoints.json      # Added model endpoints with their API keys (0600), written by the Settings page
├── credentials.json    # Logins the user saved for commands (0600), written when the user answers request_credential
├── config.yaml         # Server, Postgres DSN, LiteLLM aliases, Search, Pi, Discord, approvals, memory, ui
├── mcp.json            # Optional MCP servers, in the common `mcpServers` format
├── system_prompt.md    # Concise (< 450 tokens) static system prompt
├── tools/              # Flat JSON tool schemas (builtin + model-authored) + bin/
├── logs/               # chaski.log and two older files, 5 MB each
├── plugins/            # Directory-based plugins (plugin.json, tools/, ui/, skill.md, approvals.yaml)
└── workspace/          # Agent working directory
    ├── wiki/           # Git-tracked canonical present-tense wiki pages
    └── .chaski/        # spills/ (large tool outputs), blobs/ (images, earlier file versions), uploads/, pi/
```

The shipped files are embedded from `internal/defaults/files`. A start without `config.yaml` creates it and `.env`. Every start adds new prompt and tool files and updates those whose hash is still the one in `.defaults.json`; files the user edited or deleted are left alone. Chaski exits with an explanation when the database is not set, or when Pi is not installed; whether it runs is checked in the background and logged. It starts without a model: aliases with an empty model name are ignored, new sessions are refused with `config.ErrNoModel`, and the first model saved becomes the default and the coding agent's.

Chaski is meant to run entirely inside a VM, or in a container where there is none.

The model request envelope contains strictly three config sources plus the derived session surface:
- `$CHASKI_HOME/system_prompt.md` — concise (< 450 tokens) static prompt covering how to work, approvals, memory, tool authoring, and inline graphics.
- `$CHASKI_HOME/tools/*.json` — flat JSON schemas for every tool (built-in and model-authored).
- `$CHASKI_HOME/plugins/<id>/tools/*.json` — tools from enabled plugins (excluding `ui_only: true` actions).
- One gateway tool per connected MCP server, named `mcp__<server>`. Its description lists only the names of the server's tools; the model asks it for their parameters (`describe`) and runs them through it (`tool`, `arguments`). Schemas arrive as tool results, so the header stays small and frozen.

Tool handlers:
- `"handler": "builtin"` — compiled Go handler matching `name`.
- `"handler": "exec"` — runs `command` in workspace with raw JSON args on stdin and flat top-level scalar args mirrored as `TOOL_ARG_<UPPER>`, piped through the byte-cap/spill pipeline.
- `"handler": "http"` — JSON POST to `url`, piped through the byte-cap/spill pipeline.
- `"handler": "mcp"` — a call to an MCP server; only set for connected servers, never read from files. A gateway call is resolved to `mcp__<server>__<tool>` before approval, so rules, read-only hints, and session grants apply to each tool, not to the whole server.

KV-cache rules:
1. **Frozen Session Snapshot**: On session creation (or `/reload-tools`), snapshot `system_prompt.md` and alphabetically sorted canonical `tools[]` JSON into `sessions.request_header` (`{system_prompt, tools, tools_json, header_hash}`). Every turn sends byte-identical headers.
2. **Zero Volatile Data in System Prompt**: Never inject timestamps, git status, or wiki index into `system_prompt.md`.
3. **Per-Turn Context Attachment**: Prepend volatile metadata (date, workspace path, wiki page index, the user page, files the user undid, attached files) to the new user message only when it changes; never mutate prior messages.
4. **Canonical JSON Serialization**: Sort JSON object keys deterministically before sending to LiteLLM.
5. **Model Thinking Is Display-Only**: `reasoning_content` is stored with its answer and streamed to the UI, never sent back to the model.

## 3. PostgreSQL Event-Sourced Schema

Tables:
- `schema_migrations`: `name`, `applied_at`. Each file in `internal/store/migrations` runs once, in one transaction under an advisory lock.
- `sessions`: `id`, `title`, `model_alias`, `workspace_path`, `discord_msg_id`, `discord_thread_id`, `request_header` (JSONB), `last_seq`, `status` (`idle | running | waiting | compacting`), `effort`, `approval` (`ask | full`), `hidden`, `parent_id` and `parent_call_id` (subagents), `branch_seq` (events up to here were copied from another session), `memory_seq` (reviewed for memory up to here), `seen_at` (set when the session was last opened; cleared by each new event), `pinned_at`, `goal` (JSONB, section 6), `created_at`, `updated_at`.
- `session_events`: `id`, `session_id`, `seq` (unique per session), `kind`, `source` (`web | discord | schedule | job | goal | subagent | agent | system`), `payload` (JSONB), `telemetry` (JSONB), `search_text`, `search_tsv` (generated `tsvector` with GIN index), `created_at`.
  - Event kinds: `user/message`, `assistant/message`, `tool/call`, `tool/result`, `compaction/start`, `compaction/prune`, `compaction/summary`, `compaction/end`, `run/resumed`, `subagent/event`, `pi/event`, `system/notice`, `run/interrupted`, `approval/request`, `approval/decision`, `session/rewind`, `file/undo`.
- `session_blobs`: `sha256`, `mime_type`, `byte_size`, `disk_path`, `created_at`.
- `schedules`: `id`, `title`, `prompt`, `cron` (empty for one-time tasks), `session_id` (empty when each run gets its own session), `model_alias`, `workspace_path`, `enabled`, `next_run`; `schedule_runs`: `schedule_id`, `session_id`, `trigger` (`schedule | manual`), `status` (`running | ok | failed | stopped | paused | skipped`), `summary`, `started_at`, `finished_at`.
- `push_subscriptions` (one per browser) and `app_state` (server-wide values such as the VAPID key pair).

The log is append-only. `session/rewind` `{from_seq}` takes back a user message and everything after it; the surface, compaction, export, and UI all skip what was taken back.

Cross-client sync:
- The logs of sessions in use stay in memory (`internal/store/log.go`: 32 MB in all, dropped after 5 idle minutes; the one being read always stays). Events never change, so a read fetches only newer ones and each payload is decoded once. The agent and compaction read `LiveEvents`, which starts after the last checkpoint, so a step costs the same in a session of any age. Callers must not change the events they get.
- Every event append is one statement: it locks `sessions(id)`, increments `last_seq`, inserts the event and sends `pg_notify('chaski_events', ...)`.
- A client that already holds a log fetches only newer events (`?after=<seq>`) and only what can have changed with them: the session without its request header, the token measurement when a step's answer, a compaction or a rewind arrived (`?check=1` and `?children=1` add the header check and the child list). Opening a session writes `seen_at` at most once every 2 seconds.
- Text is cleaned of NUL bytes and invalid UTF-8 before storage. Model requests are not stored: `GET /api/sessions/{id}/events/{seq}/request` rebuilds them from the log.
- Times are stored and returned in UTC, whatever the server's time zone is.
- The derived surface always answers every tool call exactly once; calls cut off by an interrupt or crash get a placeholder result.
- Search ranks `websearch_to_tsquery('english', $1)` by `ts_rank`, with conversation text above tool traffic and newer events above older ones (an old match keeps at least a fifth of its rank), across full pre-compaction history. With no match it widens to any term, then to a literal substring. Calls to the session tools are never results.

## 4. Core Tools

Large tool outputs (> 12 KB or > 300 lines) are truncated with head+tail preservation and spilled to `workspace/.chaski/spills/<sha256>.txt` (recorded in `session_blobs`).

- `read`: Line-numbered read (`path`, `offset`, `limit`); shows images to the model; expands `~/`; records `mtime` + `SHA-256` in session observation map.
- `edit`: Literal unique `old_string` -> `new_string` replacement (`replace_all` optional); does not reject files inspected via `execute`. If someone else changed the file since `read`, it still applies while `old_string` matches exactly once, and says so; `replace_all`, `write`, and files whose change the user took back need another read (`FS_STALE_VERSION`). `read`, `write`, `edit`, and undo hold a lock per real path, so sessions that share a folder do not lose changes.
- `write`: Creates/overwrites a file; refuses to overwrite an existing file not previously read via `read`. `edit` and `write` record a diff and the earlier version, which the user can put back while the file is unchanged since.
- `glob` / `grep`: Fast globbing and ripgrep-backed regex search.
- `execute`: `bash -lc` in `workspace_path` (or `cwd`) with `SysProcAttr{Setpgid: true}` for `-pgid` kill on interrupt; supports `timeout_sec` and `run_in_background`. A command that reaches its timeout moves to the background. When a background job ends, its last output arrives as a new message and starts a turn; `job_id` reads or kills a job. Commands and jobs keep only the last 8 MB / 256 KB of output, a session keeps its newest 20 finished background jobs, and jobs end with the server.
- `browser`: Runs `agent-browser` commands (open, snapshot, click, fill, screenshot, console); screenshots are shown to the model. A browser closes with its session, with the server, or after 30 idle minutes.
- `todo_write`: Replaces the session's task list; the newest call is the state, shown as **Plan** above the composer and kept through compaction.
- `goal`: Ends the goal of the session as `complete` or `blocked` (section 6). A session older than the tool gets it with its first goal.
- `schedule`: Creates, lists, updates, and deletes scheduled tasks (section 10).
- `settings`: Reads the live settings, or changes the ones named in `set` through the same validation and `config.yaml` write as the Settings page. `models` merges by alias; `approvals` replaces the list. Open pages follow the change.
- `web_search` / `web_read`: SearXNG JSON search + Firecrawl `/v2/scrape` markdown.
- `wiki_list`, `wiki_read`, `wiki_write`, `wiki_edit`, `wiki_delete`: Present-tense markdown strictly inside `workspace/wiki/` with automatic Git commits (`wiki: <op> <slug>`). `wiki_write` refuses to replace a page the session has not read in its present form, and shows the text (up to 8 KB) so the agent can merge. In managed mode, names like `space/page` are shared pages on the enterprise relay (`internal/team`): `wiki_write` is based on the version the session last read and fails if the page changed since, and `wiki_edit` retries on a conflict. `wiki_list` takes a `query`.
- `session_search` / `session_read`: Search across the other sessions (or one given session) + a readable transcript of a `seq` range. `session_id` "current" is the session itself, which is how the agent gets back what compaction removed.
- `subagent`: A hidden child session with its own context, compaction, transcript, and stop button, the parent's model unless `model_alias` is given, and without `subagent`, `schedule`, and `goal`. Returns its final message, or with `run_in_background` delivers it later as a message. `agent.max_subagents` (default 10) limits how many subagents and Pi runs work at once in the whole app; the others wait in order.
- `coding_agent` delegates to Pi (default, RPC with generated endpoint configuration), Claude Code, Codex, Mistral Vibe or OpenCode. Each invocation shares the helper limit, cancellation, background reports and Git summary. Pi keeps `pi/event`. The other CLIs emit `coding_agent/event` with a harness and redacted activity.
- Local CLIs inherit login and model defaults. An explicit alias selects a model, passed to Claude Code (`--model`), Codex (`-m`) and OpenCode (`--model`); Vibe takes only a model it already knows and is left to its own `config.toml`, so it is never given one. Pi and gateway attempts default to `coding_agent_model_alias` (formerly `pi.model_alias`). Every harness but Pi is also told not to commit unless asked. The default approval covers the selected harness and one optional retry. Only Claude Code and Codex can retry, with their respective gateway option enabled and a recognized login failure before work begins. Claude uses the gateway’s Messages API and Codex uses Responses with a temporary provider configuration. Interruptions, timeouts and errors after work starts end the task.

Neighboring calls in one response run in parallel when they are all lookups (`read`, `glob`, `grep`, `wiki_list`, `wiki_read`, `session_*`, `web_*`, and MCP tools marked read-only; at most 8 at a time, results recorded in call order) or all delegated agents. Every other call, and a lookup that needs approval, runs alone and in order.

Tools that cannot work on this machine (no `pi` or `agent-browser` binary, no search URL) are left out of new session headers. Configured secrets are removed from the process environment at startup and redacted from tool output.

### Approvals

Before a tool runs, the `approvals` rules in `config.yaml` are checked in order. A rule has an `action` (`allow | ask | deny`), a `tool` glob, a `pattern` (regular expression over the command, the path, or else the raw arguments), and a `reason`. The first match decides. Without a match, calls run, except changes to `config.yaml`, `mcp.json`, or the settings and MCP tools not marked read-only, which ask. Changing the approval rules asks separately from other settings, even after those were allowed for the session. The defaults ask for Git history changes, deletions, administrator rights, stopping programs, publishing, secrets, and `coding_agent`.

- `ask` pauses the turn (`waiting`) until the user allows it once, allows that tool and reason for the rest of the session, or declines with an optional note. Requests show in the web UI and as Discord buttons; a subagent's requests show in its parent session.
- Sessions with `approval = full` skip `ask` but still obey `deny`.

### Credentials

`request_credential` (`internal/agent/credential.go`) asks the user for named fields, each an environment variable. The values go through `POST /api/approvals/{id}/credential` into `credentials.json` (`internal/config/credentials.go`); events, the tool result, and the API carry only names. `execute` takes the names of saved credentials in `credentials` and puts their fields in the environment of that one command. This asks as "Uses the saved credential …", also when a rule allows the command; `deny` and full access work as usual. The per-turn context lists the saved names, and Settings > Credentials removes them.

Fields marked secret are redacted from tool output when they have 8 characters or more. As elsewhere, this guards against accidents: commands run as the user that owns `credentials.json`, and a command that has a credential can send it anywhere.

These requests are broadcast as `credential` events instead of `approval`, so only clients that can take a value safely show them. A subagent's requests show in its parent session.
- Rules guard against mistakes, not against a hostile model: a command can be written to avoid a pattern.

### Images and files

Pasted, dropped, picked, and Discord attachments are uploaded first. Images are scaled to at most 1568 px and 1 MB, turned upright as their camera orientation says, stored as blobs, and sent as image parts; models marked `text_only` get a note instead. Other files are saved under `.chaski/uploads/` and named by path. Deleting a session, group channel, or personal wiki page also deletes the images, uploads, and earlier file versions it mentioned, unless another session, group message, schedule, or personal page still mentions them. Editing a link out of a page deletes nothing.

Markdown images in replies (`![description](path)`) load from the web or, for local paths, from the session's folder through `GET /api/sessions/{id}/file`. An image path with no file behind it shows the one image in the folder with that name whose own path agrees best (`internal/tools/images.go`). When an answer or its `html`/`svg` blocks name local images that still cannot be shown, the turn goes on once: `run/resumed` with `image_check` tells the model which ones and why, and the correction appears under the answer. Images a tool returns show only inside its step.

## 5. Compaction & Token Metering

The design follows the DeepSeek harness: everything that was answered becomes one checkpoint, and the newest messages stay in it as text.

- **Token Meter**: Anchors to the latest `usage.prompt_tokens + usage.completion_tokens`, plus an estimate of what the surface gained and lost since. Without an anchor, as after a fold, it estimates the prompt, tools, and surface. The measurement shown for a session is redone when a step's answer, an interruption, a compaction or a rewind arrives, so it moves once per step.
- **Triggers**: Before each step above `compaction.threshold` (75% of the context), overflow repair on a context-length error, manual `/compact`.
- **Shorten (`compaction/prune`)**: Older `tool/result` texts over `prune_min_bytes` keep their beginning and end, with a note on how to read the rest. This happens only if it alone brings the session to 65% of the limit; anything less would break the cached prefix again a few steps later.
- **Fold (`compaction/start`, `compaction/summary`, `compaction/end`)**: Replaces everything the model has answered. Messages without an answer and tool results it has not read yet stay as they are; overflow repair folds those results too. The summary request replays the span unchanged behind the frozen `request_header` (a KV-cache hit). If that does not fit, tool results are shortened in the request, then the history is folded in parts from the oldest on, so nothing is left out.
- **Checkpoint**: One user message with the summary, fresh context and the user page, the task list word for word, the request being worked on in the user's words, and the newest messages as text (`compaction.keep_recent`, 16% of the context and at most 32k tokens). It says which `seq` it covers and how to read the originals. The payload keeps `content` (the summary, which people see and search) apart from `wire_content` (what the model gets).
- **Failures**: A summary that is empty, cut off, or not shorter than its span changes nothing. The next attempt waits a minute, then twice as long each time up to 30 minutes, or until the model changes; meanwhile old results are still shortened. Overflow repair does not wait, and without a usable summary it writes a checkpoint without one, so the session goes on.

## 6. Per-Session Actor

One owning Go goroutine per active session. Turns and manual compaction are mutually exclusive:
- **Queue (default while busy)**: Appends to ordered session inbox; editable/cancellable before pickup; drains on turn settle.
- **Interrupt**: Cancels turn context, closes SSE stream, kills `-pgid` subprocesses, persists `run/interrupted` preserving partial assistant text, immediately starts fresh turn.
- **Stop**: Cancels active work, including a running compaction, and holds queued messages until the user sends again.
- **Continue**: `POST /api/sessions/{id}/resume` runs the last turn on from its newest step when it ended without a complete answer (stopped, failed, paused, cut off, or restarted). It records `run/resumed`, which adds a note for the model only when it was cut off or its own words come last; after a plain failure the same request is sent again. It runs before held messages. `POST /api/sessions/{id}/queue/send` releases held messages on their own.
- **Goal** (`internal/agent/goal.go`): `POST /api/sessions/{id}/goal` takes what follows `/goal`: `pause`, `resume`, `clear`, or a new goal, which replaces the old one. While the goal is active and no message is queued, the actor starts the next round: a turn whose message (source `goal`) repeats the objective. Queued messages and interrupts run in between. The agent ends the goal with the `goal` tool; a failed turn, a turn paused for repeating itself, Stop, editing a message, a restart, or 50 rounds pause it, and resuming grants more rounds. With background jobs or subagents running, the next round waits for them, at most 5 minutes. Requirements that contradict each other are a reason to report the goal as blocked, not to satisfy the check with a trick. Only the end of a goal sends a notification. A branch starts without a goal.
- **Problems**: A failed turn records a `system/notice` with a readable `message`, a stable `problem` code, and the raw error in `detail`.
- **Edit and retry**: Sending with `replace_seq` stops the session, rewinds to that user message, and sends the new text. Branching copies the log up to an event into a new session.
- **Limits**: A turn pauses with a notice after `agent.max_steps` (default 100). With `agent.auto_continue` (off by default) it goes on by itself while the plan has unfinished items and changed since the last such point, at most five times; the pause card offers to turn this on. The same call with the same result gets a reminder at its 3rd and 5th time within the last 60 calls, and pauses the turn at its 6th (`internal/agent/repeat.go`), unless most calls in between were new. Results that differ only in numbers count too, with a pause at the 20th. New file content starts the count over, but a file that returns to content it had before counts by itself, also across the rounds of a goal. Model calls retry transient failures twice, and rate limits or an unreachable gateway for about 90 seconds, only before any answer text has streamed, and fail after 10 minutes of silence.
- **Fallback models**: When a model is busy, missing, stalled, or failing before any answer text has streamed, the turn goes on with the next alias in `litellm.fallbacks` whose context holds the conversation, and records a notice. The switch lasts for that turn. A busy model with a fallback is retried twice instead of for 90 seconds. After an unreachable endpoint or a refused key, only models of other endpoints are tried. A session whose model was removed from the settings uses the default model.
- **Restart**: Shutdown records `run/interrupted` with reason `restart` and any unsent queued messages, which the UI offers to send; startup settles sessions left active by a crash. SIGINT, SIGTERM and SIGHUP start a shutdown (`cmd/chaski/shutdown.go`): turns stop while open web requests finish, then background commands get SIGTERM and 2 seconds before SIGKILL, alongside browsers and MCP servers, and the database closes last. After 8 seconds, or at a second SIGINT or SIGTERM, Chaski kills the process groups it started, logs what was unfinished, and exits with status 1. Messages still queued when Chaski itself is killed with SIGKILL are lost.
- **Idle actors**: An actor with no queued or running work, no armed goal and no background work for the session ends after 10 idle minutes, dropping its goroutine, file observations, repeat counts and shared-page versions. A message that arrives later starts a fresh actor, and the files the session read before count as unread to `write` and `edit`.

## 7. Discord Dedicated-Channel Thread Bridge

- Ignores all DMs (`m.GuildID == ""`). Listens only to `DISCORD_CHANNEL_ID` and child threads (`ParentID == DISCORD_CHANNEL_ID`).
- Two-way auto-thread sync (Web <-> Discord), thread title auto-updated after turn 1. Subagents and scheduled runs with their own session get no thread.
- Each step's text is a message of its own. Streaming editor throttled to 1 edit / 1000 ms, rolling over near 1900 chars or attaching `.md` for large outputs. At most two side questions (`/btw`, `!btw`) are answered at once; more are turned away with a message.
- `!interrupt`, `/interrupt`, `/stop`, `/continue`, `/compact`, `/goal` (or `!goal`, which can also start a thread), and `⏳` reaction on queued messages until picked up. Attachments work as in the web UI.

## 8. Material 3 Web PWA & Telemetry UI

- React 19 + TypeScript + Vite + `@mui/material` styled to Material 3 Expressive (tonal panes, shape-morphing controls, spring motion, desktop Navigation Rail -> mobile Bottom Bar/Drawer, installable PWA).
- **Theme** (`web/src/theme/m3.ts`): Light and dark schemes in marigold and teal, or generated from any color with Google's `material-color-utilities` (`palettes.ts`): four styles in shades of one color and four with several. The color can also follow the start page picture or the accent color the browser reports (CSS `AccentColor`; hidden where unsupported). The choice is kept per browser (`appearance.ts`); chart and error colors never change. Components take colors from `m3Tokens`, which are CSS variables that follow `data-theme` on the root element; `useColors` has the literal values for sandboxed frames. System, Light, or Dark is chosen in Settings, kept per browser, and applied before the first paint by a script in `index.html`. Google Sans Flex and Google Sans Code are bundled, so nothing loads from outside.
- **Chat**: Navigation Rail plus a session list grouped by day or project (kept per browser), with pinned sessions on top. Events render as turns: each tool call is paired with its result as one step, and a finished turn folds its steps into a single "Worked for" row above the answer. The composer holds attachments, the pickers for model, thinking effort, and approvals (and the project folder before the first message), and Queue/Interrupt/Stop. Above it sit, when present, running subagents, background jobs, the goal, the plan, queued messages, and the approval card. Messages nobody typed render as a folded row. A long conversation opens with its last 30 turns; earlier ones are drawn as the reader scrolls up or jumps to them. `GET /api/sessions/{id}` takes `limit`, `before` and `around` and answers `has_more`, so history is read a page at a time. Answers can be copied, retried with any model, and branched; user messages can be edited and sent again; sessions export as Markdown or JSON. `/btw <question>` (`!btw` or `/btw` in Discord) asks a side question through `POST /api/sessions/{id}/btw`: the model sees the conversation behind an unchanged prompt prefix, a running turn goes on, and neither question nor answer is saved. Queued messages are edited inline. A session is created with its first message. Sessions with events after `sessions.seen_at` carry an unread dot; opening a session marks it read server-side.
- **Waiting**: While no text arrives, the chat says what is happening: reading the conversation with its size in tokens, thinking, or writing a tool call with its size (`tool_delta`, `web/src/lib/waiting.ts`).
- **Sending**: A sent message shows at once as “Sending…” until the server's copy arrives (`usePending.ts`). One that cannot be sent returns to the composer.
- **Approvals**: The number of waiting requests in all sessions shows in the tab title and on the app icon, and each new one plays a sound that can be turned off per browser.
- **Start page**: Below the composer: requests waiting for the user, running sessions, and recent projects, which set the folder of the next session.
- **Markdown**: Tables have a header row, column alignment, `<br>` in cells, their own sideways scroll, and a button that copies them for a spreadsheet. Code blocks name their language.
- **Thinking**: With `ui.show_thinking` (off by default) reasoning shows as a folded row with a one-line summary, live while it streams.
- **Files**: A drawer lists the files `write` and `edit` changed in a session and its subagents, with diffs, undo, and download. Downloads are limited to the session's folder and those files.
- **Tasks**: Scheduled tasks with their next run, run history linking to sessions, run now, pause, edit, and delete.
- **Usage**: Tokens per day and model, cache rates, median speeds, the largest sessions, and the slowest calls, which open in the Turn Inspector.
- **Start page picture** (`internal/backdrop`): Off by default. `GET /api/backdrop?source=bing|nasa|any` picks from Bing's last two weeks or NASA's image library, neither of which needs a key. The server downloads the image, so the browser contacts no third party and can read the picture's main color for the theme. Only these services' hosts are fetched.
- **Inline Graphics**: Fenced `html` and `svg` blocks render inside a sandboxed `<iframe sandbox="allow-scripts">` (opaque origin, no `allow-same-origin`, self-contained CSP) with Preview/Code toggle, copy, expand dialog, auto-height via `postMessage`, and CSS variables of the active theme; streaming blocks stay as code until finished. The page replaces the workspace image paths in a block with `data:` URLs (`web/src/lib/graphicImages.ts`), because the sandbox itself can load nothing; paths that fail are listed under the graphic.
- **Telemetry**: Session header shows context usage and cache rate; each answer shows `TTFT`, `% cached`, `Prefill`, and `Decode`, opening the Turn Inspector side sheet (`Summary`, `Payload`, `Result`, `Schema`, `Timing`).
- **Navigation**: The rail holds New, Search, Sessions, Tasks, and Wiki at the top, and Usage, Tools, and Settings at the bottom. The mobile bar holds Sessions (tapped again, it opens the session list), Tasks, New, Search, and More. Settings > Appearance can hide any page except Sessions and Settings, plugin pages included, from both (kept per browser); hidden pages still open from the command palette. On Settings and Tools, a side panel (`SectionedPage`; a sideways-scrolling row below 1200px) jumps between the sections of the page and marks the one being read.
- **Command palette**: `Cmd/Ctrl+K` lists recent sessions and commands (`web/src/hooks/useCommands.ts`): views, actions on the open session, and themes. Typing filters them and adds full-text message results, which jump to the matching turn. Snippets render as text, never as HTML.
- **Wiki**: Rendered pages with an explicit edit mode and a human-only Git diff history drawer.
- **Tools**: System prompt editor, tool schemas, plugins (enable, disable, reload, open UI), MCP servers (add, edit, reconnect, turn off; saved secrets are never sent back). A session with an older header offers to reload it at the top of its chat.
- **Model endpoints** (`internal/config/endpoints.go`, `internal/api/endpoints.go`): Besides the gateway of `config.yaml`, any number of OpenAI-compatible services can be added under Settings > Models, several keys for one service included. A model names its endpoint with `endpoint`; without one it is on the gateway. The choice of services comes from the public list at `https://models.dev/api.json` (`internal/providers`), read when the dialog opens and kept for a day; without it, about 20 built-in ones are offered. An endpoint is saved only once it has answered `/models`. A service without such a list gets the public one, which also fills in image support and context sizes and leaves out models that cannot call tools. Keys are redacted like other secrets and never sent back. With `CHASKI_MANAGED`, all of this is off and `endpoints.json` is ignored: models come only through Chaski Relay, which enforces the key policy and records usage. Gemini's thought signatures are kept with tool calls and returned only to Google. The picker in a chat can be searched by model, alias, and endpoint. Opening an empty session on a local or private endpoint sends one tiny warm-up request to prime its prompt cache; public endpoints are never warmed.
- **Setup** (`web/src/components/SetupPage.tsx`): While the settings report a `model_problem`, meaning there is no usable default model, the start page is replaced by three steps: connect a service, choose a model, and test it. `POST /api/config/models/test` asks the model for a short answer with a tool attached, since chats need tools. The model is saved as the default and the coding agent's only after it has answered.
- **Model limits**: Context sizes come from each endpoint in use (`/model/info`, else `/models`) at startup and every 15 minutes. A model with several deployments gets the smallest, since any of them can serve a request. `context_window` in `config.yaml` overrides this; 131072 applies until a limit is known. When a model refuses a reasoning effort, the client learns the accepted levels from the error, retries with the nearest, and the picker then offers only those.
- **Settings**: Edits the live settings (model aliases, titles, step limit, thinking, memory, approval rules, compaction, search URLs) through `/api/config/settings`, which applies them and writes only changed keys to `config.yaml`, keeping comments and `${VAR}` references. Startup configuration is read-only and secrets are reported only as set or not set.
- **Sync**: Hash routes (`#/chat/<id>`, `#/tasks`, `#/wiki`, `#/tools`, `#/usage`, `#/settings`, `#/plugin/<id>`). The first load is one request: `GET /api/bootstrap` returns the auth state, settings, sessions, approvals, plugins, notices, unread count and update status; without a valid token it returns only the auth state. WebSocket events patch local state; refetches are coalesced, and a reconnect triggers a full refresh. Streamed output goes through a feed of its own (`web/src/lib/feed.ts`), drawn every 80 ms, so only the open conversation renders; Markdown is parsed again only from the last finished block on (`web/src/lib/markdownBlocks.ts`). Failed requests always surface to the user; a session that cannot be loaded says why and retries every 3 seconds, and one already on screen stays. Unsent messages are kept per session in the browser (`web/src/lib/drafts.ts`).
- Optional M3 Auth unlock dialog.
- **Transfer**: Text is compressed for other machines, but not for a browser on this one. API answers are never cached by the browser; hashed assets are cached for good.
- **Request safety**: Cross-origin writes and WebSocket connections are rejected. Without `AUTH_TOKEN`, only private host names and IP addresses are served, which stops DNS rebinding. Login attempts are rate-limited per client address (20/min, burst 10; `429` with `Retry-After`), and every response echoes an `X-Request-ID`. A WebSocket client that falls behind is disconnected and resyncs with `GET /api/sessions/{id}?after=<seq>`.

## 9. Project Folders

Each session works in one folder, chosen before its first message; the default is `workspace/`. The wiki page `user` (at most 4 KB) is put in front of the first message of every session but a subagent's, because models rarely open it when they see only its name. Later messages carry it only when it changed; a version still in the conversation gets a one-line reference, and its deletion is announced (`internal/agent/instructions.go`). What the user says in the conversation takes precedence.

## 10. Background Services

- **Scheduled tasks** (`internal/schedule`): Checked every 5 seconds. `cron` has five fields in the server's time zone. A task either continues the session it was created in or gives every run its own hidden session without the `schedule` tool. After downtime a missed task runs once. A run that is due while the last one is still going is recorded as `skipped`.
- **Server log** (`internal/logs`): Everything the server logs goes to standard error and `logs/chaski.log`, without configured secrets. Lines not marked `info:` are problems; the last 100 show under Settings (`GET /api/logs`) and outlast a restart. On-demand request logs carry `request_id`, method, path (never query or body), status, duration, bytes, and remote address; `/api/` 2xx–4xx responses are `info:` lines while 5xx responses are problems. Sign-in success, failures, rate limits, and token changes are logged without their secrets.
- **Notifications** (`internal/notify`): When a session needs approval, and when a turn ends, saves a notice and pushes it to every subscribed browser. The bell in the app lists the last 100 (`GET /api/notices`), and looking at a session marks its notices read. The service worker drops them while a Chaski window has focus. Subscriptions a push service reports as gone are removed. Browsers require HTTPS or localhost.
- **Memory** (`internal/memory`): Every 5 minutes, sessions quiet for 30 minutes are reviewed with the `fast` model. Only what the user typed is read, in parts of 12 KB until the end of the session. At most three lasting facts per part go to the wiki page `user`; a fact that changed takes the place of the old line, and the prompt prefers saving nothing. A session whose review fails waits 10 minutes, then longer, without holding up others. Nothing is reviewed while peers can read the page. `memory.off` turns it off.
- **MCP** (`internal/mcp`): Connects to the servers in `mcp.json` in the background and reconnects once when a call finds a server gone. `${VAR}` in environment values, headers, and URLs is expanded; secret-like `${VAR}` references are removed from the shared process environment, and configured MCP secrets are redacted from tool output and server logs. New sessions pick up tool changes.
- **Plugins** (`internal/plugins`): Directory-based bundles under `$CHASKI_HOME/plugins/<id>/`, each containing `plugin.json` (`name`, `description`, `icon`, `nav`, `ui`, `env`), optional `tools/*.json` (`exec`/`http` handlers, with `ui_only: true` for actions hidden from the model), optional `ui/index.html`, optional `skill.md` (surfaced by path in the per-turn context block for on-demand `read`), and optional `approvals.yaml`. Official plugins live under `plugins/<id>/` in the GitHub repository (`hnasheralneam/chaski`, overridable via `CHASKI_PLUGINS_REPO`/`REF`/`PATH`) and can be browsed and installed via `GET /api/plugins/catalog`, `POST /api/plugins/install`, `DELETE /api/plugins/{id}`, the **Official plugins** dialog on `#/tools`, or `chaski plugin list|install|remove`; installs download the repo tarball, validate the extracted plugin in a staging directory, preserve executable bits and any existing `state/` folder, and swap atomically. Its rules come after the user's in `config.yaml` and can only make things stricter: `ask` and `deny` work for any tool, `allow` only for the plugin's own, and none replaces the built-in questions about Chaski's own configuration. Enabled/disabled state is persisted in `plugins/state.json`; while that file cannot be read, no change is made and a fresh start loads no plugins. A plugin that is turned off stops at once, also in sessions whose frozen header still has its tools. Tool names already taken by `tools/` or an earlier plugin are reported on the Tools page. A plugin can also ask for one HTTP MCP server (`mcp`: `url`, `headers`) and for addresses its page connects to (`network`), both with `${NAME}` for variables it lists in `env` (`internal/plugins/access.go`). They stay off, while the rest works, until the user approves the filled-in addresses on the Tools page (`PUT /api/plugins/{id}` with `approve`, refused with 409 when they are not what the plugin asks for now). `state.json` keeps those addresses and never a header, so a changed address has to be approved again and a new token does not; the agent is asked before it touches that file. The server runs in the ordinary MCP client as `mcp__<plugin id>` (`internal/mcp/plugins.go`): tried again every 30 seconds until it answers, never following a redirect to another address, and off when `mcp.json` has a server of that name. The plugin's `approvals.yaml` covers its tools. `network` fills only `connect-src` of the page's policy; the page keeps its opaque origin, so connections carry `Origin: null` and no cookies. It does not limit `exec` and `http` tools, which run on the server. With `CHASKI_MANAGED`, `network` is refused. Plugins are rescanned when they are used and after every turn, and open pages follow through `plugins_updated`. Plugins with a `ui` entry appear in the navigation rail and command palette and render inside a full-height `<iframe sandbox="allow-scripts allow-forms">` with strict CSP (`connect-src 'none'` unless addresses are approved, `form-action 'none'`), placed before everything the plugin wrote; the app's own `frame-src 'none'` keeps the frame from navigating away, and links open in a new tab, live Material 3 theme tokens, and a `window.chaski` `postMessage` bridge (`call(action, args)`, `openChat(prompt, title)`, `toast(message)`, `reload()`) backed by `POST /api/plugins/{id}/call/{action}`. For the page, an `exec` action returns standard output alone and fails on a non-zero exit; the model sees both streams. Variables declared in `env` come from the environment or `.env`, are taken out of the environment other commands inherit (`mcp.json` can still use them), and are passed only to that plugin's handlers; `${NAME}` in an `http` handler's `url` stands for one. Those with secret-like names are redacted from tool output and from what the page receives, also while the plugin is off.
- **Team** (`internal/team`): In a container managed by Chaski Enterprise, asks Enterprise every minute for the user's shared wiki spaces, MCP servers, and chat server. Shared MCP servers appear as `team-<name>`, live only in memory, and go through Enterprise, which adds the credentials. The chat server is joined once. The context line names the shared spaces but not their pages, and `internal/memory` never writes to them.
- **Groups / Peer Network** (`internal/peer`, `009_peers.sql`, `#/groups`): Connects outbound over WebSocket (Ed25519 challenge-response auth) to one or more standalone `chaski-relay` servers, pinning the server fingerprint saved at join. Peer chat history lives in dedicated `peer_*` tables (strictly excluded from `session_search` and `internal/memory`). Peer turns run in an isolated, allowlist-only runner (`peer_wiki_read`, `ask_owner`, `no_reply`) with no `volatileContext` or local/MCP tools. Wiki sharing uses explicit per-`(server, scope, slug)` grants with lowest-common-denominator channel scoping, `wiki/user` hard-blocked, async opaque `ask_owner` prompts, Wiki UI sharing badges, and `context_epoch` resets on revoke. At most 4 peer turns run at once; further triggers are logged and dropped. Peer attachments are downloads with `nosniff`; only raster images from a small whitelist are inline, under a sandboxing CSP.

- **Backups** (`internal/backup`): `chaski export`/`import` and Settings → Backup write and read one zip with `manifest.json`, `db/<table>` (`COPY` text from one repeatable-read transaction), `home/`, and `workspace/`. `logs/` and `backups/` are left out, as are the machine's own settings: the `server`, `database`, and `workspace` sections, `DATABASE_URL`, `AUTH_TOKEN`, `CHASKI_*`, and `DESKTOP_*`. An import checks the whole file, backs up the current data to `backups/`, and unpacks next to the files it will replace. In one transaction it rebuilds the tables at the backup's migration, loads them, migrates them, moves workspace paths, and swaps the files last; an error puts everything back, and a journal lets the next start undo a swap that was cut off. In the browser, the upload is staged as `.import.zip`; Chaski shuts down, replaces its own process, and imports before any service starts. Managed instances have neither. A new table must be added to `backupTables` in `internal/store/backup.go`.

## 11. Tests

`cmd/chaski-eval` scores each model alias on a fixed set of small tasks in temporary folders with a temporary database. Checks look at files, tool calls, and stored state rather than wording where possible.


`npm test` in `web/` covers the form, route, and plugin page helpers with Node's own test runner (22.18 or newer).

Database tests need `TEST_DATABASE_URL` and create and drop their own databases; they never use `DATABASE_URL`.

`.github/workflows/ci.yml` runs all of this with a database on every push to main and every pull request. `release.yml` runs it again for a `v*` tag, then publishes the binaries and checksums that `install.sh` downloads.

[TESTING.md](TESTING.md) is the full strategy across Chaski, chaski-relay, and Chaski Enterprise.
