#!/usr/bin/env node
import { execFileSync, spawnSync } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';

const LABEL_KEY = 'chaski.plugin';
const LABEL_VAL = 'wayagent';
const LABEL_FILTER = `${LABEL_KEY}=${LABEL_VAL}`;
const DEFAULT_IMAGE = process.env.WAYAGENT_DEFAULT_IMAGE || 'ghcr.io/hnasheralneam/wayagent:debian';
const RUNTIME_DIR = '/tmp/rt';
const SOCKET_PATH = `${RUNTIME_DIR}/wayagent.sock`;

function fail(msg) {
  process.stderr.write(`${msg}\n`);
  process.exit(1);
}

function readArgs() {
  try {
    const raw = fs.readFileSync(0, 'utf8').trim();
    if (!raw) return {};
    const parsed = JSON.parse(raw);
    return parsed && typeof parsed === 'object' ? parsed : {};
  } catch (err) {
    fail(`Invalid JSON arguments: ${err.message}`);
  }
}

function detectRuntime() {
  const candidates = process.env.WAYAGENT_RUNTIME
    ? [process.env.WAYAGENT_RUNTIME]
    : ['docker', 'podman'];
  for (const bin of candidates) {
    try {
      execFileSync(bin, ['--version'], { stdio: 'ignore' });
      return bin;
    } catch {
      // try next
    }
  }
  fail('No container runtime found. Install docker or podman (or set WAYAGENT_RUNTIME).');
}

function run(bin, args, opts = {}) {
  try {
    return execFileSync(bin, args, {
      encoding: 'utf8',
      maxBuffer: 10 * 1024 * 1024,
      stdio: ['ignore', 'pipe', 'pipe'],
      ...opts,
    });
  } catch (err) {
    const stderr = (err.stderr || '').toString().trim();
    const stdout = (err.stdout || '').toString().trim();
    fail(stderr || stdout || err.message);
  }
}

function pickFreePort() {
  return new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.unref();
    srv.on('error', reject);
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address();
      const port = typeof addr === 'object' && addr ? addr.port : 0;
      srv.close((err) => (err ? reject(err) : resolve(port)));
    });
  });
}

function sanitizeName(raw) {
  const cleaned = String(raw || '')
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9_.-]+/g, '-')
    .replace(/^-+|-+$/g, '');
  if (!cleaned) {
    return `wayagent-${crypto.randomBytes(3).toString('hex')}`;
  }
  return cleaned.startsWith('wayagent-') ? cleaned : `wayagent-${cleaned}`;
}

function isValidPort(raw) {
  if (!/^\d{1,5}$/.test(String(raw || ''))) return false;
  const n = Number(raw);
  return Number.isInteger(n) && n >= 1 && n <= 65535;
}

function validateImage(image) {
  if (!image || image.startsWith('-') || /[\x00-\x1f\x7f\s]/.test(image)) {
    fail(`Invalid container image: "${image}"`);
  }
  return image;
}

function validateMount(rawMount) {
  if (!rawMount) return '';
  if (rawMount.includes(':') || /[\x00-\x1f\x7f]/.test(rawMount)) {
    fail('Invalid mount path: must not contain colons or control characters.');
  }
  let resolved;
  try {
    resolved = fs.realpathSync(rawMount);
  } catch {
    fail(`Mount path does not exist: "${rawMount}"`);
  }
  const home = os.homedir();
  const forbidden = [
    '/', '/bin', '/boot', '/dev', '/etc', '/lib', '/lib64', '/proc', '/root', '/run', '/sbin', '/sys', '/usr', '/var',
    path.join(home, '.ssh'),
    path.join(home, '.gnupg'),
    path.join(home, '.aws'),
    path.join(home, '.config'),
  ];
  for (const dir of forbidden) {
    if (resolved === dir || (dir !== '/' && resolved.startsWith(`${dir}/`))) {
      fail(`Mount path is not allowed: "${resolved}"`);
    }
  }
  return resolved;
}

function inspectLabelsMap(bin, ids) {
  const byId = new Map();
  if (!ids.length) return byId;
  const out = run(bin, ['inspect', '--format', '{{json .Id}} {{json .Config.Labels}}', ...ids]).trim();
  for (const line of out.split('\n')) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    const sp = trimmed.indexOf(' ');
    if (sp < 0) continue;
    try {
      const fullId = String(JSON.parse(trimmed.slice(0, sp)) || '');
      const labels = JSON.parse(trimmed.slice(sp + 1)) || {};
      byId.set(fullId.slice(0, 12), labels);
    } catch {
      // skip malformed inspect line
    }
  }
  return byId;
}

