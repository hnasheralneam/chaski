import { spawnSync } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

export const TOOL = new URL('../../plugins/office/tools/bin/office.mjs', import.meta.url).pathname;

/** Runs the built tool as Chaski does. noOffice hides LibreOffice from it. */
export function office(command, args, { noOffice = true, env = {} } = {}) {
  const PATH = noOffice ? '/nonexistent' : process.env.PATH;
  const r = spawnSync(process.execPath, [TOOL, command], { input: JSON.stringify(args), encoding: 'utf8', maxBuffer: 64 << 20, env: { HOME: process.env.HOME, ...env, PATH } });
  return { ok: r.status === 0, out: r.stdout.trimEnd(), err: r.stderr.trim() };
}

export function must(command, args, options) {
  const r = office(command, args, options);
  if (!r.ok) throw new Error(`${command} failed: ${r.err}`);
  return r.out;
}

export function folder(t) {
  const dir = mkdtempSync(join(tmpdir(), 'office-test-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  return (name) => join(dir, name);
}
