# Official Chaski Plugins

This directory holds official plugins for Chaski. Users can browse and install any plugin placed here from the **Tools** page (**Official plugins**) or from the CLI:

```bash
chaski plugin list
chaski plugin install <plugin-id>
chaski plugin remove <plugin-id>
```

## Layout

Each subdirectory whose name matches `^[a-z0-9][a-z0-9-]{0,30}$` and contains a `plugin.json` is automatically discovered by Chaski's official plugin catalog:

```text
plugins/
└── <plugin-id>/
    ├── plugin.json      # Required: name, description, icon, nav, ui, env, mcp, network
    ├── tools/*.json     # Optional: exec or http tool specs (ui_only: true for UI-only actions)
    ├── ui/index.html    # Optional: sandboxed plugin UI page
    ├── skill.md         # Optional: instructions surfaced to the agent on demand
    └── approvals.yaml   # Optional: stricter approval rules
```

Executable permissions on helper scripts (e.g. `tools/bin/*.sh`) are preserved when installed. Updating an already-installed plugin preserves its local `state/` directory and enabled/disabled state.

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

## Overriding the source

By default, Chaski fetches `plugins/` from `hnasheralneam/chaski` on `main`. For testing or forks, override with:

- `CHASKI_PLUGINS_REPO` (default: `hnasheralneam/chaski`)
- `CHASKI_PLUGINS_REF` (default: `main`)
- `CHASKI_PLUGINS_PATH` (default: `plugins`)
