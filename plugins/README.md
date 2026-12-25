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
    ├── plugin.json      # Required: name, description, icon, nav, ui, env
    ├── tools/*.json     # Optional: exec or http tool specs (ui_only: true for UI-only actions)
    ├── ui/index.html    # Optional: sandboxed plugin UI page
    ├── skill.md         # Optional: instructions surfaced to the agent on demand
    └── approvals.yaml   # Optional: stricter approval rules
```

Executable permissions on helper scripts (e.g. `tools/bin/*.sh`) are preserved when installed. Updating an already-installed plugin preserves its local `state/` directory and enabled/disabled state.

## Overriding the source

By default, Chaski fetches `plugins/` from `hnasheralneam/chaski` on `main`. For testing or forks, override with:

- `CHASKI_PLUGINS_REPO` (default: `hnasheralneam/chaski`)
- `CHASKI_PLUGINS_REF` (default: `main`)
- `CHASKI_PLUGINS_PATH` (default: `plugins`)
