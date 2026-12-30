# Official Chaski Plugins

This directory holds official plugins for Chaski. Users can browse and install any plugin placed here from the **Tools** page (**Official plugins**) or from the CLI:

```bash
chaski plugin list
chaski plugin install <plugin-id>
chaski plugin update              # everything with a newer version, or name the plugins
chaski plugin remove <plugin-id>
```

## Layout

Each subdirectory whose name matches `^[a-z0-9][a-z0-9-]{0,30}$` and contains a `plugin.json` is automatically discovered by Chaski's official plugin catalog:

```text
plugins/
└── <plugin-id>/
    ├── plugin.json      # Required: name, description, version, icon, nav, ui, opens, panel, env, mcp, network
    ├── tools/*.json     # Optional: exec or http tool specs (ui_only: true for UI-only actions)
    ├── ui/index.html    # Optional: sandboxed plugin UI page
    ├── skill.md         # Optional: instructions surfaced to the agent on demand
    └── approvals.yaml   # Optional: stricter approval rules
```

Executable permissions on helper scripts (e.g. `tools/bin/*.sh`) are preserved when installed. Updating an already-installed plugin preserves its local `state/` directory and enabled/disabled state.

## Versions

Every official plugin has a `version` in `plugin.json`, as `MAJOR.MINOR.PATCH`. Chaski offers an update when the version here is higher than the installed one, so **raise it in every change to a plugin's folder**; otherwise nobody hears about the change. CI checks this with `scripts/check-plugin-versions.py`.

- **Patch**: fixes. **Minor**: new tools or features. **Major**: the user has to do something, such as set a new variable.
- A copy installed before plugins had versions counts as older than any version.

## Asking for access

A plugin can ask for an MCP server, whose tools the agent then gets, and for its page to connect to other addresses:

```json
{
  "name": "Desktop",
  "env": ["DESKTOP_HOST", "DESKTOP_TOKEN"],
  "mcp": {
    "url": "http://${DESKTOP_HOST}:9000/mcp",
    "headers": { "Authorization": "Bearer ${DESKTOP_TOKEN}" }
  },
  "network": ["wss://${DESKTOP_HOST}:6080"]
}
```

- Both are off until the user approves the exact addresses on the **Tools** page. The rest of the plugin works meanwhile. When an address changes, through an update or a variable, it has to be approved again.
- `${NAME}` stands for a variable listed in `env`. Addresses are shown to the user, so variables with secret-like names are only accepted in `headers`.
- `mcp` takes one HTTP server. The agent sees it as `mcp__<plugin-id>`, and rules in `approvals.yaml` can name its tools as `mcp__<plugin-id>__<tool>`. If `mcp.json` already has a server with the plugin's ID as its name, that one stays and the plugin's is off.
- `network` takes up to 10 addresses of the form `scheme://host` or `scheme://host:port`, with `http`, `https`, `ws`, or `wss`. Wildcards, paths, and IPv6 addresses are refused. The page finds the approved ones in `window.chaski.network`. It has no origin of its own, so a server sees `Origin: null` and gets no cookies; sign in with a token from one of the plugin's own actions. A page served over HTTPS can only use `https` and `wss`, except on the same machine.
- `network` is about the page. `exec` and `http` tools run on the server and are not limited by it.

## Looking like the rest of the app

Every page starts with Chaski's Material 3 Expressive styles and fonts: plain `button`, `input`, `select`, `textarea`, and checkbox elements need no CSS of their own, and `button.primary` is the main action. Everything can be overridden. Take colors from these variables, which follow the user's theme:

- Surfaces: `--bg`, `--surface`, `--surface-high`, `--surface-highest`, with `--fg` and `--muted` for text. Set areas apart by surface, not by borders.
- Emphasis: `--action` with `--on-action`, `--primary-container` with `--on-primary-container`, `--secondary-container` (selected) with `--on-secondary-container`, `--error-container` with `--on-error-container`; `--primary`, `--accent`, `--warning`, and `--error` for text and icons.
- Shape and motion: `--shape-cookie` is a CSS mask; `--spring` and `--fade` are transition timings.

