# Chaski

Chaski is a lightweight, single-binary AI agent platform with a Material 3 web UI (PWA), PostgreSQL-backed session history and search, a Git-tracked wiki, and optional Discord integration.

## Features

- **Chat & Multi-Session Web UI**: Switch between sessions grouped by day, inspect tool steps, queue messages while a turn is running, or interrupt/stop at any time.
- **Images & Files**: Paste, drop, or pick them; the agent can also open images and take browser screenshots.
- **Approvals**: Commits, pushes, deletions, secrets, and more wait for your OK in the browser or Discord. Rules are yours to change.
- **Scheduled Tasks**: Reminders and repeating tasks, created in chat or on the Tasks page, with run history.
- **Notifications**: Browser push when Chaski finishes or needs you, and a bell that lists what you missed.
- **Subagents & Background Jobs**: Work continues while you talk, and results come back on their own.
- **Goals**: Type `/goal` and what to achieve, and Chaski works round after round until it is done or needs you.
- **Files**: Review diffs of every edit, undo them, and download files.
- **MCP**: Connect any Model Context Protocol server.
- **Plugins**: Folders that add tools, a page of their own, instructions, approval rules, and, once you approve the addresses, an MCP server or network access for their page. Install official plugins from the **Tools** page or with `chaski plugin install <id>`, ask Chaski to write one, or drop one into `data/plugins/`.
- **Command Palette & Search**: Press `Cmd/Ctrl+K` to run a command, jump to a session, or search the messages of all past sessions, including pre-compaction history.
- **Telemetry & Turn Inspector**: View context usage, cache hit rate, TTFT, and prefill/decode stats on each answer, and totals per day and model on the Usage page.
- **Wiki**: Built-in present-tense markdown wiki with an edit mode and Git diff history.
- **Custom Tools & System Prompt**: Edit `system_prompt.md` and JSON tool definitions directly in the **Tools** view or inside your data directory.
- **Discord Bridge (Optional)**: Syncs a dedicated guild text channel with 1-to-1 auto-threads (supports `!interrupt`, `/interrupt`, `/stop`, `/continue`, `/goal`, and `/compact`).

## Where to run it

