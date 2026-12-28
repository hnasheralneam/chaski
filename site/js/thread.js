import { clamp, cookie, lerp, still } from './shapes.js';

const STEP = 8;

/** The cord that leaves the quipu and runs down the page, with a runner at the point the reader has reached. */
export function thread(main) {
  const root = main.querySelector('.thread'), svg = root.querySelector('svg'), runner = root.querySelector('.runner');
  const start = document.querySelector('#thread-start'), finish = document.querySelector('#finish'), done = finish.parentElement;
  const sections = [...main.querySelectorAll('[data-thread]')];
  runner.innerHTML = `<svg viewBox="0 0 100 100"><path d="${cookie()}" fill="#C8254B" stroke="#FFF3D6" stroke-width="3"/><use href="#mark"/></svg>`;
  let points = [], total = 0, line, at = 0, frame = 0;

  const spot = (el) => {
    const a = el.getBoundingClientRect(), b = main.getBoundingClientRect();
    return { x: a.left - b.left + a.width / 2, y: a.top - b.top + a.height / 2, top: a.top - b.top, bottom: a.bottom - b.top };
  };

  function build() {
    const width = main.clientWidth, edge = main.querySelector('.in').getBoundingClientRect().left;
    const small = width < 900, inset = small ? edge * 0.45 : edge - Math.min(58, edge * 0.5);
    const swing = small ? 80 : 140;
    const from = spot(start), to = spot(finish);
    // The cord keeps to a margin inside each section and changes sides across the seams.
    const stops = [from];
    for (const s of sections) {
      const { top, bottom } = spot(s), x = s.dataset.thread === 'left' ? inset : width - inset;
      stops.push({ x, y: Math.max(top + swing * 0.7, stops.at(-1).y + 40) }, { x, y: bottom - swing * 0.7 });
    }
    stops[stops.length - 1].y = to.y - 110;
    stops.push(to);

    points = []; total = 0;
    for (let i = 1; i < stops.length; i++) {
      const a = stops[i - 1], b = stops[i], n = Math.max(2, Math.ceil(Math.hypot(b.x - a.x, b.y - a.y) / STEP));
      for (let k = i === 1 ? 0 : 1; k <= n; k++) {
        // Leaves and arrives straight down, and runs almost level in between.
        const t = k / n, u = 1 - t, p = { x: lerp(a.x, b.x, t * t * (3 - 2 * t)), y: lerp(a.y, b.y, 2.7 * u * u * t + 0.3 * u * t * t + t ** 3) }, last = points.at(-1);
        if (last) total += Math.hypot(p.x - last.x, p.y - last.y);
        points.push({ ...p, at: total });
      }
    }
    const d = `M${points.map((p) => `${p.x.toFixed(1)} ${p.y.toFixed(1)}`).join('L')}`;
    svg.setAttribute('width', width); svg.setAttribute('height', main.clientHeight);
    svg.innerHTML = `<defs><pattern id="ply" width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(38)"><rect width="7" height="7" fill="#C8254B"/><rect width="7" height="2" fill="#E8758F"/></pattern></defs><path d="${d}" fill="none" stroke="url(#ply)" stroke-width="${small ? 5 : 8}" stroke-linejoin="round" stroke-dasharray="${total} ${total}"/>`;
    line = svg.querySelector('path');
    runner.style.setProperty('--r', small ? '24px' : '48px');
    at = goal();
    show();
  }

  /** How far along the cord the reader is. The runner starts high in the window and ends low, so it always arrives. */
  function goal() {
    if (!points.length) return 0;
    const read = clamp(scrollY / (document.documentElement.scrollHeight - innerHeight || 1));
    const y = scrollY + innerHeight * lerp(0.3, 1, read);
    let lo = 0, hi = points.length - 1;
    while (lo < hi) { const mid = (lo + hi) >> 1; if (points[mid].y < y) lo = mid + 1; else hi = mid; }
    return read > 0.997 ? total : points[lo].at;
  }

  function show() {
    if (!points.length || !line) return;
    let lo = 0, hi = points.length - 1;
    while (lo < hi) { const mid = (lo + hi) >> 1; if (points[mid].at < at) lo = mid + 1; else hi = mid; }
    const b = points[lo], a = points[Math.max(0, lo - 1)], f = b.at > a.at ? (at - a.at) / (b.at - a.at) : 0;
    line.style.strokeDashoffset = total - at;
    runner.style.transform = `translate(${lerp(a.x, b.x, f)}px, ${lerp(a.y, b.y, f)}px) rotate(${at / 3}deg) scale(${at < 4 ? 0.7 : 1})`;
    done.classList.toggle('on', at > total - 30);
  }

  function run() {
    const to = goal(), gap = to - at;
    at = still || Math.abs(gap) < 0.4 ? to : at + gap * 0.13;
    show();
    frame = at === to ? 0 : requestAnimationFrame(run);
  }
  addEventListener('scroll', () => { frame ||= requestAnimationFrame(run); }, { passive: true });
  build();
  new ResizeObserver(build).observe(main);
}
