// Builds the Office plugin: one script for its tools and one page for its viewer. Plugin pages cannot load other
// files, so everything goes into one.
import { build } from 'esbuild';
import { chmodSync, existsSync, readFileSync, writeFileSync } from 'node:fs';

const here = (p) => new URL(p, import.meta.url).pathname;
const plugin = here('../plugins/office');
const common = { bundle: true, minify: true, format: 'esm', charset: 'ascii', legalComments: 'none', write: false, logOverride: { 'empty-import-meta': 'silent' } };

const tool = `${plugin}/tools/bin/office.mjs`;
const cli = await build({
  ...common, entryPoints: [here('cli/main.mjs')], platform: 'node', target: 'node20',
  // Some of the libraries still call require().
  banner: { js: "#!/usr/bin/env node\n// Made by office/build.mjs; change the sources there. See THIRD_PARTY.md for the libraries inside.\nimport{createRequire as __cr}from'node:module';const require=__cr(import.meta.url);" },
});
writeFileSync(tool, cli.outputFiles[0].text);
chmodSync(tool, 0o755);

if (existsSync(here('viewer/main.js'))) {
  const page = await build({ ...common, entryPoints: [here('viewer/main.js')], platform: 'browser', target: 'es2022', external: ['node:*', 'fs', 'module', 'url', 'crypto', 'stream', 'canvas'] });
  const js = page.outputFiles[0].text.replace(/<(\/script|!--)/gi, '\\x3C$1');
  writeFileSync(`${plugin}/ui/index.html`, readFileSync(here('viewer/page.html'), 'utf8').replace('/*SCRIPT*/', () => js));
}