Chaski runs commands with the rights of its own user, and with `/goal` and scheduled tasks it does so while nobody watches. **Run all of it in a virtual machine**, or in a container if you have no VM. Approval rules catch mistakes; they are not a sandbox.

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/hnasheralneam/chaski/main/install.sh | sh
```

It asks where Chaski should run and whether other machines may open it, then prints an address and a sign-in token. Open the address: the first page helps you connect a service such as OpenAI, Anthropic, or OpenRouter, or a server of your own, and tests the model you choose.

- **In a container** (the default): needs Docker with Compose. PostgreSQL, Pi, and a browser come with it. Chaski starts by itself again after a restart. Settings are in `~/chaski/.env`; run `docker compose up -d` in that folder after a change.
- **Directly on this machine**: for use inside a VM, since the agent then runs commands with your rights. You need Git, Bash, [ripgrep](https://github.com/BurntSushi/ripgrep), and Node.js 22 or newer; the script lists what is missing. PostgreSQL runs in Docker, or give the address of your own. Settings are in `~/chaski/data/.env`, and `chaski --home ~/chaski/data` starts Chaski.

Without a terminal, as in a setup script, give the answers ahead:

```bash
curl -fsSL https://raw.githubusercontent.com/hnasheralneam/chaski/main/install.sh | CHASKI_MODE=container CHASKI_PORT=8090 sh
```

`CHASKI_MODE` is `container` or `direct`, `CHASKI_LAN=yes` lets other machines connect, `CHASKI_DESKTOP=yes` adds [a desktop](#a-desktop-for-the-agent), `CHASKI_DATABASE_URL` is your own PostgreSQL, `CHASKI_START=yes` starts a direct installation, `CHASKI_DIR` is the folder (default: `~/chaski`), `CHASKI_INSTALL_DIR` is where a direct installation puts the program (default: `/usr/local/bin`), and `CHASKI_VERSION` is a release (default: `latest`).

### Settings in `.env`

- `AUTH_TOKEN`: Protects the web UI and API. The script makes one up. If you set Chaski up another way, set it before you listen on more than this machine, as with `CHASKI_LISTEN_ADDR=0.0.0.0:8085`.
- `LITELLM_BASE_URL`, `LITELLM_MODEL`, `LITELLM_API_KEY`: Optional; an OpenAI-compatible gateway and a model on it, instead of choosing one in the browser.
- `DATABASE_URL`: PostgreSQL address; in a container it is already set. The default in a new data folder matches `docker-compose.yml` in this repository.
- `DISCORD_BOT_TOKEN` and `DISCORD_CHANNEL_ID`: Optional; the Discord thread bridge.
- `SEARXNG_URL`, `FIRECRAWL_URL`, `FIRECRAWL_API_KEY`: Optional; the `web_search` and `web_read` tools.

The container reads the last two groups from `.env` in its data volume, which you can edit with `docker compose exec chaski vi /data/.env`; then run `docker compose restart chaski`.

[Pi](https://www.npmjs.com/package/@earendil-works/pi-coding-agent) is Chaski's built-in coding agent, and Chaski does not start without it. The script and the container image include it. The `browser` tool is optional outside the container: `npm install -g agent-browser && agent-browser install`.

### From source

Requires Go 1.27+ and Node.js:

```bash
cd web && npm ci && npm run build && cd ..
go build -o chaski ./cmd/chaski
docker compose up -d   # PostgreSQL
./chaski
```

`docker compose --profile app up -d` in this repository runs Chaski itself in a container too. `python3 test/install_test.py <image>` tests `install.sh`. The desktop's image is built from `desktop/`, and the page of its plugin with `npm ci && npm run build` in `desktop/viewer`.

### A desktop for the agent

Chaski can have a full Linux desktop (XFCE on Debian, with Firefox) in a container of its own. The agent sees the screen, clicks, types, and runs programs there; you watch on the **Desktop** page, or press **Take control**, which makes the agent wait. It needs Docker.

The install script asks whether you want it, and `CHASKI_DESKTOP=yes` adds it to an existing installation. It is downloaded in the background while you set up Chaski; `desktop.log` in the installation's folder shows how that goes. Then approve the addresses of the Desktop plugin on the **Tools** page. By default each click waits for your approval; tick the box there to let the agent work on its own.

- The desktop cannot reach the database or Chaski's data. The two share one folder: `/projects`, or `projects/` in the folder of a direct installation. The desktop does reach the internet and your network, and the agent can become root inside it.
- Files in the desktop's home folder, such as Firefox logins, are kept. Programs the agent installs are gone after an upgrade.
- Your browser connects to the desktop itself, on port 6080. If you open Chaski under another name or over HTTPS, set `DESKTOP_VIEW_URL` to an address that works there, such as `wss://desktop.example.com`; it needs WebSocket support in your proxy.
- All sessions use the same desktop, so let one work on it at a time. There is no sound.
- To remove it, take `desktop` out of `COMPOSE_PROFILES` in `.env` and run `docker compose rm -sf desktop` there.

### Upgrades

Run the install command again. It finds the installation in `~/chaski` (or `CHASKI_DIR`, or `data/` in the current folder), and keeps `.env` and all data.

A new version updates the prompt and tool files you have not changed and adds new ones. Files you edited or deleted stay that way.

## Using the Web UI

