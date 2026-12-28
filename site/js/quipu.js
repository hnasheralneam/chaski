import { tools } from './tools.js';
import { still, clamp, lerp } from './shapes.js';

const COLORS = ['#006A64', '#FFF6E0', '#C8254B', '#402D00', '#E2571A', '#00433F', '#FFF6E0', '#006A64', '#8E1838'];
const POINTS = 13;
const REACH = 62;

/** Knots at their place along a cord: one group per digit of the number, highest on top, as on a real quipu. */
function knots(number, gap) {
  const out = [];
  let at = 26;
  for (const digit of String(number)) {
    for (let i = 0; i < Number(digit); i++) out.push((at += gap));
    at += gap * 2.6;
  }
  return { at: out, end: at };
}

export function quipu(root) {
  const canvas = root.querySelector('canvas');
  const ctx = canvas.getContext('2d');
  const tag = root.querySelector('.tag');
  const start = root.querySelector('#thread-start');
  root.querySelector('ul').innerHTML = tools.map(([n, , what]) => `<li>${n}: ${what}</li>`).join('');

  let w = 0, h = 0, thick = 6, cords = [], main, sag = 0, sagSpeed = 0, active = null, held = null, touch = false, lastScroll = scrollY;
  const pointer = { x: -999, y: -999, vx: 0, vy: 0 };

  const mainY = (u) => lerp(main.y0, main.y1, u) + (main.sag + sag) * 4 * u * (1 - u);
  const mainX = (u) => lerp(main.x0, main.x1, u);

  function layout() {
    const box = root.getBoundingClientRect();
    if (box.width === w && box.height === h) return;
    w = box.width; h = box.height;
    const dpr = Math.min(devicePixelRatio || 1, 2);
    canvas.width = w * dpr; canvas.height = h * dpr;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.lineCap = ctx.lineJoin = 'round';
    thick = w < 700 ? 4.2 : 6.5;
    main = { x0: -20, y0: 6, x1: start.offsetLeft, y1: start.offsetTop, sag: clamp(w * 0.03, 14, 42) };
    const first = w < 700 ? 16 : w * 0.05, last = main.x1 - (w < 700 ? 12 : 44);
    cords = tools.map(([name, bytes, what], i) => {
      const u = (lerp(first, last, i / (tools.length - 1)) - main.x0) / (main.x1 - main.x0);
      const room = h - mainY(u) - 26;
      const tied = knots(bytes, thick * 1.18);
      const length = Math.min(room, Math.max(tied.end + 14, room * (0.66 + 0.3 * Math.abs(Math.sin(i * 2.4 + 1)))));
      const seg = length / (POINTS - 1);
      const p = Array.from({ length: POINTS }, (_, k) => ({ x: mainX(u), y: mainY(u) + k * seg, px: mainX(u), py: mainY(u) + k * seg }));
      return { name, bytes, what, u, seg, length, p, color: COLORS[i % COLORS.length], knots: tied.at.filter((k) => k < length - 8), phase: i * 0.55 };
    });
    active = held = null; tag.hidden = true;
    draw();
  }

  function step(time) {
    const dy = clamp(scrollY - lastScroll, -60, 60);
    lastScroll = scrollY;
    sagSpeed = (sagSpeed - sag * 0.09 - dy * 0.09) * 0.88;
    sag = clamp(sag + sagSpeed, -main.sag, 40);
    const speed = Math.hypot(pointer.vx, pointer.vy);
    for (const c of cords) {
      const breeze = Math.sin(time / 1300 + c.phase) * 0.012 + Math.sin(time / 610 + c.phase * 2) * 0.006;
      c.p[0].x = mainX(c.u); c.p[0].y = mainY(c.u);
      for (let k = 1; k < POINTS; k++) {
        const q = c.p[k];
        const vx = (q.x - q.px) * 0.982, vy = (q.y - q.py) * 0.982;
        q.px = q.x; q.py = q.y;
        q.x += vx + breeze + dy * 0.006 * Math.sin(c.phase * 3);
        q.y += vy + 0.42;
        if (speed > 0.5 && !held) {
          const d = Math.hypot(q.x - pointer.x, q.y - pointer.y);
          if (d < REACH) { const f = (1 - d / REACH) * 0.16; q.x += pointer.vx * f; q.y += pointer.vy * f * 0.4; }
        }
      }
      for (let n = 0; n < 9; n++) {
        if (held?.cord === c) {
          const top = c.p[0], reach = held.k * c.seg * 1.12;
          const dx = pointer.x - top.x, dy2 = pointer.y - top.y, d = Math.hypot(dx, dy2) || 1, s = Math.min(1, reach / d);
          c.p[held.k].x = top.x + dx * s; c.p[held.k].y = top.y + dy2 * s;
        }
        for (let k = 1; k < POINTS; k++) {
          const a = c.p[k - 1], b = c.p[k];
          const dx = b.x - a.x, dy2 = b.y - a.y, d = Math.hypot(dx, dy2) || 1, off = (d - c.seg) / d;
          const share = k === 1 ? 0 : 0.5;
          a.x += dx * off * share; a.y += dy2 * off * share;
          b.x -= dx * off * (1 - share); b.y -= dy2 * off * (1 - share);
        }
      }
    }
    pointer.vx *= 0.8; pointer.vy *= 0.8;
  }

  function trace(p) {
    ctx.beginPath();
    ctx.moveTo(p[0].x, p[0].y);
    for (let k = 1; k < p.length - 1; k++) ctx.quadraticCurveTo(p[k].x, p[k].y, (p[k].x + p[k + 1].x) / 2, (p[k].y + p[k + 1].y) / 2);
    ctx.lineTo(p.at(-1).x, p.at(-1).y);
  }

  function rope(p, color, width) {
    trace(p);
    ctx.strokeStyle = color; ctx.lineWidth = width; ctx.stroke();
    // Short dashes across the cord read as twisted plies.
    ctx.lineCap = 'butt'; ctx.setLineDash([1.6, 3.4]);
    ctx.strokeStyle = color === '#FFF6E0' ? 'rgb(150 100 0 / .35)' : 'rgb(255 255 255 / .22)';
    ctx.lineWidth = width * 0.8; ctx.stroke();
    ctx.setLineDash([]); ctx.lineCap = 'round';
  }

  function draw() {
    ctx.clearRect(0, 0, w, h);
    const line = Array.from({ length: 41 }, (_, i) => ({ x: mainX(i / 40), y: mainY(i / 40) }));
    ctx.save();
    ctx.translate(9, 13);
    ctx.strokeStyle = 'rgb(140 85 0 / .16)'; ctx.lineWidth = thick;
    for (const c of cords) { trace(c.p); ctx.stroke(); }
    trace(line); ctx.stroke();
    ctx.restore();

    for (const c of cords) {
      const width = c === active ? thick * 1.5 : thick;
      rope(c.p, c.color, width);
      const [a, b] = c.p.slice(-2), tilt = Math.atan2(b.y - a.y, b.x - a.x);
      ctx.strokeStyle = c.color; ctx.lineWidth = 1.6;
      for (const spread of [-0.5, 0, 0.5]) {
        ctx.beginPath(); ctx.moveTo(b.x, b.y);
        ctx.lineTo(b.x + Math.cos(tilt + spread) * 12, b.y + Math.sin(tilt + spread) * 12); ctx.stroke();
      }
      for (const at of c.knots) {
        const k = Math.min(POINTS - 2, Math.floor(at / c.seg)), f = at / c.seg - k;
        const p = c.p[k], q = c.p[k + 1];
        ctx.save();
        ctx.translate(lerp(p.x, q.x, f), lerp(p.y, q.y, f));
        ctx.rotate(Math.atan2(q.y - p.y, q.x - p.x) - Math.PI / 2 + 0.22);
        ctx.beginPath(); ctx.ellipse(0, 0, width * 0.98, thick * 0.56, 0, 0, 7);
        ctx.fillStyle = c.color; ctx.fill();
        ctx.strokeStyle = c.color === '#FFF6E0' ? 'rgb(150 100 0 / .6)' : 'rgb(255 255 255 / .38)';
        ctx.lineWidth = 0.9; ctx.stroke();
        ctx.restore();
      }
    }
    rope(line, '#C8254B', thick * 1.5);
    if (active) placeTag();
  }

  let tagHalf = 0, tagHigh = 0;
  function placeTag() {
    const end = active.p.at(-1), half = tagHalf || tag.offsetWidth / 2;
    const x = clamp(end.x, half + 10, w - half - 10), high = tagHigh || tag.offsetHeight;
    // Above a finger, which would hide it; otherwise at the cord's end, if that is on screen.
    const y = touch ? Math.max(pointer.y - high - 34, 4 - high) : Math.min(end.y + 14, h - 14, innerHeight - root.getBoundingClientRect().top - high - 12);
    tag.style.transform = `translate(${x - half}px, ${y}px)`;
  }

  function nearest(limit) {
    let best = null, near = limit;
    for (const c of cords) for (let k = 1; k < POINTS; k++) {
      const d = Math.hypot(c.p[k].x - pointer.x, c.p[k].y - pointer.y);
      if (d < near) { near = d; best = { cord: c, k }; }
    }
    return best;
  }

  function select(cord) {
    if (cord === active) return;
    active = cord; tag.hidden = !cord;
    if (cord) {
      tag.firstChild.textContent = `${cord.name}, ${cord.bytes} bytes`;
      tag.lastChild.textContent = cord.what;
      tagHalf = tag.offsetWidth / 2;
      tagHigh = tag.offsetHeight;
    } else {
      tagHalf = 0;
      tagHigh = 0;
    }
    if (still) draw();
  }

  function track(e, jump) {
    const box = canvas.getBoundingClientRect(), x = e.clientX - box.left, y = e.clientY - box.top;
    if (!jump && pointer.x > -900) { pointer.vx = clamp(x - pointer.x, -50, 50); pointer.vy = clamp(y - pointer.y, -50, 50); }
    pointer.x = x; pointer.y = y;
  }
  canvas.addEventListener('pointermove', (e) => { touch = e.pointerType !== 'mouse'; track(e); if (!held) select(nearest(24)?.cord ?? null); });
  canvas.addEventListener('pointerdown', (e) => {
    touch = e.pointerType !== 'mouse';
    track(e, true);
    const hit = nearest(34);
    select(hit?.cord ?? null);
    if (!hit || still) return;
    held = hit; canvas.setPointerCapture(e.pointerId); canvas.classList.add('held');
  });
  const release = () => { held = null; canvas.classList.remove('held'); };
  canvas.addEventListener('pointerup', release);
  canvas.addEventListener('pointercancel', release);
  canvas.addEventListener('pointerleave', (e) => { if (e.pointerType === 'mouse' && !held) select(null); if (!touch) pointer.x = -999; });

  // The simulation runs at 60 steps a second on any screen, and only while it can be seen.
  let frame = 0, before = 0, owed = 0;
  function tick(now) {
    owed = Math.min(owed + now - before, 50); before = now;
    let stepped = false;
    for (; owed >= 16; owed -= 16.667) { step(now); stepped = true; }
    if (stepped) draw();
    frame = requestAnimationFrame(tick);
  }
  new ResizeObserver(layout).observe(root);
  layout();
  if (!still) new IntersectionObserver(([e]) => {
    cancelAnimationFrame(frame);
    if (e.isIntersecting) { before = performance.now(); lastScroll = scrollY; frame = requestAnimationFrame(tick); }
  }).observe(root);
}
