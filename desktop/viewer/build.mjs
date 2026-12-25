// Writes the page of the Desktop plugin. Plugin pages cannot load other files, so everything goes into one.
import { build } from 'esbuild';
import { readFileSync, writeFileSync } from 'node:fs';

const here = (p) => new URL(p, import.meta.url);
const { outputFiles } = await build({ entryPoints: [here('viewer.js').pathname], bundle: true, minify: true, format: 'esm', target: 'es2022', charset: 'ascii', legalComments: 'none', write: false });
const js = outputFiles[0].text;
if (/<\/script/i.test(js)) throw new Error('the script would end early');
writeFileSync(here('../../plugins/desktop/ui/index.html'), readFileSync(here('page.html'), 'utf8').replace('/*SCRIPT*/', () => js));
