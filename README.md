# Chaski

Chaski is a lightweight, single-binary AI agent platform with a Material 3 web UI (PWA), PostgreSQL-backed session history and search, a Git-tracked wiki, and optional Discord integration.

## Features

- **Chat & Multi-Session Web UI**: Switch between sessions grouped by day, inspect tool steps, queue messages while a turn is running, or interrupt/stop at any time.
- **Images & Files**: Paste, drop, or pick them; the agent can also open images and take browser screenshots.
- **Approvals**: Commits, pushes, deletions, secrets, and more wait for your OK in the browser or Discord. Rules are yours to change.
- **Scheduled Tasks**: Reminders and repeating tasks, created in chat or on the Tasks page, with run history.
- **Notifications**: Browser push when Chaski finishes or needs you.
- **Subagents & Background Jobs**: Work continues while you talk, and results come back on their own.
- **Files**: Review diffs of every edit, undo them, and download files.
- **MCP**: Connect any Model Context Protocol server.
- **Command Palette & Search**: Press `Cmd/Ctrl+K` to run a command, jump to a session, or search the messages of all past sessions, including pre-compaction history.
- **Telemetry & Turn Inspector**: View context usage, cache hit rate, TTFT, and prefill/decode stats on each answer, and totals per day and model on the Usage page.
- **Wiki**: Built-in present-tense markdown wiki with an edit mode and Git diff history.
- **Custom Tools & System Prompt**: Edit `system_prompt.md` and JSON tool definitions directly in the **Tools** view or inside your data directory.
- **Discord Bridge (Optional)**: Syncs a dedicated guild text channel with 1-to-1 auto-threads (supports `!interrupt`, `/interrupt`, `/stop`, `/continue`, and `/compact`).

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/hnasheralneam/chaski/main/install.sh | sh
```

You can override `CHASKI_VERSION` (default: `latest`) and `CHASKI_INSTALL_DIR` (default: `/usr/local/bin`).

Chaski requires **`pi`** (`@earendil-works/pi-coding-agent`) as a core component. It is included in the Docker image, and `install.sh` installs it automatically via `npm` if it is not already on your `PATH`. To install it manually:

```bash
npm install -g @earendil-works/pi-coding-agent
```

The `browser` tool is optional and needs [`agent-browser`](https://github.com/vercel-labs/agent-browser), which the Docker image includes:

```bash
npm install -g agent-browser && agent-browser install
```

## Quick Start

### 1. Start PostgreSQL

```bash
docker compose up -d
```

### 2. Configure

Copy the example environment file and fill in your credentials:

```bash
cp data/.env.example data/.env
```

Key environment variables:
- `DATABASE_URL` — PostgreSQL connection string (default in `.env.example` matches `docker-compose.yml`).
- `LITELLM_API_KEY` — API key for your LiteLLM (OpenAI-compatible) gateway.
- `AUTH_TOKEN` — Optional; if set, protects the web UI and API with a bearer token / login dialog.
- `DISCORD_BOT_TOKEN` and `DISCORD_CHANNEL_ID` — Optional; enables the Discord thread bridge.
- `SEARXNG_URL`, `FIRECRAWL_URL`, `FIRECRAWL_API_KEY` — Optional; enables `web_search` and `web_read` tools.

Model aliases and server settings are configured in `data/config.yaml` (default listen address: `127.0.0.1:8085`; override with `CHASKI_LISTEN_ADDR`). To reach Chaski from another device, set `AUTH_TOKEN` first, then listen on `0.0.0.0:8085`.

### 3. Run

Using the prebuilt binary:

```bash
./chaski
```

Or build from source (requires Go 1.27+ and Node.js for the web UI):

```bash
cd web && npm install && npm run build && cd ..
go build -o chaski ./cmd/chaski
./chaski
```

Then open **http://localhost:8085** in your browser.

To store configuration and agent data in a different directory, pass `--home` or set `CHASKI_HOME`:

```bash
./chaski --home /path/to/chaski-data
```

## Using the Web UI

- **Chat (`#/chat/<id>`)**: Start a session by sending a message. Choose the project folder, model, thinking effort, and approval mode in the composer, and use **Queue**, **Interrupt**, or **Stop** while the agent is busy. Type `/btw` and a question to ask something on the side: it does not interrupt the agent and is not saved. When a run stops early, **Continue** picks it up after its last finished step, with the same model or another one; **Start over** discards its steps and sends the message again.
- **Tasks (`#/tasks`)**: See what is scheduled, run it now, pause it, and open past runs.
- **Wiki (`#/wiki`)**: Browse and edit markdown pages stored in `workspace/wiki/`, with automatic Git commits and a diff history drawer.
- **Tools (`#/tools`)**: Edit `system_prompt.md` and tool schemas (`tools/*.json`). Open sessions keep a frozen header for KV-cache stability and prompt you to reload when tools change. Add MCP servers here, or in `mcp.json`.
- **Usage (`#/usage`)**: Tokens, cache rate, and speed per day and model.
- **Settings (`#/settings`)**: Choose a light, dark, or system theme, its colors, and a Bing or NASA picture for the start page, all for this browser, and change model aliases, session naming, step limits, visible thinking, memory, notifications, approval rules, compaction, and web search addresses. Changes apply right away and are saved to `config.yaml`. Secrets and server settings are shown read-only.

## Data Directory Layout

```text
data/
├── .env              # Local secrets
├── config.yaml       # Server, database, model, search, and Discord settings
├── mcp.json          # MCP servers (optional)
├── system_prompt.md  # Static system prompt
├── tools/            # JSON tool schemas
└── workspace/        # Agent working directory
    └── wiki/         # Git-tracked wiki pages
```

## Tests

Database tests are skipped unless `TEST_DATABASE_URL` points at a Postgres server where they may create and drop databases:

```bash
TEST_DATABASE_URL='postgres://chaski:chaski@localhost:5432/postgres?sslmode=disable' go test ./...
```

To score your models on 22 small real tasks (this calls your gateway):

```bash
TEST_DATABASE_URL='...' go run ./cmd/chaski-eval -home data -models main,fast
```

For technical design details, see [ARCHITECTURE.md](ARCHITECTURE.md).
