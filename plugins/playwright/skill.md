# Playwright

Connects Chaski to a `@playwright/mcp` server over HTTP for rich browser automation (exposed as `mcp__playwright__*`).

## Setup

Start `@playwright/mcp` in HTTP mode and point `PLAYWRIGHT_MCP_URL` to it (then approve the address on the **Tools** page):

```bash
npx @playwright/mcp@latest --host 127.0.0.1 --port 8931
```

Set `PLAYWRIGHT_MCP_URL=http://127.0.0.1:8931/mcp`.

## Usage

- Prefer the builtin `browser` tool for quick, single-page checks when Playwright is not needed. Use Playwright (`mcp__playwright__*`) when you need tabs, dialogs, file uploads, drag and drop, network/console inspection, or richer accessibility snapshots.
- Work from the latest accessibility snapshot references before clicking, typing, or selecting elements.
- If the Playwright MCP server is unreachable, let the user know that `PLAYWRIGHT_MCP_URL` needs a running `@playwright/mcp` server.
