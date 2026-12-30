// Curated design systems for .deck.html presentations.
// Every preset is self-contained (zero external CDN or font fetches) and ships
// semantic CSS custom properties plus clean layout utilities on a 1920x1080 stage.

export const THEME_NAMES = ['editorial', 'dark-tech', 'swiss', 'boardroom', 'academic', 'custom'];

export const BASE_DECK_CSS = `
*, *::before, *::after { box-sizing: border-box; }
html, body {
  margin: 0;
  padding: 0;
  width: 100%;
  height: 100%;
  overflow: hidden;
  background: var(--stage-bg, #0d0f12);
  color: var(--fg);
  font-family: var(--font-body);
  -webkit-font-smoothing: antialiased;
  text-rendering: optimizeLegibility;
}
.deck-root {
  position: relative;
  width: 100%;
  height: 100%;
  display: grid;
  place-items: center;
  overflow: hidden;
}
.deck-stage {
  position: relative;
  width: 1920px;
  height: 1080px;
  transform-origin: center center;
  overflow: hidden;
}
section.slide {
  position: absolute;
  inset: 0;
  width: 1920px;
  height: 1080px;
  padding: 84px 104px;
  display: flex;
  flex-direction: column;
  gap: 32px;
  background: var(--bg);
  color: var(--fg);
  overflow: hidden;
  opacity: 0;
  pointer-events: none;
  visibility: hidden;
  transition: opacity 280ms cubic-bezier(.22,1,.36,1), transform 360ms cubic-bezier(.22,1,.36,1);
  transform: translate3d(24px, 0, 0);
}
section.slide.active {
  opacity: 1;
  pointer-events: auto;
  visibility: visible;
  transform: translate3d(0, 0, 0);
  z-index: 2;
}
section.slide.leaving {
  opacity: 0;
  visibility: visible;
  transform: translate3d(-24px, 0, 0);
  z-index: 1;
}
section.slide[data-transition="fade"],
section.slide[data-transition="none"] {
  transform: none;
}
section.slide[data-transition="none"] {
  transition: none;
}
section.slide.hero {
  justify-content: center;
  padding: 110px 128px;
}
section.slide.section-break {
  justify-content: center;
  background: var(--accent);
  color: var(--on-accent);
}
section.slide.section-break .eyebrow,
section.slide.section-break .subtitle,
section.slide.section-break p {
  color: color-mix(in srgb, var(--on-accent) 82%, transparent);
}
section.slide.flush {
  padding: 0;
}
section.slide.center {
  align-items: center;
  justify-content: center;
  text-align: center;
}

/* Typography */
h1, h2, h3, h4, p, ul, ol, blockquote, figure, pre { margin: 0; }
h1, h2, h3 {
  font-family: var(--font-display);
  letter-spacing: var(--display-track, -0.03em);
  line-height: 1.06;
}
h1 { font-size: 92px; font-weight: 700; }
h2 { font-size: 58px; font-weight: 680; line-height: 1.1; }
h3 { font-size: 30px; font-weight: 650; line-height: 1.22; letter-spacing: -0.015em; }
h4 { font-size: 22px; font-weight: 650; line-height: 1.28; }
p, li {
  font-size: 26px;
  line-height: 1.48;
  color: var(--fg);
}
ul, ol { padding-left: 1.2em; display: flex; flex-direction: column; gap: 14px; }
li::marker { color: var(--accent); font-weight: 700; }
small, .caption { font-size: 18px; line-height: 1.4; color: var(--muted); }
.mono { font-family: var(--font-mono); font-variant-numeric: tabular-nums; }
.muted { color: var(--muted); }
.accent { color: var(--accent); }
.accent-2 { color: var(--accent-2); }
.lead { font-size: 32px; line-height: 1.42; color: var(--muted); max-width: 1180px; }
.subtitle { font-size: 34px; line-height: 1.38; color: var(--muted); max-width: 1200px; }
.eyebrow {
  font-family: var(--font-mono);
  font-size: 18px;
  font-weight: 600;
  letter-spacing: 0.12em;
  text-transform: uppercase;
  color: var(--accent);
}
.slide-head {
  display: flex;
  flex-direction: column;
  gap: 12px;
  flex-shrink: 0;
}
.slide-body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 28px;
}
.slide-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 17px;
  color: var(--muted);
  border-top: 1px solid var(--border);
  padding-top: 18px;
  margin-top: auto;
  flex-shrink: 0;
}

/* Layout primitives */
.row { display: flex; gap: 32px; align-items: stretch; }
.row.center { align-items: center; }
.col { display: flex; flex-direction: column; gap: 20px; flex: 1; min-width: 0; }
.grid-2 { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 32px; }
.grid-3 { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 28px; }
.grid-4 { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 24px; }
.split { display: grid; grid-template-columns: 1.05fr 0.95fr; gap: 56px; align-items: center; flex: 1; min-height: 0; }
.split-wide { display: grid; grid-template-columns: 1.35fr 0.65fr; gap: 48px; align-items: stretch; flex: 1; min-height: 0; }
.fill { flex: 1; min-height: 0; }
.grow { flex: 1; }
.mt-auto { margin-top: auto; }

/* Surfaces & Components */
.card {
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  padding: 34px 36px;
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
}
.card.soft { background: var(--surface-2); border-color: transparent; }
.card.accent-border { border-top: 5px solid var(--accent); }
.card.highlight {
  background: var(--accent);
  color: var(--on-accent);
  border-color: transparent;
}
.card.highlight p, .card.highlight li, .card.highlight .muted {
  color: color-mix(in srgb, var(--on-accent) 85%, transparent);
}
.kpi-row {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
  gap: 24px;
}
.kpi {
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  padding: 30px 32px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.kpi-value {
  font-family: var(--font-display);
  font-size: 72px;
  font-weight: 720;
  line-height: 1;
  letter-spacing: -0.035em;
  font-variant-numeric: tabular-nums;
  color: var(--accent);
}
.kpi-label {
  font-size: 20px;
  font-weight: 600;
  color: var(--fg);
}
.kpi-delta {
  font-family: var(--font-mono);
  font-size: 18px;
  color: var(--accent-2);
}
.badge {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  width: fit-content;
  padding: 8px 18px;
  border-radius: 999px;
  font-family: var(--font-mono);
  font-size: 17px;
  font-weight: 600;
  letter-spacing: 0.04em;
  background: color-mix(in srgb, var(--accent) 14%, transparent);
  color: var(--accent);
  border: 1px solid color-mix(in srgb, var(--accent) 28%, transparent);
}
.divider { width: 100%; height: 1px; background: var(--border); }
.divider.accent-bar { width: 96px; height: 6px; border-radius: 99px; background: var(--accent); }
.callout {
  padding: 26px 32px;
  border-left: 6px solid var(--accent);
  background: var(--surface);
  border-radius: 0 var(--radius) var(--radius) 0;
  font-size: 25px;
  line-height: 1.44;
}
blockquote.quote {
  font-family: var(--font-display);
  font-size: 52px;
  line-height: 1.22;
  letter-spacing: -0.02em;
  font-weight: 500;
  max-width: 1420px;
}
.quote-cite {
  margin-top: 28px;
  font-size: 24px;
  color: var(--muted);
  font-weight: 500;
}
.timeline {
  display: grid;
  grid-auto-flow: column;
  grid-auto-columns: minmax(0, 1fr);
  gap: 28px;
  position: relative;
  padding-top: 28px;
}
.timeline::before {
  content: "";
  position: absolute;
  top: 44px;
  left: 0;
  right: 0;
  height: 3px;
  background: var(--border);
}
.timeline-step {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding-top: 40px;
}
.timeline-step::before {
  content: "";
  position: absolute;
  top: 6px;
  left: 0;
  width: 24px;
  height: 24px;
  border-radius: 50%;
  background: var(--accent);
  box-shadow: 0 0 0 8px var(--bg);
}
.timeline-when {
  font-family: var(--font-mono);
  font-size: 18px;
  font-weight: 700;
  color: var(--accent);
  text-transform: uppercase;
  letter-spacing: 0.08em;
}

/* Tables */
table.deck-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 22px;
  background: var(--surface);
  border-radius: var(--radius);
  overflow: hidden;
  border: 1px solid var(--border);
}
table.deck-table th {
  text-align: left;
  padding: 20px 24px;
  background: var(--surface-2);
  font-weight: 700;
  font-size: 19px;
  letter-spacing: 0.03em;
  text-transform: uppercase;
  color: var(--muted);
  border-bottom: 1px solid var(--border);
}
table.deck-table td {
  padding: 20px 24px;
  border-bottom: 1px solid var(--border);
  vertical-align: top;
}
table.deck-table tr:last-child td { border-bottom: 0; }
table.deck-table tbody tr:nth-child(even) td {
  background: color-mix(in srgb, var(--surface-2) 45%, transparent);
}
table.deck-table td.num, table.deck-table th.num {
  text-align: right;
  font-variant-numeric: tabular-nums;
}

/* Code & Media */
pre.code {
  background: var(--code-bg, #11151d);
  color: var(--code-fg, #e6edf3);
  border-radius: var(--radius);
  padding: 28px 32px;
  font-family: var(--font-mono);
  font-size: 20px;
  line-height: 1.58;
  overflow: hidden;
  white-space: pre-wrap;
  border: 1px solid var(--border);
}
img.cover {
  width: 100%;
  height: 100%;
  object-fit: cover;
  border-radius: var(--radius);
  display: block;
}
img.contain {
  max-width: 100%;
  max-height: 100%;
  object-fit: contain;
  border-radius: var(--radius);
  display: block;
}
.svg-wrap {
  width: 100%;
  height: 100%;
  display: grid;
  place-items: center;
}
.svg-wrap svg {
  max-width: 100%;
  max-height: 100%;
}

/* Standalone controls (hidden when embedded in Chaski viewer) */
.standalone-hud {
  position: fixed;
  right: 20px;
  bottom: 16px;
  z-index: 20;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 6px 12px;
  border-radius: 999px;
  background: rgba(16, 18, 24, 0.72);
  color: #f4f6f8;
  font: 600 13px/1 system-ui, sans-serif;
  backdrop-filter: blur(8px);
  opacity: 0.25;
  transition: opacity 160ms ease;
}
.standalone-hud:hover { opacity: 1; }
.standalone-hud button {
  border: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  padding: 4px 8px;
  border-radius: 999px;
  cursor: pointer;
}
.standalone-hud button:hover { background: rgba(255,255,255,0.16); }
html.chaski-embedded .standalone-hud { display: none !important; }

/* Print / PDF export */
@page {
  size: 1920px 1080px;
  margin: 0;
}
@media print {
  html, body {
    width: 1920px !important;
    height: auto !important;
    overflow: visible !important;
    background: var(--bg) !important;
    -webkit-print-color-adjust: exact;
    print-color-adjust: exact;
  }
  .deck-root { display: block !important; width: 1920px !important; height: auto !important; overflow: visible !important; }
  .deck-stage { width: 1920px !important; height: auto !important; transform: none !important; overflow: visible !important; }
  section.slide {
    position: relative !important;
    inset: auto !important;
    opacity: 1 !important;
    visibility: visible !important;
    pointer-events: auto !important;
    transform: none !important;
    transition: none !important;
    break-after: page;
    page-break-after: always;
    break-inside: avoid;
  }
  section.slide:last-of-type {
    break-after: auto;
    page-break-after: auto;
  }
  .standalone-hud { display: none !important; }
}
`;

