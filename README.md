# Chaski

A lightweight, single-binary AI agent platform with a Material 3 web UI (PWA), PostgreSQL session history and search, a Git-tracked wiki, and optional Discord integration.

## Install

```bash
curl -fsSL https://mychaski.dev/install.sh | sh
```

The installer shows a one-screen summary before making changes, installs missing prerequisites (including Podman on Linux; on a Mac, get Docker Desktop first), and prints the URL and sign-in token when done. Open the URL to connect a model provider (OpenAI, Anthropic, OpenRouter, or your own OpenAI-compatible server).

- **Non-interactive**: `curl -fsSL https://mychaski.dev/install.sh | sh -s -- --yes --port 8090`
- **Upgrade**: run the install command again. Existing `.env`, data, and any edited or deleted prompt/tool files are preserved.
- **Modes**: `container` (default; includes PostgreSQL, Pi, and a browser) or `direct` (for use inside a VM; runs as a systemd user service on Linux or via `~/chaski/start.sh`).
- **Desktop**: add `--desktop` (or `CHASKI_DESKTOP=yes`) to give the agent a sandboxed XFCE/Firefox container on port `6080` (runs in Podman or Docker too). Approve the Desktop plugin on the **Tools** page. Unless you untick the box there, the agent then uses the desktop without asking each time. The desktop shares your projects folder and has internet access.

> **Security:** Chaski runs commands with the rights of its own user, including unattended `/goal` and scheduled tasks. Run it in a **virtual machine** (or a container if you have no VM). In the container image the agent runs as the unprivileged `chaski` user. Approval rules catch mistakes; they are not a sandbox. Login attempts are rate-limited per address, and API request logs include an `X-Request-ID` for troubleshooting.

Run the installer with `--help` for all options. Common env vars: `CHASKI_MODE` (`container`|`direct`), `CHASKI_LAN=yes`, `CHASKI_DESKTOP=yes`, `CHASKI_DATABASE_URL`, `CHASKI_DIR` (default `~/chaski`), `CHASKI_CHANNEL` (`release`|`git`), `CHASKI_VERSION` (default `latest`), `CHASKI_UPDATE_CHECKS` (`yes`|`no`), `CHASKI_AUTO_PATCH` (`yes`|`no`).

## Features

