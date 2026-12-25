import { clamp } from './shapes.js';

const MESSAGE = 'Add a rate limit to the login route, with a test. Then commit it.';
/** Scroll progress at which each step of the session appears: sent, read, edit, test, ask, answer, notification. */
const AT = [0.13, 0.2, 0.28, 0.38, 0.47, 0.72, 0.84];
const CAPTIONS = [0, 0.18, 0.46, 0.74];
const PLAN = ['', 'Read the route', 'Read the route', 'Add the limit', 'Test it', 'Commit', 'All done', 'All done'];
const END = {
  allow: ['done', 'Logins are limited to five a minute per address. The test passes and the change is committed.', 'Finished: tested and committed.'],
  deny: ['declined', 'Logins are limited to five a minute per address and the test passes. I left the change uncommitted.', 'Finished: tested, not committed.'],
};

/** A session that plays as the reader scrolls, and really does wait for an answer. */
export function run(root) {
  const $ = (q) => root.querySelector(q);
  const track = $('.track'), items = [...root.querySelectorAll('.item')], captions = [...root.querySelectorAll('.captions article')];
  const ask = $('.ask'), commit = $('#commit-step'), wave = $('.wave'), rest = $('.rest'), typed = $('.typed');
  let answer = null, shown = '';

  function meter(part) {
    const end = 3 + clamp(part, 0.05) * 114, xs = Array.from({ length: Math.ceil(end) - 2 }, (_, i) => Math.min(3 + i, end));
    wave.setAttribute('d', `M${xs.map((x) => `${x} ${(6 + 2.4 * Math.sin((x - 3) / 1.91)).toFixed(2)}`).join('L')}`);
    rest.setAttribute('d', end < 108 ? `M${end + 8} 6H117` : '');
  }

  function show() {
    const box = track.getBoundingClientRect(), p = clamp(-box.top / (box.height - innerHeight));
    typed.textContent = p < AT[0] ? MESSAGE.slice(0, Math.round(clamp((p - 0.01) / 0.1) * MESSAGE.length)) : '';

    const step = AT.filter((a) => p >= a).length;
    if (step < 5) answer = null;
    const waiting = step === 5 && !answer, end = END[answer ?? 'allow'];
    const reached = answer && step === 5 ? 6 : step;
    const caption = CAPTIONS.filter((c) => p >= c).length - 1;
    const state = `${reached}${waiting}${answer}${caption}`;
    if (state === shown) return;
    shown = state;

    captions.forEach((c, i) => { c.classList.toggle('on', i === caption); c.style.setProperty('--dir', i < caption ? -1 : 1); });
    items.forEach((item) => item.classList.toggle('on', reached >= Number(item.dataset.at)));
    ask.classList.toggle('on', waiting); ask.inert = !waiting;
    commit.classList.toggle('waiting', waiting);
    commit.querySelector('small').textContent = waiting ? 'needs approval' : end[0];
    $('.answer').textContent = end[1];
    $('.push div span').textContent = end[2];
    $('.push').classList.toggle('on', reached >= 7);
    $('.plan').classList.toggle('on', reached >= 1);
    $('.plan span').textContent = PLAN[reached];
    meter([0, 0.05, 0.2, 0.45, 0.65, 0.8, 1, 1][reached]);
  }

  root.addEventListener('click', (e) => {
    const choice = e.target.closest('[data-decide]')?.dataset.decide;
    if (choice) { answer = choice; show(); }
  });
  addEventListener('scroll', show, { passive: true });
  addEventListener('resize', show);
  show();
}
