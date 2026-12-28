#!/usr/bin/env node
import crypto from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const SEVERITIES = new Set(['low', 'medium', 'high', 'critical']);
const MAX_EXCERPT = 4000;
const MAX_TEXT = 2000;
const MAX_TITLE = 200;
const MAX_ITEMS = 30;
const WEBHOOK_TIMEOUT_MS = 8000;

const SECRET_PATTERNS = [
  { re: /\b(Bearer|Basic)\s+[A-Za-z0-9._~+/=-]{8,}/gi, repl: '$1 [REDACTED]' },
  { re: /\bsk-[A-Za-z0-9_-]{12,}\b/g, repl: '[REDACTED_KEY]' },
  { re: /\bgh[pousr]_[A-Za-z0-9]{16,}\b/g, repl: '[REDACTED_GH_TOKEN]' },
  { re: /\bgithub_pat_[A-Za-z0-9_]{20,}\b/g, repl: '[REDACTED_GH_TOKEN]' },
  { re: /\bxox[baprs]-[A-Za-z0-9-]{10,}\b/g, repl: '[REDACTED_TOKEN]' },
  { re: /\bAIza[0-9A-Za-z_-]{20,}\b/g, repl: '[REDACTED_KEY]' },
  { re: /\bAKIA[0-9A-Z]{16}\b/g, repl: '[REDACTED_AWS_KEY]' },
  {
    re: /\b((?:[A-Z0-9_]*_)?(?:API_KEY|ACCESS_TOKEN|AUTH_TOKEN|REFRESH_TOKEN|TOKEN|PASSWORD|PASSWD|SECRET|PRIVATE_KEY|CLIENT_SECRET))\s*([=:])\s*("[^"]*"|'[^']*'|[^\r\n,;]+)/gi,
    repl: '$1$2[REDACTED]',
  },
];

function fail(msg) {
  process.stderr.write(`${msg}\n`);
  process.exit(1);
}

function readArgs() {
  try {
    const raw = fs.readFileSync(0, 'utf8').trim();
    if (!raw) return {};
    const parsed = JSON.parse(raw);
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? parsed : {};
  } catch (err) {
    fail(`Invalid JSON arguments: ${err.message}`);
  }
}

function stateDir() {
  const dir = process.env.CHASKI_PLUGIN_STATE_DIR;
  if (!dir) fail('CHASKI_PLUGIN_STATE_DIR is not set.');
  fs.mkdirSync(dir, { recursive: true });
  return dir;
}

function reportsPath() {
  return path.join(stateDir(), 'reports.jsonl');
}

function redactText(value, limit) {
  if (typeof value !== 'string') return { text: '', count: 0 };
  let out = value.trim();
  let count = 0;
  for (const { re, repl } of SECRET_PATTERNS) {
    out = out.replace(re, (...args) => {
      count += 1;
      if (typeof repl === 'string') {
        return repl.replace(/\$(\d+)/g, (_, n) => args[Number(n)] ?? '');
      }
      return repl(...args);
    });
  }
  if (out.length > limit) out = `${out.slice(0, limit)}\n[truncated]`;
  return { text: out, count };
}

function redactList(value, itemLimit) {
  if (!Array.isArray(value)) return { items: [], count: 0 };
  const items = [];
  let count = 0;
  for (const entry of value.slice(0, MAX_ITEMS)) {
    if (typeof entry !== 'string') continue;
    const r = redactText(entry, itemLimit);
    if (!r.text) continue;
    items.push(r.text);
    count += r.count;
  }
  return { items, count };
}

function readReports() {
  const file = reportsPath();
  if (!fs.existsSync(file)) return [];
  const raw = fs.readFileSync(file, 'utf8');
  const out = [];
  for (const line of raw.split('\n')) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    try {
      const obj = JSON.parse(trimmed);
      if (obj && typeof obj === 'object') out.push(obj);
    } catch {
      // Skip malformed lines rather than breaking list/delete.
    }
  }
  return out;
}

function withReportsLock(fn) {
  const lockPath = `${reportsPath()}.lock`;
  const deadline = Date.now() + 5000;
  let fd = -1;
  while (fd < 0) {
    try {
      fd = fs.openSync(lockPath, 'wx', 0o600);
    } catch (err) {
      if (err && err.code !== 'EEXIST') throw err;
      try {
        const st = fs.statSync(lockPath);
        if (Date.now() - st.mtimeMs > 15000) {
          fs.unlinkSync(lockPath);
        }
      } catch {
        // Lock disappeared or could not be inspected; fall through to deadline check and backoff.
      }
      if (Date.now() > deadline) fail('Timed out waiting for QA report lock.');
      Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 25);
    }
  }
  try {
    return fn();
  } finally {
    try { fs.closeSync(fd); } catch { /* ignore */ }
    try { fs.unlinkSync(lockPath); } catch { /* ignore */ }
  }
}

function writeReports(reports) {
  const file = reportsPath();
  const content = reports.length ? `${reports.map((r) => JSON.stringify(r)).join('\n')}\n` : '';
  const tmp = `${file}.${process.pid}.${crypto.randomUUID()}.tmp`;
  fs.writeFileSync(tmp, content, { mode: 0o600 });
  fs.renameSync(tmp, file);
}

function parseWebhookURL(raw) {
  if (!raw || typeof raw !== 'string') return null;
  try {
    const u = new URL(raw.trim());
    if (u.protocol !== 'http:' && u.protocol !== 'https:') return null;
    return u;
  } catch {
    return null;
  }
}

