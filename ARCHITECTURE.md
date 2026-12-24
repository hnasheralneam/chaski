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
| Backend | Go 1.24+ (single static binary with `//go:embed web/dist`) |
| Database & Search | PostgreSQL 17 (`pgx/v5`, native `tsvector` GIN, `LISTEN/NOTIFY`) |
| LLM Gateway | LiteLLM (OpenAI-compatible `/v1/chat/completions` SSE, `stream_options: {"include_usage": true}`) |
| Discord Adapter | `discordgo` (dedicated guild text channel only; DMs ignored; 1-to-1 auto-threads) |
| Coding Sub-Agents | Pi CLI (`pi --mode rpc --no-session`) JSONL stdin/stdout RPC |
| Web Search / Fetch | SearXNG (`/search?format=json`) + Firecrawl (`/v2/scrape`) |
| Web / Mobile UI | React 19 + TypeScript + Vite + `@mui/material` (Material Design 3 tokens) + PWA |
| Auth | Optional single-token Bearer / `HttpOnly` cookie (`AUTH_TOKEN`; open when unset) |

## 2. Single Data Directory (`CHASKI_HOME`), Config & KV-Cache Invariance

All config and agent-related state lives inside one directory (`CHASKI_HOME`, `--home` flag, default `./data`), strictly separate from the binary and source code:

```text
$CHASKI_HOME/
├── .env                # Optional local secrets (LITELLM_API_KEY, DISCORD_BOT_TOKEN, AUTH_TOKEN)
├── config.yaml         # Server, Postgres DSN, LiteLLM aliases, Search, Pi, Discord
├── system_prompt.md    # Concise (< 450 tokens) static system prompt
├── tools/              # Flat JSON tool schemas (builtin + model-authored) + bin/
└── workspace/          # Agent working directory
    ├── wiki/           # Git-tracked canonical present-tense wiki pages
    └── .chaski/spills/ # Spilled large tool outputs
```

The model request envelope contains strictly two config sources plus the derived session surface:
- `$CHASKI_HOME/system_prompt.md` — concise (< 450 tokens) static prompt covering tone, autonomy, present-tense wiki rules, and tool authoring.
- `$CHASKI_HOME/tools/*.json` — flat JSON schemas for every tool (built-in and model-authored).

Tool handlers:
- `"handler": "builtin"` — compiled Go handler matching `name`.
- `"handler": "exec"` — runs `command` in workspace with raw JSON args on stdin and flat top-level scalar args mirrored as `TOOL_ARG_<UPPER>`, piped through the byte-cap/spill pipeline.
- `"handler": "http"` — JSON POST to `url`, piped through the byte-cap/spill pipeline.

KV-cache rules:
1. **Frozen Session Snapshot**: On session creation (or `/reload-tools`), snapshot `system_prompt.md` and alphabetically sorted canonical `tools[]` JSON into `sessions.request_header` (`{system_prompt, tools, tools_json, header_hash}`). Every turn sends byte-identical headers.
2. **Zero Volatile Data in System Prompt**: Never inject timestamps, git status, or wiki index into `system_prompt.md`.
3. **Per-Turn Context Attachment**: Prepend volatile metadata (date/time, workspace path, wiki page index) to the new user message only when it changes; never mutate prior messages.
4. **Canonical JSON Serialization**: Sort JSON object keys deterministically before sending to LiteLLM.

## 3. PostgreSQL Event-Sourced Schema

Tables:
- `sessions`: `id`, `title`, `model_alias`, `workspace_path`, `discord_msg_id`, `discord_thread_id`, `request_header` (JSONB), `last_seq`, `status` (`idle | running | compacting`), `created_at`, `updated_at`.
- `session_events`: `id`, `session_id`, `seq` (unique per session), `kind`, `source` (`web | discord | system | subagent`), `payload` (JSONB), `telemetry` (JSONB), `search_text`, `search_tsv` (generated `tsvector` with GIN index), `created_at`.
  - Event kinds: `user/message`, `assistant/message`, `tool/call`, `tool/result`, `compaction/start`, `compaction/prune`, `compaction/summary`, `compaction/end`, `subagent/event`, `pi/event`, `system/notice`, `run/interrupted`.
- `session_blobs`: `sha256`, `mime_type`, `byte_size`, `disk_path`, `created_at`.

Cross-client sync:
- Every event append locks `sessions(id)` (`FOR UPDATE`), increments `last_seq`, inserts `session_events`, and fires `pg_notify('chaski_events', ...)`.
- `session_search` uses `websearch_to_tsquery('english', $1)` ranked by `ts_rank_cd` with `ts_headline` snippets across full pre-compaction history.

## 4. Core Tools

Large tool outputs (> 12 KB or > 300 lines) are truncated with head+tail preservation and spilled to `workspace/.chaski/spills/<sha256>.txt` (recorded in `session_blobs`).

