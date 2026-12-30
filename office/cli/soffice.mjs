// Converts documents with LibreOffice, if it is installed. It runs without macros and without loading anything a
// document links to, in a profile of its own that is thrown away.
import { execFile } from 'node:child_process';
import { createHash } from 'node:crypto';
import { existsSync } from 'node:fs';
import { mkdir, mkdtemp, readFile, readdir, rename, rm, stat, utimes, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { delimiter, join } from 'node:path';

const TIMEOUT = 90_000;
const KEEP = 30;

export const soffice = () => (process.env.PATH ?? '').split(delimiter).flatMap((d) => [join(d, 'soffice'), join(d, 'libreoffice')]).find((p) => existsSync(p));

const setting = (path, name, value) => `<item oor:path="/org.openoffice.Office.Common/Security/Scripting"><prop oor:name="${name}" oor:op="fuse"><value>${value}</value></prop></item>`.replace('/org.openoffice.Office.Common/Security/Scripting', path);
const SECURITY = '/org.openoffice.Office.Common/Security/Scripting';
const PROFILE = `<?xml version="1.0" encoding="UTF-8"?><oor:items xmlns:oor="http://openoffice.org/2001/registry" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">${setting(SECURITY, 'MacroSecurityLevel', 3)}${setting(SECURITY, 'DisableMacrosExecution', true)}${setting(SECURITY, 'BlockUntrustedRefererLinks', true)}${setting(SECURITY, 'DisableActiveContent', true)}${setting('/org.openoffice.Office.Calc/Content/Update', 'Link', 1)}${setting('/org.openoffice.Office.Writer/Content/Update', 'Link', 0)}</oor:items>`;

export async function convert(bytes, from, to) {
  const bin = soffice();
  if (!bin) throw new Error('LibreOffice is not installed on the server. Install it to convert Office/OpenDocument files and render full-fidelity previews (e.g. apt install libreoffice, dnf install libreoffice, or brew install --cask libreoffice).');
  const dir = await mkdtemp(join(tmpdir(), 'chaski-office-'));
  try {
    await mkdir(join(dir, 'profile/user'), { recursive: true });
    await mkdir(join(dir, 'out'));
    await writeFile(join(dir, 'profile/user/registrymodifications.xcu'), PROFILE);
    await writeFile(join(dir, `in.${from}`), bytes);
    await new Promise((resolve, reject) => {
      const env = { PATH: process.env.PATH, HOME: dir, LANG: process.env.LANG ?? 'C.UTF-8', http_proxy: 'http://127.0.0.1:9', https_proxy: 'http://127.0.0.1:9' };
      const child = execFile(bin, [`-env:UserInstallation=file://${dir}/profile`, '--headless', '--norestore', '--nolockcheck', '--convert-to', to, '--outdir', join(dir, 'out'), join(dir, `in.${from}`)], { env, detached: true }, (err) => { clearTimeout(timer); err ? reject(err) : resolve(); });
      // soffice starts a second process, so the whole group has to go.
      const timer = setTimeout(() => { try { process.kill(-child.pid, 'SIGKILL'); } catch { /* gone */ } reject(new Error('the conversion took too long')); }, TIMEOUT);
    });
    const [made] = await readdir(join(dir, 'out'));
    if (!made) throw new Error('LibreOffice could not convert the file');
    return new Uint8Array(await readFile(join(dir, 'out', made)));
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
}

/** A conversion for the preview. Results are kept by content, and one runs at a time because each takes much memory. */
export async function convertCached(bytes, from, to) {
  const root = process.env.CHASKI_PLUGIN_STATE_DIR;
  if (!root) return convert(bytes, from, to);
  const cache = join(root, 'previews');
  const file = join(cache, `${createHash('sha256').update(bytes).digest('hex')}.${to}`);
  await mkdir(cache, { recursive: true });
  const cached = async () => { try { const b = await readFile(file); const now = new Date(); await utimes(file, now, now); return new Uint8Array(b); } catch { return null; } };
  const lock = join(cache, '.lock');
  const until = Date.now() + TIMEOUT;
  for (;;) {
    const hit = await cached();
    if (hit) return hit;
    try { await mkdir(lock); break; } catch (e) { if (e.code !== 'EEXIST') throw e; }
    const age = await stat(lock).then((s) => Date.now() - s.mtimeMs, () => 0);
    if (age > TIMEOUT + 10_000) await rm(lock, { recursive: true, force: true });
    if (Date.now() > until) throw new Error('another conversion is still running; try again shortly');
    await new Promise((r) => setTimeout(r, 200));
  }
  try {
    const out = await convert(bytes, from, to);
    await writeFile(`${file}.tmp`, out);
    await rename(`${file}.tmp`, file);
    const kept = await Promise.all((await readdir(cache)).filter((n) => n.endsWith(`.${to}`)).map(async (n) => ({ n, at: (await stat(join(cache, n))).mtimeMs })));
    for (const { n } of kept.sort((a, b) => b.at - a.at).slice(KEEP)) await rm(join(cache, n), { force: true });
    return out;
  } finally {
    await rm(lock, { recursive: true, force: true });
  }
}