function listContainers(bin, runningOnly = false) {
  const args = ['ps', '--filter', `label=${LABEL_FILTER}`, '--format', '{{json .}}'];
  if (!runningOnly) args.splice(1, 0, '-a');
  const out = run(bin, args).trim();
  if (!out) return [];

  const rows = [];
  const ids = [];
  for (const line of out.split('\n')) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    try {
      const row = JSON.parse(trimmed);
      rows.push(row);
      const id = String(row.ID || row.Id || '').slice(0, 12);
      if (id) ids.push(id);
    } catch {
      continue;
    }
  }
  const labelsById = inspectLabelsMap(bin, ids);

  const containers = [];
  for (const row of rows) {
    const id = String(row.ID || row.Id || '').slice(0, 12);
    const labels = labelsById.get(id) || {};
    const rawName = Array.isArray(row.Names) ? row.Names[0] : String(row.Names || '');
    const name = rawName.replace(/^\//, '');
    const state = String(row.State || '').toLowerCase();
    const status = String(row.Status || row.State || '');
    const running = state === 'running' || status.toLowerCase().startsWith('up ');
    const rawPort = labels['chaski.wayagent.takeover_port'] || '';
    const takeoverPort = isValidPort(rawPort) ? rawPort : '';
    const takeoverUrl = takeoverPort ? `http://localhost:${takeoverPort}` : '';
    containers.push({
      id,
      name,
      image: String(row.Image || labels['chaski.wayagent.image'] || ''),
      state: running ? 'running' : state || 'stopped',
      status,
      running,
      created: String(row.CreatedAt || row.RunningFor || ''),
      takeover_url: takeoverUrl,
      socket: labels['chaski.wayagent.socket'] || SOCKET_PATH,
      note: labels['chaski.wayagent.note'] || '',
      mount: labels['chaski.wayagent.mount'] || '',
    });
  }
  containers.sort((a, b) => {
    if (a.running !== b.running) return a.running ? -1 : 1;
    return a.name.localeCompare(b.name);
  });
  return containers;
}

function resolveOwnedContainer(bin, ref) {
  const needle = String(ref || '').trim();
  if (!needle) fail('container name or id is required');
  const all = listContainers(bin, false);
  const exact = all.find((c) => c.name === needle || (c.id && c.id === needle));
  if (exact) return exact;
  const matches = all.filter((c) => c.id && c.id.startsWith(needle));
  if (matches.length === 1) return matches[0];
  if (matches.length > 1) {
    fail(`container reference "${needle}" is ambiguous (${matches.map((c) => c.name).join(', ')})`);
  }
  fail(`wayagent container "${needle}" not found (only containers started by this plugin can be managed)`);
}

async function cmdStart(bin, args) {
  const image = validateImage(String(args.image || DEFAULT_IMAGE).trim() || DEFAULT_IMAGE);
  const name = sanitizeName(args.name);
  const takeover = args.takeover !== false;
  const note = String(args.note || '').trim().slice(0, 200);
  const mount = validateMount(String(args.mount || '').trim());

  let takeoverPort = '';
  if (takeover) {
    const requested = Number(args.takeover_port);
    if (Number.isInteger(requested) && requested > 0 && requested <= 65535) {
      takeoverPort = String(requested);
    } else {
      takeoverPort = String(await pickFreePort());
    }
  }

  const dockerArgs = [
    'run',
    '-d',
    '--name',
    name,
    '--label',
    `${LABEL_KEY}=${LABEL_VAL}`,
    '--label',
    `chaski.wayagent.image=${image}`,
    '--label',
    `chaski.wayagent.socket=${SOCKET_PATH}`,
  ];
  if (note) {
    dockerArgs.push('--label', `chaski.wayagent.note=${note}`);
  }
  if (takeoverPort) {
    dockerArgs.push('--label', `chaski.wayagent.takeover_port=${takeoverPort}`);
    dockerArgs.push('-p', `127.0.0.1:${takeoverPort}:8788`);
  }
  if (mount) {
    dockerArgs.push('--label', `chaski.wayagent.mount=${mount}`);
    dockerArgs.push('-v', `${mount}:/workspace`);
  }

  dockerArgs.push(image, '--runtime-dir', RUNTIME_DIR);
  if (takeoverPort) {
    dockerArgs.push(
      '--takeover-bind',
      '0.0.0.0:8788',
      '--allow-remote-takeover',
      '--takeover-public-url',
      `http://localhost:${takeoverPort}`,
    );
  }

  const cid = run(bin, dockerArgs).trim().slice(0, 12);
  const all = listContainers(bin, false);
  const created = all.find((c) => c.name === name || c.id === cid) || {
    id: cid,
    name,
    image,
    state: 'running',
    status: 'Up',
    running: true,
    takeover_url: takeoverPort ? `http://localhost:${takeoverPort}` : '',
    socket: SOCKET_PATH,
    note,
    mount,
  };
  return { runtime: bin, container: created };
}