- `read`: Line-numbered read (`path`, `offset`, `limit`); records `mtime` + `SHA-256` in session observation map.
- `edit`: Literal unique `old_string` -> `new_string` replacement (`replace_all` optional); does not reject files inspected via `execute`; triggers `FS_STALE_VERSION` only if `read` observed an older version.
- `write`: Creates/overwrites a file; refuses to overwrite an existing file not previously read via `read`.
- `glob` / `grep`: Fast globbing and ripgrep-backed regex search.
- `execute`: `bash -lc` in `workspace_path` (or `cwd`) with `SysProcAttr{Setpgid: true}` for `-pgid` kill on interrupt; supports `timeout_sec` and `run_in_background` with `job_id` polling.
- `web_search` / `web_read`: SearXNG JSON search + Firecrawl `/v2/scrape` markdown.
- `wiki_list`, `wiki_read`, `wiki_write`, `wiki_edit`, `wiki_delete`: Present-tense markdown strictly inside `workspace/wiki/` with automatic Git commits (`wiki: <op> <slug>`).
- `session_search` / `session_read`: Postgres FTS across all sessions + range inspection by `seq`.
- `subagent`: In-process child loop with clean context, selectable `fast`/`main` alias, step cap (default 20), `subagent` stripped from tools, streams `subagent/event`, returns final report.
- `pi_agent`: Spawns `pi --mode rpc --no-session --provider <litellm> --model <code_alias>` in any `cwd`, reads LF-delimited JSONL RPC events, forwards `pi/event`, waits for `agent_settled`, returns summary + git status/diff; sends RPC `abort` + `-pgid` kill on interrupt.

## 5. Compaction & Token Metering

- **Replay-Aware Token Meter**: Anchors `totalTokens` to latest `usage.prompt_tokens + usage.completion_tokens` plus signed heuristic deltas for subsequent surface appends/prunes/folds.
- **Triggers**: Automatic pre-step (> 75% context window), overflow repair on context-length error, manual `/compact`.
- **Stage 1 (`compaction/prune`)**: Replaces oversized older `tool/result` payloads on the derived surface with compact pointers; skips Stage 2 if pressure drops below threshold.
- **Stage 2 (`compaction/start`, `compaction/summary`, `compaction/end`)**: Locks session, picks oldest span `[startSeq, endSeq]` with `toolPairingBalancedBefore(startSeq)` and `toolPairingBalancedAfter(endSeq)`, summarizes using the frozen `request_header`, appends `compaction/summary` with `surfaceOp: {"op": "replace", "startSeq": X, "endSeq": Y}`, and always closes with `compaction/end` in `defer` (unmatched `compaction/start` triggers recovery on reload).

## 6. Per-Session Actor

One owning Go goroutine per active session:
- **Queue (default while busy)**: Appends to ordered session inbox; editable/cancellable before pickup; drains on turn settle.
- **Interrupt**: Cancels turn context, closes SSE stream, kills `-pgid` subprocesses, persists `run/interrupted` preserving partial assistant text, immediately starts fresh turn.
- **Stop**: Cancels active work without enqueuing a new prompt.

## 7. Discord Dedicated-Channel Thread Bridge

- Ignores all DMs (`m.GuildID == ""`). Listens only to `DISCORD_CHANNEL_ID` and child threads (`ParentID == DISCORD_CHANNEL_ID`).
- Two-way auto-thread sync (Web <-> Discord), thread title auto-updated after turn 1.
- Streaming editor throttled to 1 edit / 1000 ms, rolling over near 1900 chars or attaching `.md` for large outputs.
- `!interrupt`, `/interrupt`, `/stop`, `/compact`, and `⏳` reaction on queued messages until picked up.

## 8. Material 3 Web PWA & Telemetry UI

- React 19 + TypeScript + Vite + `@mui/material` styled strictly to Material Design 3 (tonal elevation, pill shapes, desktop Navigation Rail -> mobile Bottom Bar/Drawer, installable PWA).
- **Chat**: Navigation Rail plus a session list grouped by day. Events render as turns: each tool call is paired with its result as one step, and a finished turn folds its steps into a single "Worked for" row above the answer. The composer holds the model picker and Queue/Interrupt/Stop; queued messages are edited inline. A session is created with its first message.
- **Telemetry**: Session header shows context usage and cache rate; each answer shows `TTFT`, `% cached`, `Prefill`, and `Decode`, opening the Turn Inspector side sheet (`Summary`, `Payload`, `Result`, `Schema`, `Timing`).
- **Search**: `Cmd/Ctrl+K` FTS modal that jumps to the matching turn. Snippets render as text, never as HTML.
- **Wiki**: Rendered pages with an explicit edit mode and a human-only Git diff history drawer.
- **Tools**: System prompt editor, tool schemas, and a reload prompt when the open session uses an older header.
- **Sync**: Hash routes (`#/chat/<id>`, `#/wiki`, `#/tools`). WebSocket events patch local state; refetches are coalesced, and a reconnect triggers a full refresh. Failed requests always surface to the user.
- Optional M3 Auth unlock dialog.