- **Chat & Web UI**: Multi-session chat, file/image paste & drop, queuing, interrupt/stop, `/btw` side questions, `/goal` autonomous rounds, and `Cmd/Ctrl+K` search across all history.
- **Approvals & Credentials**: Configurable approval rules in the browser or Discord, plus secret forms (`request_credential`) the model never sees.
- **Subagents, Background Jobs & Tasks**: Parallel subagents, background commands, scheduled reminders/tasks, and browser push notifications.
- **Files, Wiki & Usage**: Edit diffs with undo, present-tense Git-tracked wiki, and per-model token/cache/speed stats.
- **Office documents (plugin)**: Open PDF, Excel, Word, and PowerPoint files beside the chat, watch the agent change them, edit cells yourself, and undo any change. Add it during setup or run `chaski plugin install office`.
- **Tools, MCP & Plugins**: Edit `system_prompt.md` and JSON tools in **Tools**, connect MCP servers, and install plugins (`chaski plugin install <id>` or drop into `data/plugins/`). Plugins can add pages, and [panels beside the chat](plugins/README.md#a-panel-beside-a-chat).
- **Groups Relay & Discord (Optional)**: Connect **Groups** (`#/groups`) to a self-hosted [chaski-relay](https://github.com/hnasheralneam/chaski-relay) server, or bridge a Discord channel with 1-to-1 threads.

## Office documents

Install **Office** from Tools > Official plugins, or with `chaski plugin install office`. Then click an attached document, or a link to one in an answer, to open it beside the chat. Select cells or text and choose **Ask Chaski** to ask about them.

- The plugin needs Node.js 22.13 or newer on the server. The container image has it.
- Ask for a presentation to get a PowerPoint file with a title slide, text, charts, tables, pictures, and speaker notes, or ask for changes to one you have. Charts and text stay editable in PowerPoint.
- With LibreOffice on the server, slides and older formats show as pages, documents convert to PDF, and formulas are recalculated after a change. Without it, slides are drawn in the browser, which leaves out diagrams and effects, older formats do not show, and Excel recalculates when it opens the file.
- The container image with LibreOffice has `-office` after its version. Install it with `CHASKI_IMAGE=ghcr.io/hnasheralneam/chaski:<version>-office`. An installation with its own `CHASKI_IMAGE` gets no automatic patches, so name the new version when you upgrade.
- Attachments can be up to 100 MB. Documents over 64 MB can be downloaded, but the agent cannot change them.

## Desktop app

The desktop app opens your Chaski and lets it run commands on your computer.

- **Windows 10 and 11**: [Chaski-Setup.exe](https://github.com/hnasheralneam/chaski/releases/latest/download/Chaski-Setup.exe)
- **macOS 13 or newer**: [Chaski.dmg](https://github.com/hnasheralneam/chaski/releases/latest/download/Chaski.dmg)
- **Ubuntu and Debian**: [.deb](https://github.com/hnasheralneam/chaski/releases/latest/download/Chaski-linux-amd64.deb) ([ARM](https://github.com/hnasheralneam/chaski/releases/latest/download/Chaski-linux-arm64.deb))
- **Fedora and openSUSE**: [.rpm](https://github.com/hnasheralneam/chaski/releases/latest/download/Chaski-linux-amd64.rpm) ([ARM](https://github.com/hnasheralneam/chaski/releases/latest/download/Chaski-linux-arm64.rpm))

It needs Google Chrome, Chromium, or Microsoft Edge, which Windows already has. The installers are not signed yet. If Windows warns you, choose **More info**, then **Run anyway**. On a Mac, allow the app in System Settings under **Privacy & Security**.

The app asks where your Chaski is:

- **Connect to my server**: enter its address and sign-in token. The address must use HTTPS, unless it is this computer. The app remembers the address, but not the token.
- **Install Chaski on this computer**: runs the installer above in a terminal window, then opens Chaski. A Mac needs Docker Desktop first, and Windows needs WSL 2; the app shows how to set them up.
- **Chaski Cloud** is coming soon.

To use the computer, choose it under **Computer access** in a chat and approve the request on the computer. Then ask Chaski to run a command there, such as `hostname`. Commands without a target still run on the server. On your computer they start in your home folder with your environment, in Bash or, on Windows, in PowerShell 5.1 without a profile. Saved credentials selected for a command travel to that computer.

Grant access only to a Chaski you trust. The server enforces the approval rules of the chat and receives the output. Full access allows unattended commands as your user. Use the same picker to take access back, or close the **Connected** dialog to stop all commands and end access. Open the app again to reconnect.

## Configuration (`.env`)

Container installs read `~/chaski/.env` (apply changes with `~/chaski/compose up -d`, or `docker compose up -d` in that folder where it runs on Docker); direct installs read `~/chaski/data/.env`.

- `AUTH_TOKEN` — protects the web UI and API (generated by the installer).
- `LITELLM_BASE_URL`, `LITELLM_MODEL`, `LITELLM_API_KEY` — optional OpenAI-compatible gateway instead of configuring in the UI.
- `DATABASE_URL` — PostgreSQL URL (pre-set in container mode).
- `DISCORD_BOT_TOKEN`, `DISCORD_CHANNEL_ID` — optional Discord bridge.
- `SEARXNG_URL`, `FIRECRAWL_URL`, `FIRECRAWL_API_KEY` — optional `web_search` (falls back to DuckDuckGo) and `web_read` (falls back to direct fetch) tools.
- `DESKTOP_VIEW_URL` — override desktop WebSocket URL (e.g. `wss://desktop.example.com`).

Outside the container, Chaski requires [Pi](https://github.com/earendil-works/pi). The installer adds its standalone build, which needs no Node.js (on Alpine, the npm package). The `browser` tool is optional and needs Node.js: `npm install -g agent-browser && agent-browser install`.

## Development

### From source (Go 1.27+, Node.js)

```bash
cd web && npm ci && npm run build && cd ..
go build -o chaski ./cmd/chaski
docker compose up -d   # PostgreSQL (add --profile app to run Chaski too)
./chaski
```

### Desktop app from source

Run `go run ./cmd/chaski-client`. On Windows, build it without a console window: `go build -ldflags="-H windowsgui" -o chaski-client.exe ./cmd/chaski-client`. `CHASKI_INSTALL_URL` replaces the `install.sh` that the app runs.

`packaging/client/` builds the installers, and `.github/workflows/client.yml` builds and tries them on each system. They are signed once these repository secrets exist:

- **macOS**: `MACOS_CERTIFICATE` (a Developer ID Application certificate as base64 `.p12`), `MACOS_CERTIFICATE_PASSWORD`, `APPLE_ID`, `APPLE_TEAM_ID`, and `APPLE_APP_PASSWORD`.
- **Windows** (Azure Artifact Signing): `AZURE_TENANT_ID`, `AZURE_CLIENT_ID`, `AZURE_CLIENT_SECRET`, `AZURE_SIGNING_ENDPOINT`, `AZURE_SIGNING_ACCOUNT`, and `AZURE_SIGNING_PROFILE`.

A tag such as `v1.2.0-rc.1` makes a prerelease, which the download links skip.

### Data directory

```text
data/
├── .env              # Local secrets
├── .defaults.json    # Tracks unmodified default prompt/tool files
├── config.yaml       # Server, database, model, search, and Discord settings
├── mcp.json          # MCP servers (optional)
├── system_prompt.md  # Static system prompt
├── tools/            # JSON tool schemas
├── plugins/          # One folder per plugin (optional)
└── workspace/wiki/   # Git-tracked wiki pages
```

### Backup and moving

**Settings → Backup** saves everything to one zip file and imports it again, on the same machine or another. From a terminal:

```bash
chaski export [FILE.zip]   # Chaski may be running
chaski import FILE.zip     # stop Chaski first
```

The file holds sessions, settings, tools, plugins, and the workspace, **including API keys and saved logins**, so keep it private. Importing replaces what is there, after saving it to `data/backups/`. The database address, access token, listen address, and `CHASKI_`/`DESKTOP_` variables stay those of the machine. Folders outside the workspace that a session, schedule, or site uses are included too, except a whole home folder. On import, one that exists at its old path is used as it is; the others are put in `workspace/imported-<date>/`. What could not be packed is logged and listed under `skipped` in the zip's `manifest.json`. Other files elsewhere that a conversation only mentions are not included.

### Tests

```bash
TEST_DATABASE_URL='postgres://chaski:chaski@localhost:5432/postgres?sslmode=disable' go test ./...
cd web && npm test   # Node.js 22.18+
```

For technical design details, see [ARCHITECTURE.md](ARCHITECTURE.md). For the testing plan across Chaski, the relay, and Enterprise, see [TESTING.md](TESTING.md). For the relay protocol and the chat-platform adapter design, see [PROTOCOL-AND-ADAPTERS.md](PROTOCOL-AND-ADAPTERS.md).

## Releases & Updates

Pushing a version tag (e.g. `v0.1.0`) tests and publishes Linux/macOS binaries and the container image. Settings → Updates shows available updates. Turn on **Automatic patches** there to install patch releases (`v1.2.3` to `v1.2.4`, never `v1.3.0`) at night; Chaski restarts for them. It needs a versioned release that is not pinned, with update checks on.

- **Direct**: Chaski installs patches itself after 03:00 local time, once no session is running, or when it next runs.
- **Container**: a timer on the host (systemd, launchd, or cron) installs them after 04:00. The installer sets it up, and it does nothing while automatic patches are off. For an installation from before this setting existed, run the installer once more.
- **Chaski Enterprise**: Enterprise updates the instances it manages. They never update themselves, and have no such setting.
- `CHASKI_AUTO_PATCH=yes` or `no` for the installer makes the same choice, and replaces the one in Settings. With `yes`, a direct installation uses the host timer too, which restores the previous build when a patch does not start.

## License

[Business Source License 1.1](LICENSE). Free to use, including in production, except to offer a competing paid product. Converts to MPL 2.0 four years after each version's publication.
