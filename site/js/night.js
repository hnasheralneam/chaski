import { clamp, cookie, lerp, still } from './shapes.js';

const NIGHT = 540; // minutes from 10 pm to 7 am
/** Colors of the sky from dusk to dawn: minute, top, bottom. */
const SKY = [[0, [20, 38, 58], [30, 74, 78]], [150, [8, 18, 26], [10, 36, 42]], [390, [7, 16, 24], [14, 44, 50]], [480, [24, 40, 62], [104, 48, 66]], [540, [34, 62, 84], [164, 66, 56]]];
const LANES = [
  { name: 'Goal', color: '#FFCA5A', bars: [[15, 492]], state: (t) => (t < 15 ? 'Not set yet' : t < 492 ? `Round ${1 + Math.floor((t - 15) / 28.1)}` : 'Done after 17 rounds') },
  { name: 'Subagents', color: '#73D7CE', bars: [[70, 140], [150, 240]], state: (t) => (t < 70 ? 'None yet' : t < 140 ? '2 working' : t < 150 ? 'Both back' : t < 240 ? '1 working' : 'All back') },
  { name: 'Background jobs', color: '#F47A9A', bars: [[200, 400]], state: (t) => (t < 200 ? 'None yet' : t < 400 ? 'Full test run' : 'Finished') },
  { name: 'Scheduled tasks', color: '#FFF3D6', dots: [240, 510], state: (t) => (t < 240 ? 'Next at 2:00 am' : t < 510 ? 'Next at 6:30 am' : '2 ran') },
];
const LOG = [
  [0, 'You’re brushing your teeth.'],
  [15, '“/goal get the whole test suite passing.” Then lights out.'],
  [70, 'Two subagents split up: one takes the flaky tests, one reads the CI logs.'],
  [140, 'Both report back. The next round starts with what they found.'],
  [200, 'The full test run goes to the background, so the work carries on.'],
  [240, 'A scheduled task wakes up and checks last night’s backups.'],
  [315, 'The main model stops answering. A fallback model takes over.'],
  [400, 'The test run ends, and the result comes back by itself.'],
  [492, 'Goal met. A notification waits on your phone.'],
  [510, 'Your morning summary runs, right on schedule.'],
  [535, 'Good morning. It’s done.'],
];

const time = (t) => { const m = (22 * 60 + t) % 1440, h = Math.floor(m / 60); return `${h % 12 || 12}:${String(m % 60).padStart(2, '0')} ${h < 12 ? 'am' : 'pm'}`; };
const mix = (a, b, f) => `rgb(${a.map((n, i) => Math.round(lerp(n, b[i], f))).join(' ')})`;

/** A night of work. Scrolling moves the moon until the reader takes hold of it. */
export function night(root) {
  const $ = (q) => root.querySelector(q);
  const sky = $('.sky'), moon = $('.moon'), input = $('input'), lanes = $('.lanes'), stars = $('.stars');
  moon.innerHTML = `<svg viewBox="0 0 100 100"><path d="${cookie(8, 0.07)}"/></svg>`;
  const disc = moon.querySelector('path');
  const share = (t) => `${(t / NIGHT) * 100}%`;

  const rows = LANES.map((lane) => {
    const el = document.createElement('div');
    el.className = 'lane';
    el.innerHTML = `<div><b>${lane.name}</b><span></span></div><div class="bars">${(lane.bars ?? []).map(([a]) => `<i style="left:${share(a)};background:${lane.color}"></i>`).join('')}${(lane.dots ?? []).map((a) => `<i class="dot" style="left:${share(a)};background:${lane.color}"></i>`).join('')}</div>`;
    lanes.append(el);
    return { lane, state: el.querySelector('span'), marks: [...el.querySelectorAll('i')] };
  });
  let seed = 7;
  const random = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
  const starData = Array.from({ length: 90 }, () => ({
    cx: Number((random() * 100).toFixed(1)),
    cy: Number((random() * 70).toFixed(1)),
    r: (0.5 + random() * 1.3).toFixed(1),
    o: (0.25 + random() * 0.6).toFixed(2),
  }));
  stars.innerHTML = starData.map((s) => `<circle cx="${s.cx}%" cy="${s.cy}%" r="${s.r}" opacity="${s.o}"/>`).join('');

  /** A star behind a word looks like a typo, so those stay out. */
  function clearText() {
    const sr = stars.getBoundingClientRect();
    if (!sr.width || !sr.height) return;
    const words = [...root.querySelectorAll('h2, .head p, .lanes, .hours, .log')].map((el) => el.getBoundingClientRect());
    const els = stars.children;
    for (let i = 0; i < starData.length; i++) {
      const d = starData[i];
      const sx = sr.left + (d.cx / 100) * sr.width;
      const sy = sr.top + (d.cy / 100) * sr.height;
      els[i].style.display = words.some((b) => sx > b.left - 20 && sx < b.right + 20 && sy > b.top - 16 && sy < b.bottom + 16) ? 'none' : '';
    }
  }

  let taken = false;
  let lastT = -1;
  function show(t, force = false) {
    if (!force && t === lastT) return;
    lastT = t;
    const f = t / NIGHT, i = Math.max(1, SKY.findIndex(([m]) => m >= t)), [m0, a0, b0] = SKY[i - 1], [m1, a1, b1] = SKY[i];
    const part = (t - m0) / (m1 - m0), dawn = clamp((t - 420) / 120);
    root.style.setProperty('--sky-a', mix(a0, a1, part));
    root.style.setProperty('--sky-b', mix(b0, b1, part));
    stars.style.opacity = 1 - dawn;
    // The same curve as the dotted arc behind it.
    moon.style.transform = `translate(${f * sky.clientWidth}px, ${sky.clientHeight * (0.75 * (1 - f) ** 2 - 1.2 * f * (1 - f) + 0.75 * f ** 2)}px) rotate(${f * 200}deg)`;
    disc.setAttribute('fill', mix([255, 243, 214], [255, 202, 90], dawn));
    lanes.style.setProperty('--now', share(t));
    for (const { lane, state, marks } of rows) {
      state.textContent = lane.state(t);
      lane.bars?.forEach(([a, b], k) => { marks[k].style.width = share(clamp(t - a, 0, b - a)); });
      lane.dots?.forEach((a, k) => marks[k].classList.toggle('on', t >= a));
    }
    const [, text] = LOG.findLast(([m]) => t >= m);
    $('.log time').textContent = time(t);
    $('.log span').textContent = text;
    input.value = t;
    input.setAttribute('aria-valuetext', `${time(t)}. ${text}`);
  }

  function follow() {
    const box = sky.getBoundingClientRect();
    if (box.top > innerHeight + 300 || box.bottom < -900) { taken = false; return; }
    if (!taken) show(Math.round(clamp((innerHeight * 0.72 - box.top) / (innerHeight * 0.72)) * NIGHT));
  }
  input.addEventListener('input', () => { taken = true; show(Number(input.value)); });
  addEventListener('scroll', follow, { passive: true });
  addEventListener('resize', () => show(Number(input.value), true));
  if (!still) root.addEventListener('pointermove', (e) => { stars.style.transform = `translate(${(0.5 - e.clientX / innerWidth) * 26}px, ${(0.5 - e.clientY / innerHeight) * 18}px)`; });
  new ResizeObserver(() => { clearText(); }).observe(root);
  show(0, true); follow();
}
