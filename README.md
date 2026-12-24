# Chaski

Chaski is a lightweight, single-binary AI agent platform with a Material 3 web UI (PWA), PostgreSQL-backed session history and search, a Git-tracked wiki, and optional Discord integration.

## Features

- **Chat & Multi-Session Web UI**: Switch between sessions grouped by day, inspect tool steps, queue messages while a turn is running, or interrupt/stop at any time.
- **Full-Text Search**: Press `Cmd/Ctrl+K` to search across all past sessions, including pre-compaction history.
- **Telemetry & Turn Inspector**: View context usage, cache hit rate, TTFT, and prefill/decode stats on each answer.
- **Wiki**: Built-in present-tense markdown wiki with an edit mode and Git diff history.
- **Custom Tools & System Prompt**: Edit `system_prompt.md` and JSON tool definitions directly in the **Tools** view or inside your data directory.
- **Discord Bridge (Optional)**: Syncs a dedicated guild text channel with 1-to-1 auto-threads (supports `!interrupt`, `/interrupt`, `/stop`, and `/compact`).

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/hnasheralneam/chaski/main/install.sh | sh
```

You can override `CHASKI_VERSION` (default: `latest`) and `CHASKI_INSTALL_DIR` (default: `/usr/local/bin`).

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

Model aliases and server settings are configured in `data/config.yaml` (default listen address: `:8085`).

### 3. Run

Using the prebuilt binary:

```bash
./chaski
```

Or build from source (requires Go 1.24+ and Node.js for the web UI):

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

- **Chat (`#/chat/<id>`)**: Start a session by sending a message. Choose a model alias in the composer, and use **Queue**, **Interrupt**, or **Stop** while the agent is busy.
- **Wiki (`#/wiki`)**: Browse and edit markdown pages stored in `workspace/wiki/`, with automatic Git commits and a diff history drawer.
- **Tools (`#/tools`)**: Edit `system_prompt.md` and tool schemas (`tools/*.json`). Open sessions keep a frozen header for KV-cache stability and prompt you to reload when tools change.

## Data Directory Layout

```text
data/
├── .env              # Local secrets
├── config.yaml       # Server, database, model, search, and Discord settings
├── system_prompt.md  # Static system prompt
├── tools/            # JSON tool schemas
└── workspace/        # Agent working directory
    └── wiki/         # Git-tracked wiki pages
```

For technical design details, see [ARCHITECTURE.md](ARCHITECTURE.md).
