import { emblem } from './shapes.js';
import { quipu } from './quipu.js';
import { thread } from './thread.js';
import { run } from './run.js';
import { night } from './night.js';
import { relay } from './relay.js';
import { files } from './files.js';
import { palette } from './palette.js';

const $ = (q) => document.querySelector(q);

document.querySelectorAll('[data-cookie]').forEach((el) => { el.innerHTML = emblem('var(--cookie)'); });

document.querySelectorAll('pre[data-copy]').forEach((pre) => {
  const box = document.createElement('div'), button = document.createElement('button');
  box.className = 'box'; button.className = 'copy'; button.type = 'button'; button.textContent = 'Copy';
  pre.replaceWith(box); box.append(pre, button);
  button.addEventListener('click', async () => {
    try { await navigator.clipboard.writeText(pre.textContent); button.textContent = 'Copied'; button.classList.add('done'); }
    catch { getSelection().selectAllChildren(pre); button.textContent = 'Press Ctrl+C'; }
    setTimeout(() => { button.textContent = 'Copy'; button.classList.remove('done'); }, 1800);
  });
});

quipu($('.quipu'));
run($('.run'));
night($('.night'));
relay($('.relay'));
files($('.files'));
palette($('.more'));
thread($('main'));