function cmdList(bin, args) {
  const runningOnly = Boolean(args.running_only);
  const containers = listContainers(bin, runningOnly);
  return { runtime: bin, default_image: DEFAULT_IMAGE, containers };
}

function cmdStop(bin, args) {
  const c = resolveOwnedContainer(bin, args.container);
  if (c.running) {
    run(bin, ['stop', c.name]);
  }
  if (args.remove) {
    run(bin, ['rm', c.name]);
    return { runtime: bin, stopped: c.name, removed: true };
  }
  return { runtime: bin, stopped: c.name, removed: false };
}

function cmdRestart(bin, args) {
  const c = resolveOwnedContainer(bin, args.container);
  run(bin, [c.running ? 'restart' : 'start', c.name]);
  return { runtime: bin, started: c.name };
}

function cmdRemove(bin, args) {
  const c = resolveOwnedContainer(bin, args.container);
  const force = args.force !== false;
  const rmArgs = force ? ['rm', '-f', c.name] : ['rm', c.name];
  run(bin, rmArgs);
  return { runtime: bin, removed: c.name };
}

function cmdStopAll(bin, args) {
  const all = listContainers(bin, false);
  const remove = Boolean(args.remove);
  const stopped = [];
  const removed = [];
  for (const c of all) {
    if (c.running) {
      run(bin, ['stop', c.name]);
      stopped.push(c.name);
    }
    if (remove) {
      run(bin, ['rm', c.name]);
      removed.push(c.name);
    }
  }
  return { runtime: bin, stopped, removed };
}

function cmdLogs(bin, args) {
  const c = resolveOwnedContainer(bin, args.container);
  const tail = Number.isInteger(Number(args.tail)) && Number(args.tail) > 0
    ? Math.min(Number(args.tail), 2000)
    : 100;
  const res = spawnSync(bin, ['logs', '--tail', String(tail), c.name], {
    encoding: 'utf8',
    maxBuffer: 4 * 1024 * 1024,
  });
  if (res.error) fail(res.error.message);
  const combined = `${res.stdout || ''}${res.stderr || ''}`;
  if (res.status !== 0 && !combined) {
    fail(`logs failed with exit code ${res.status}`);
  }
  return { runtime: bin, container: c.name, logs: combined };
}

function cmdExec(bin, args) {
  const c = resolveOwnedContainer(bin, args.container);
  if (!c.running) {
    fail(`wayagent container "${c.name}" is not running`);
  }
  if (!Array.isArray(args.command) || args.command.length === 0) {
    fail('command must be a non-empty array of strings');
  }
  const cmd = args.command.map((s) => String(s));
  const out = run(bin, ['exec', '-e', `WAYAGENT_SOCKET=${c.socket}`, c.name, ...cmd]);
  return { runtime: bin, container: c.name, output: out };
}

async function main() {
  const action = process.argv[2];
  const args = readArgs();
  const bin = detectRuntime();

  let result;
  switch (action) {
    case 'start':
      result = await cmdStart(bin, args);
      break;
    case 'list':
      result = cmdList(bin, args);
      break;
    case 'stop':
      result = cmdStop(bin, args);
      break;
    case 'restart':
      result = cmdRestart(bin, args);
      break;
    case 'remove':
      result = cmdRemove(bin, args);
      break;
    case 'stop-all':
      result = cmdStopAll(bin, args);
      break;
    case 'logs':
      result = cmdLogs(bin, args);
      break;
    case 'exec':
      result = cmdExec(bin, args);
      break;
    default:
      fail(`Unknown action: ${action || '(none)'}`);
  }
  process.stdout.write(`${JSON.stringify(result, null, 2)}\n`);
}

main().catch((err) => fail(err?.message || String(err)));
