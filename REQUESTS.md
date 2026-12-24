# Feature Requests

User-submitted feature requests for Chaski. Agents may pick these up when working
on the repo; move an item to **Done** (with a short note) when it ships.

## Open

### 2. Desktop app parity

Make the desktop app show everything the web UI can show, so the user has one
complete surface.

- Feature parity: chat, sessions, wiki, tools, search, and the new telemetry page.
- Reuse the existing web UI (PWA already exists) — prefer wrapping/embedding it
  rather than building a second implementation.
- Decide and document the delivery mechanism (e.g. PWA install wrapper,
  Electron/Tauri shell, or similar) in `ARCHITECTURE.md` before implementing.

## Done

- **1. Telemetry page**: the **Usage** page shows tokens per day and model, cache rates, median speeds, the largest sessions, and the slowest calls, which open in the Turn Inspector. Cost is not shown, because the gateway does not report prices.
- **3. Scheduled tasks view**: the **Tasks** page lists, creates, edits, pauses, runs, and deletes tasks, with a run history that links to each session. Tasks live in PostgreSQL rather than in JSON files, so runs, sessions, and history stay consistent; see section 10 of `ARCHITECTURE.md`.
- **4. Show model thinking**: Settings has "Show the model's thinking", off by default. It streams as a folded row above the answer and is never sent back to the model.