## Starting a chat

- `chaski.draft(text)`: opens a new chat with the text in its message, unsent, so the user can add to it or attach files.
- `chaski.openChat(prompt, title)`: opens a new chat and sends the prompt at once. Use it only when nothing is missing.

## Showing files beside a chat

A plugin whose `plugin.json` has `"opens": [".pdf", ".xlsx"]` shows such files with its page. They open from attachments, from links in answers, from **Changed files**, and when the agent changes one. The page then finds:

- `chaski.file`: `{ name, path, version }`, or `null` when the page is open by itself.
- `chaski.readFile()`: a promise of an `ArrayBuffer` with the content.
- `chaski.onFile(fn)`: calls `fn` after the file has changed. Read it again then.
- `chaski.ask(text)`: puts text in the message the user is writing. It is never sent by itself.
- `chaski.call(action, args)`: as always, but only for `ui_only` actions, and `path` is always the open file, whatever the page says. A document that takes over the page can reach nothing else.

A tool that writes a file names the argument with its path: `"writes": "path"`. Chaski then keeps the earlier version, lists the change under **Changed files** with undo, and lets nobody else write to the file meanwhile. For files that are not text, what the tool prints stands in for the diff; begin lines with `-` and `+`. For a page's action it has to be `path`, and the call fails if the file has changed since the page read it.

A tool that brings a file into view names the argument with its path: `"shows": "path"`. The file opens beside the chat if the call succeeds. A file with one of these extensions that a command writes in the workspace opens too, but without undo.

A tool that changes nothing can say `"read_only": true`. It then also works in plan mode, where all other plugin tools are refused.

The `office` plugin is an example. Its sources are in `office/`; run `npm ci && npm run build` there after a change.

## A panel beside a chat

A plugin whose `plugin.json` has `"panel": true` can put its page beside a chat without a file: a video preview with its controls, a color picker, a list of options. The user opens it with a button at the top of the session (several plugins share a menu; on a phone they are in the session's menu). The agent opens it with a tool:

```json
{
  "name": "palette_show",
  "description": "Show color schemes to the user, who can pick one.",
  "handler": "exec",
  "command": ["echo", "The user sees the colors."],
  "read_only": true,
  "panel": true,
  "parameters": { "type": "object", "properties": { "colors": { "type": "array", "items": { "type": "string" } } } }
}
```

The panel opens if the call succeeds, except on a phone, where it would cover the chat. The page then finds:

- `chaski.panel`: `{ session, args, seq }`, or `null` when the page is open by itself. `args` are the arguments of the last call that opened the panel in this chat, and `{}` if the user opened it first.
- `chaski.onPanel(fn)`: calls `fn` with the new `chaski.panel` when a tool opens it again. The page is not loaded anew, so it keeps its state.
- `chaski.onActivity(fn)`: calls `fn` shortly after anything happens in the chat. Files may have changed then.
- `chaski.readFile(path)`: a promise of an `ArrayBuffer` with a file of the chat: one in its folder, one it changed, or an attachment. To play a video, make a `blob:` address of it with `URL.createObjectURL`. The whole file is held in memory.
- `chaski.ask(text)`: puts text in the message the user is writing, such as what they picked. It is never sent by itself.
- `chaski.call(action, args)`: runs in the folder of the chat.

The page is loaded again when the user comes back to the chat, so keep what has to last with one of the plugin's actions, in `$CHASKI_PLUGIN_STATE_DIR`. One plugin can have both `panel` and `opens`; while its page shows a file, `chaski.panel` is `null` and the rules for files apply.

## Overriding the source

By default, Chaski fetches `plugins/` from `hnasheralneam/chaski` on `main`. For testing or forks, override with:

- `CHASKI_PLUGINS_REPO` (default: `hnasheralneam/chaski`)
- `CHASKI_PLUGINS_REF` (default: `main`)
- `CHASKI_PLUGINS_PATH` (default: `plugins`)