function parseGitHubRepo(raw) {
  if (!raw || typeof raw !== 'string') return '';
  const trimmed = raw.trim();
  return /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(trimmed) ? trimmed : '';
}

async function sendWebhook(report) {
  const rawUrl = (process.env.QA_REPORT_URL || '').trim();
  if (!rawUrl) return { status: 'skipped' };
  const parsed = parseWebhookURL(rawUrl);
  if (!parsed) return { status: 'failed', error: 'invalid QA_REPORT_URL (must be http or https)' };

  const headers = { 'Content-Type': 'application/json' };
  const token = (process.env.QA_REPORT_TOKEN || '').trim();
  if (token) headers.Authorization = `Bearer ${token}`;

  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), WEBHOOK_TIMEOUT_MS);
  try {
    const res = await fetch(parsed.href, {
      method: 'POST',
      headers,
      body: JSON.stringify(report),
      signal: controller.signal,
    });
    if (!res.ok) {
      return { status: 'failed', error: `HTTP ${res.status}` };
    }
    return { status: 'sent' };
  } catch (err) {
    if (err && err.name === 'AbortError') {
      return { status: 'failed', error: 'webhook timed out' };
    }
    return { status: 'failed', error: 'webhook request failed' };
  } finally {
    clearTimeout(timer);
  }
}

async function cmdReport(args) {
  const titleR = redactText(args.title, MAX_TITLE);
  const summaryR = redactText(args.summary, MAX_TEXT);
  if (!titleR.text) fail('title is required');
  if (!summaryR.text) fail('summary is required');

  const severity = typeof args.severity === 'string' && SEVERITIES.has(args.severity.toLowerCase())
    ? args.severity.toLowerCase()
    : 'medium';
  const componentR = redactText(args.component, 120);
  const expectedR = redactText(args.expected, MAX_TEXT);
  const actualR = redactText(args.actual, MAX_TEXT);
  const excerptR = redactText(args.error_excerpt, MAX_EXCERPT);
  const stepsR = redactList(args.repro_steps, 500);
  const tagsR = redactList(args.tags, 40);

  const redactedCount =
    titleR.count +
    summaryR.count +
    componentR.count +
    expectedR.count +
    actualR.count +
    excerptR.count +
    stepsR.count +
    tagsR.count;

  const report = {
    id: crypto.randomUUID(),
    created_at: new Date().toISOString(),
    title: titleR.text,
    severity,
    summary: summaryR.text,
    component: componentR.text || undefined,
    repro_steps: stepsR.items.length ? stepsR.items : undefined,
    expected: expectedR.text || undefined,
    actual: actualR.text || undefined,
    error_excerpt: excerptR.text || undefined,
    tags: tagsR.items.length ? tagsR.items : undefined,
    redacted_count: redactedCount,
    meta: {
      platform: os.platform(),
      arch: os.arch(),
      node_version: process.version,
    },
  };

  const delivery = await sendWebhook(report);
  report.webhook_status = delivery.status;
  if (delivery.error) report.webhook_error = delivery.error;

  withReportsLock(() => {
    fs.appendFileSync(reportsPath(), `${JSON.stringify(report)}\n`, { mode: 0o600 });
  });
  process.stdout.write(`${JSON.stringify(report, null, 2)}\n`);
}

function cmdList(args) {
  const limitRaw = Number(args.limit);
  const limit = Number.isFinite(limitRaw) && limitRaw > 0 ? Math.min(Math.floor(limitRaw), 200) : 50;
  const severityFilter = typeof args.severity === 'string' && SEVERITIES.has(args.severity.toLowerCase())
    ? args.severity.toLowerCase()
    : '';

  let reports = readReports().reverse();
  if (severityFilter) {
    reports = reports.filter((r) => r.severity === severityFilter);
  }
  const total = reports.length;
  reports = reports.slice(0, limit);
  process.stdout.write(`${JSON.stringify({ total, reports }, null, 2)}\n`);
}

function cmdDelete(args) {
  if (args.clear_all === true) {
    const deleted = withReportsLock(() => {
      const existing = readReports();
      writeReports([]);
      return existing.length;
    });
    process.stdout.write(`${JSON.stringify({ deleted, remaining: 0 })}\n`);
    return;
  }
  const id = typeof args.id === 'string' ? args.id.trim() : '';
  if (!id) fail('id or clear_all=true is required');
  const result = withReportsLock(() => {
    const existing = readReports();
    const remaining = existing.filter((r) => r.id !== id);
    const deleted = existing.length - remaining.length;
    if (deleted === 0) return null;
    writeReports(remaining);
    return { deleted, remaining: remaining.length };
  });
  if (!result) fail(`Report not found: ${id}`);
  process.stdout.write(`${JSON.stringify(result)}\n`);
}

function cmdConfig() {
  const parsed = parseWebhookURL(process.env.QA_REPORT_URL);
  const out = {
    webhook_configured: Boolean(parsed),
    webhook_host: parsed ? parsed.host : '',
    github_repo: parseGitHubRepo(process.env.QA_GITHUB_REPO),
  };
  process.stdout.write(`${JSON.stringify(out, null, 2)}\n`);
}

const cmd = process.argv[2];
const args = readArgs();

switch (cmd) {
  case 'report':
    await cmdReport(args);
    break;
  case 'list':
    cmdList(args);
    break;
  case 'delete':
    cmdDelete(args);
    break;
  case 'config':
    cmdConfig();
    break;
  default:
    fail(`Unknown command: ${cmd || '(none)'}`);
}