const PRESETS = {
  editorial: `
:root {
  --stage-bg: #171412;
  --bg: #FAF6F0;
  --surface: #F2EBE0;
  --surface-2: #E8DEC9;
  --fg: #1F1B18;
  --muted: #62584F;
  --accent: #C04A2B;
  --on-accent: #FFFDF9;
  --accent-2: #2E6B5E;
  --border: #DDD2C1;
  --code-bg: #231F1B;
  --code-fg: #F5EFE6;
  --font-display: "Iowan Old Style", "Palatino Linotype", "Book Antiqua", Georgia, serif;
  --font-body: "Inter", "Segoe UI", system-ui, -apple-system, sans-serif;
  --font-mono: "JetBrains Mono", "Fira Code", ui-monospace, monospace;
  --display-track: -0.025em;
  --radius: 14px;
}
section.slide.hero {
  background: radial-gradient(circle at 88% 14%, rgba(192,74,43,0.12), transparent 46%), var(--bg);
}
`,
  'dark-tech': `
:root {
  --stage-bg: #05070B;
  --bg: #0B0F17;
  --surface: #121826;
  --surface-2: #1A2235;
  --fg: #F1F5F9;
  --muted: #94A3B8;
  --accent: #38BDF8;
  --on-accent: #04101B;
  --accent-2: #34D399;
  --border: rgba(148,163,184,0.18);
  --code-bg: #070A10;
  --code-fg: #E2E8F0;
  --font-display: "Inter", "Segoe UI", system-ui, -apple-system, sans-serif;
  --font-body: "Inter", "Segoe UI", system-ui, -apple-system, sans-serif;
  --font-mono: "JetBrains Mono", "Fira Code", ui-monospace, monospace;
  --display-track: -0.038em;
  --radius: 18px;
}
section.slide {
  background-image:
    radial-gradient(circle at 92% 8%, rgba(56,189,248,0.11), transparent 38%),
    radial-gradient(circle at 8% 95%, rgba(52,211,153,0.08), transparent 40%);
}
section.slide.hero::before {
  content: "";
  position: absolute;
  inset: 0;
  background-image:
    linear-gradient(rgba(148,163,184,0.05) 1px, transparent 1px),
    linear-gradient(90deg, rgba(148,163,184,0.05) 1px, transparent 1px);
  background-size: 64px 64px;
  pointer-events: none;
}
`,
  swiss: `
:root {
  --stage-bg: #111111;
  --bg: #FFFFFF;
  --surface: #F4F4F5;
  --surface-2: #E4E4E7;
  --fg: #09090B;
  --muted: #52525B;
  --accent: #E11D48;
  --on-accent: #FFFFFF;
  --accent-2: #111827;
  --border: #D4D4D8;
  --code-bg: #09090B;
  --code-fg: #FAFAFA;
  --font-display: "Helvetica Neue", "Arial", "Inter", system-ui, sans-serif;
  --font-body: "Helvetica Neue", "Arial", "Inter", system-ui, sans-serif;
  --font-mono: "JetBrains Mono", "SFMono-Regular", ui-monospace, monospace;
  --display-track: -0.04em;
  --radius: 4px;
}
section.slide.hero {
  border-left: 22px solid var(--accent);
}
`,
  boardroom: `
:root {
  --stage-bg: #0B1220;
  --bg: #F8FAFC;
  --surface: #FFFFFF;
  --surface-2: #E9EFF7;
  --fg: #0F172A;
  --muted: #475569;
  --accent: #1D4ED8;
  --on-accent: #FFFFFF;
  --accent-2: #0F766E;
  --border: #CBD5E1;
  --code-bg: #0F172A;
  --code-fg: #F1F5F9;
  --font-display: "Inter", "Segoe UI", system-ui, -apple-system, sans-serif;
  --font-body: "Inter", "Segoe UI", system-ui, -apple-system, sans-serif;
  --font-mono: "JetBrains Mono", "Fira Code", ui-monospace, monospace;
  --display-track: -0.03em;
  --radius: 12px;
}
section.slide.hero {
  background: linear-gradient(135deg, #0F172A 0%, #1E3A8A 100%);
  color: #F8FAFC;
}
section.slide.hero .subtitle,
section.slide.hero .lead,
section.slide.hero p { color: rgba(248,250,252,0.82); }
section.slide.hero .eyebrow { color: #93C5FD; }
section.slide.hero .divider.accent-bar { background: #60A5FA; }
`,
  academic: `
:root {
  --stage-bg: #1D2129;
  --bg: #FDFDFC;
  --surface: #F3F4F6;
  --surface-2: #E5E7EB;
  --fg: #111827;
  --muted: #4B5563;
  --accent: #1E4D3B;
  --on-accent: #F9FAFB;
  --accent-2: #92400E;
  --border: #D1D5DB;
  --code-bg: #111827;
  --code-fg: #F3F4F6;
  --font-display: "Georgia", "Cambria", "Times New Roman", serif;
  --font-body: "Inter", "Segoe UI", system-ui, -apple-system, sans-serif;
  --font-mono: "JetBrains Mono", ui-monospace, monospace;
  --display-track: -0.02em;
  --radius: 10px;
}
`,
  custom: `
:root {
  --stage-bg: #0D0F12;
  --bg: #FFFFFF;
  --surface: #F4F5F7;
  --surface-2: #E6E8EE;
  --fg: #111827;
  --muted: #6B7280;
  --accent: #2563EB;
  --on-accent: #FFFFFF;
  --accent-2: #059669;
  --border: #D1D5DB;
  --code-bg: #111827;
  --code-fg: #F9FAFB;
  --font-display: system-ui, -apple-system, sans-serif;
  --font-body: system-ui, -apple-system, sans-serif;
  --font-mono: ui-monospace, SFMono-Regular, monospace;
  --display-track: -0.03em;
  --radius: 14px;
}
`,
};

export function themeCss(theme = 'dark-tech') {
  const key = PRESETS[theme] ? theme : 'dark-tech';
  return `${PRESETS[key].trim()}\n${BASE_DECK_CSS.trim()}`;
}

export function normalizeTheme(theme) {
  if (!theme) return 'dark-tech';
  const key = String(theme).toLowerCase().trim();
  if (!PRESETS[key]) throw new Error(`unknown theme "${theme}"; choose one of ${THEME_NAMES.join(', ')}`);
  return key;
}