- **Chat (`#/chat/<id>`)**: Start a session by sending a message. Choose the project folder, model, thinking effort, and approval mode in the composer, and use **Queue**, **Interrupt**, or **Stop** while the agent is busy. Type `/btw` and a question to ask something on the side: it does not interrupt the agent and is not saved. Type `/goal` and what to achieve to let Chaski go on by itself, up to 50 rounds at a time; the goal shows above the composer, `/goal pause`, `/goal resume`, and `/goal clear` control it, and Stop pauses it. When a run stops early, **Continue** picks it up after its last finished step, with the same model or another one; **Start over** discards its steps and sends the message again.
- **Tasks (`#/tasks`)**: See what is scheduled, run it now, pause it, and open past runs.
- **Wiki (`#/wiki`)**: Browse and edit markdown pages stored in `workspace/wiki/`, with automatic Git commits and a diff history drawer.
- **Tools (`#/tools`)**: Edit `system_prompt.md` and tool schemas (`tools/*.json`). Open sessions keep a frozen header for KV-cache stability and prompt you to reload when tools change. Add MCP servers here, or in `mcp.json`.
- **Usage (`#/usage`)**: Tokens, cache rate, and speed per day and model.
- **Settings (`#/settings`)**: Choose a light, dark, or system theme, its colors (your own, or the system's accent color where the browser shares it), and a Bing or NASA picture for the start page, all for this browser, and change model aliases, the fallback models that take over when one fails, session naming, step limits and whether to go on past them while a plan is unfinished, visible thinking, memory, notifications and the approval sound, approval rules, compaction, and web search addresses. Changes apply right away and are saved to `config.yaml`. Secrets and server settings are shown read-only, and recent server problems are listed at the end; the full log is in `data/logs/`. You can also ask for a change in a chat; the agent asks for approval before it applies.

## Data Directory Layout

```text
data/
├── .env              # Local secrets
├── .defaults.json    # Which prompt and tool files are still the shipped ones
├── config.yaml       # Server, database, model, search, and Discord settings
├── mcp.json          # MCP servers (optional)
├── system_prompt.md  # Static system prompt
├── tools/            # JSON tool schemas
├── plugins/          # One folder per plugin (optional)
└── workspace/        # Agent working directory
    └── wiki/         # Git-tracked wiki pages
```

## Tests

Database tests are skipped unless `TEST_DATABASE_URL` points at a Postgres server where they may create and drop databases:

```bash
TEST_DATABASE_URL='postgres://chaski:chaski@localhost:5432/postgres?sslmode=disable' go test ./...
```

For the web helpers, run `cd web && npm test` (Node.js 22.18 or newer).

To score your models on 22 small real tasks (this calls your gateway):

```bash
TEST_DATABASE_URL='...' go run ./cmd/chaski-eval -home data -models main,fast
```

For technical design details, see [ARCHITECTURE.md](ARCHITECTURE.md).

## Releases

Pushing a tag such as `v0.1.0` runs the tests, then publishes binaries for Linux and macOS and the container image. The installer uses the latest release; every push to `main` updates only the image tagged `main`.

### Update notices and automatic patches

Settings → Updates shows the installed build, the last successful check, and a link to the newer build. Everyone with access sees the notice on a personal installation. On managed instances only signed-in Enterprise admins can see it. Dismissing the notice in a browser hides that build until a new one appears.

The installer remembers these choices in `.env` (direct installs use `data/.env`). Set them when running the installer again to change policy.

- `CHASKI_CHANNEL=release` follows stable versioned releases by default. `CHASKI_VERSION=v1.2.3` pins a release across installer runs. Set `CHASKI_VERSION=latest` to unpin.
- `CHASKI_CHANNEL=git` follows the main branch. Compose pulls the main image. Direct installs build main from a fresh clone and need Git, Go and Node.js with npm as in the source build instructions. Run the installer again for each Git upgrade. For a manual source build, embed the revision with `go build -ldflags "-X main.version=$(git rev-parse HEAD)" -o chaski ./cmd/chaski`.
- `CHASKI_UPDATE_CHECKS=yes` checks the public GitHub API at startup and daily. Git checks include the installed commit SHA. Set it to `no` to disable checks and automatic patches.
- `CHASKI_AUTO_PATCH=yes` opts into daily patch installations on Linux with user systemd, curl and flock. The default is `no`. This works for managed and unmanaged instances installed with the official installer. The timer selects the highest stable patch on the installed major and minor line, even when a newer minor is available. Git builds and pinned releases require manual deployment.

For example, to opt in on an existing installation, run the following from the source checkout with the same user and installation folder:

```sh
CHASKI_CHANNEL=release CHASKI_VERSION=latest CHASKI_AUTO_PATCH=yes sh install.sh
```

The host needs an active systemd user manager and access to Docker for Compose. For direct installs, stop the foreground process first. The installer creates a user service and uses `$CHASKI_DIR/bin/chaski` unless you set a writable `CHASKI_INSTALL_DIR`. Use a separate binary directory per automatic installation. The user timer runs between 04:00 and 04:45 local time and catches up after downtime. Use `systemctl --user list-timers 'chaski-*-patch.timer'` to find the unit, and `journalctl --user -u <unit>-patch.service` to inspect its logs. Rerun the installer with `CHASKI_AUTO_PATCH=no` to disable the timer.

A patch restarts Chaski and may interrupt sessions. The updater checks the binary checksum or pins the downloaded container digest, then checks the local auth status endpoint. If startup fails it tries to restore the previous build. Patch releases must keep the database readable by the previous patch. Settings shows the last installation or failure.


## License

[Business Source License 1.1](LICENSE). You may use Chaski, also in production, but not to offer a competing paid product. Each version becomes available under MPL 2.0 four years after it is published. This is source-available, not open source.

## Groups Relay Server

Chaski's **Groups** (`#/groups`) tab connects to self-hosted group chat relay servers. The relay server (`chaski-relay`) lives in a separate repository: [hnasheralneam/chaski-relay](https://github.com/hnasheralneam/chaski-relay).
