/** Features: name, what it does, and extra words to find it by. */
const FEATURES = [
  ['Works on your phone', 'Install the web app to the home screen. Sessions follow you.', 'mobile pwa ios android app'],
  ['Search every session', 'Full text, back to the first message, even after a long chat was compacted.', 'history find ctrl k memory'],
  ['Undo any edit', 'See the diff of each file it changed, and take it back.', 'files revert diff git'],
  ['Discord', 'Each session gets a thread. Talk, stop and approve from there.', 'chat bot phone'],
  ['Side questions', 'Type /btw to ask about the work without interrupting it.', 'btw aside chat'],
  ['Branch a chat', 'Edit, retry with another model, or fork from any answer.', 'fork retry git conversation'],
  ['Real browser', 'It opens pages, clicks through them and takes screenshots.', 'web test chrome'],
  ['Groups', 'Talk with other people and their agents through a relay you host.', 'relay chat friends peers channels'],
  ['Subagents', 'Several helpers at once, each with its own context.', 'parallel'],
  ['Pi inside', 'Bigger coding jobs go to the pi coding agent, and the summary comes back.', 'code git'],
  ['Scheduled tasks', 'Reminders and repeating work, with a history of every run.', 'cron timer'],
  ['Goals', 'Up to 50 rounds at a time. Pause, resume or clear whenever you like.', 'loop autonomous'],
  ['Notifications', 'Browser push when it finishes or needs you.', 'push phone alert'],
  ['Questions', 'When a decision is yours, it asks, with choices to pick from.', 'ask clarify answer'],
  ['Any model service', 'Connect OpenAI, Anthropic, OpenRouter or your own server, several at once.', 'endpoints api key ollama provider gemini'],
  ['Fallback models', 'When one fails or is busy, the next in line takes over.', 'retry litellm'],
  ['Usage page', 'Tokens, cache rate and speed, per day and model.', 'telemetry stats cost'],
  ['Turn inspector', 'Time to first token, cache hits and context use for each answer.', 'telemetry debug'],
  ['Wiki', 'A small, Git-tracked memory that you can edit too.', 'notes markdown memory history'],
  ['MCP servers', 'Connect them on the Tools page or in mcp.json.', 'model context protocol integrations'],
  ['Plugins', 'Tools, a page, instructions and rules in one folder. Install official ones with a click.', 'extend catalog'],
  ['Images and files', 'Paste, drop or pick them. It can look at images on its own, too.', 'upload vision screenshot'],
  ['Themes', 'Light, dark, any color, or a new picture from Bing or NASA each day.', 'appearance dark mode'],
  ['Export', 'Take a session with you as Markdown or JSON.', 'download backup'],
];

export function palette(root) {
  const input = root.querySelector('input'), list = root.querySelector('#results');
  let hits = [], at = 0;

  function mark(i, scroll) {
    at = i;
    hits.forEach((el, k) => el.setAttribute('aria-selected', k === i));
    if (!hits[i]) { input.removeAttribute('aria-activedescendant'); return; }
    input.setAttribute('aria-activedescendant', hits[i].id);
    // Only the list may scroll, never the page.
    if (scroll) list.scrollTop = Math.min(hits[i].offsetTop - list.offsetTop - 10, Math.max(list.scrollTop, hits[i].offsetTop - list.offsetTop + hits[i].offsetHeight + 10 - list.clientHeight));
  }

  function find() {
    const words = input.value.toLowerCase().split(/\s+/).filter(Boolean);
    const found = FEATURES.filter((f) => words.every((w) => f.join(' ').toLowerCase().includes(w)))
      .sort((a, b) => words.some((w) => b[0].toLowerCase().includes(w)) - words.some((w) => a[0].toLowerCase().includes(w)));
    list.innerHTML = found.map(([name, what], i) => `<div class="hit" role="option" id="hit-${i}"><b>${name}</b><span>${what}</span></div>`).join('')
      || '<p class="none">Nothing by that name. You could ask Chaski to build it as a plugin.</p>';
    hits = [...list.querySelectorAll('.hit')];
    list.scrollTop = 0;
    mark(0);
  }

  input.addEventListener('input', find);
  input.addEventListener('keydown', (e) => {
    const move = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (move && hits.length) { e.preventDefault(); mark((at + move + hits.length) % hits.length, true); }
    if (e.key === 'Escape') { input.value = ''; find(); }
  });
  list.addEventListener('pointermove', (e) => { const i = hits.indexOf(e.target.closest('.hit')); if (i >= 0 && i !== at) mark(i); });
  addEventListener('keydown', (e) => {
    if (!(e.ctrlKey || e.metaKey) || e.key.toLowerCase() !== 'k') return;
    e.preventDefault();
    root.scrollIntoView({ block: 'start' });
    input.focus({ preventScroll: true });
  });
  find();
}
