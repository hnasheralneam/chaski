/** The data folder: label, what the file is for, and an example of what is in it. A string starts a folder. */
const FILES = [
  ['config.yaml', 'Models, fallbacks, approval rules, and the rest of the settings. The Settings page edits this same file, and changes apply right away.', `litellm:
  base_url: "http://localhost:4000"
  default_alias: "main"
  # Tried in order when a model is busy or failing.
  fallbacks: [fast]

# Your own list replaces the built-in rules.
approvals:
  - action: ask
    tool: execute
    pattern: '\\bterraform\\s+apply\\b'
    reason: "Changes real servers"`],
  ['system_prompt.md', 'The whole system prompt, short enough to read in two minutes. Edit it, and new sessions start with your version.', `You are Chaski, a concise, autonomous software and
systems assistant working in the user's workspace.

Work:
- Act with tools to inspect, change, and verify;
  do not guess. Report only what you observed, and
  say so when something failed.
- Finish the whole request.`],
  ['mcp.json', 'Connect any Model Context Protocol server. This is the format other apps use, so you can paste what you have.', `{
  "mcpServers": {
    "playwright": {
      "command": "npx",
      "args": ["-y", "@playwright/mcp"]
    }
  }
}`],
  'tools/',
  ['live_version.json', 'A tool is a description and a command. Any script that prints text will do, in any language.', `{
  "name": "live_version",
  "description": "Show what is live in production.",
  "parameters": { "type": "object", "properties": {} },
  "handler": "exec",
  "command": ["./bin/live_version"],
  "timeout_sec": 20
}`],
  'plugins/weather/',
  ['plugin.json', 'A plugin is a folder with tools, instructions, approval rules and a page of its own in the sidebar. Ask Chaski to write one.', `{
  "name": "Weather",
  "description": "Forecasts for the places I care about.",
  "icon": "cloud",
  "nav": "Weather",
  "ui": "ui/index.html",
  "env": ["WEATHER_KEY"]
}`],
  'workspace/wiki/',
  ['user.md', 'What it remembers, as pages you can read and correct. Every change is a Git commit, so nothing is lost.', `# User

- Prefers small commits with plain messages.
- Deploys on Tuesdays, never on Fridays.
- The staging server is called "llama".`],
];

const escape = (s) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;');
const paint = (name, text) => (name.endsWith('.md') ? escape(text).replace(/^(#.*|\w+:)$/gm, '<span class="k">$1</span>')
  : escape(text).replace(/("(?:\\.|[^"])*"|'[^']*')(\s*:)?|^(\s*#.*)$|^([\s-]*[a-z_]+)(?=:)/gm, (all, str, colon, note, key) =>
    note ? `<span class="c">${note}</span>` : key ? `<span class="k">${key}</span>` : `<span class="${colon ? 'k' : 's'}">${str}</span>${colon ?? ''}`));

export function files(root) {
  const tree = root.querySelector('.tree'), pane = root.querySelector('.pane');
  const tabs = [];
  const open = (tab, focus) => {
    tabs.forEach((t) => { t.button.setAttribute('aria-selected', t === tab); t.button.tabIndex = t === tab ? 0 : -1; });
    const [name, about, text] = tab.file;
    pane.setAttribute('aria-labelledby', tab.button.id);
    pane.querySelector('p').textContent = about;
    pane.querySelector('code').innerHTML = paint(name, text);
    if (focus) tab.button.focus();
  };
  for (const file of FILES) {
    if (typeof file === 'string') {
      tree.append(Object.assign(document.createElement('span'), { textContent: file, role: 'presentation' }));
      continue;
    }
    const button = Object.assign(document.createElement('button'), { type: 'button', id: `file-${tabs.length}`, textContent: file[0] });
    button.setAttribute('role', 'tab'); button.setAttribute('aria-controls', 'pane');
    const tab = { button, file };
    button.addEventListener('click', () => open(tab));
    tabs.push(tab); tree.append(button);
  }
  tree.addEventListener('keydown', (e) => {
    const move = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[e.key];
    if (!move) return;
    e.preventDefault();
    const i = tabs.findIndex((t) => t.button === document.activeElement);
    open(tabs[(i + move + tabs.length) % tabs.length], true);
  });
  open(tabs[0]);
}
