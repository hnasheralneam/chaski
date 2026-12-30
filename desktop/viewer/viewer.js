import RFB from '@novnc/novnc';

const $ = (id) => document.getElementById(id);
const chaski = window.chaski;
let rfb = null;
let ticket = '';
let mine = false;
let fit = true;
let keysOpen = false;
let wait = 1000;
let retryTimer = null;
let connecting = false;

const isTouch = 'ontouchstart' in window || navigator.maxTouchPoints > 0;
const isCoarsePointer = () =>
  typeof window.matchMedia === 'function'
    ? window.matchMedia('(pointer: coarse)').matches
    : isTouch;

// X11 keysyms for special keys sent via rfb.sendKey(keysym, code, down).
const KEYSYMS = {
  ctrl: 0xffe3,
  alt: 0xffe9,
  shift: 0xffe1,
  Escape: 0xff1b,
  Tab: 0xff09,
  Return: 0xff0d,
  BackSpace: 0xff08,
  Delete: 0xffff,
  Left: 0xff51,
  Up: 0xff52,
  Down: 0xff54,
  Right: 0xff53,
};

const mods = { ctrl: false, alt: false, shift: false };

function show(status, help = '') {
  $('status').textContent = status;
  $('empty').textContent = help;
  $('empty').hidden = !help;
}

function releaseMods() {
  for (const name of Object.keys(mods)) {
    if (mods[name]) {
      mods[name] = false;
      rfb?.sendKey(KEYSYMS[name], null, false);
    }
    const btn = document.querySelector(`#keys [data-mod="${name}"]`);
    if (btn) btn.setAttribute('aria-pressed', 'false');
  }
}

function updateZoomUI() {
  $('zoom').textContent = fit ? '1:1' : 'Fit';
  $('zoom').setAttribute('aria-pressed', String(!fit));
  $('screen').classList.toggle('zoomed', !fit);
  if (rfb) {
    rfb.scaleViewport = fit;
    rfb.clipViewport = false;
  }
}

function updateRotateUI() {
  const showRotate = Boolean(rfb && isCoarsePointer() && window.innerHeight > window.innerWidth);
  $('rotate').hidden = !showRotate;
  if (!showRotate) $('rotate-hint').removeAttribute('data-show');
}

function updateToolbar() {
  const showBar = Boolean(rfb && mine && keysOpen);
  $('keys').hidden = !showBar;
  $('kbd').setAttribute('aria-pressed', String(showBar));
}

function setMine(on) {
  mine = on;
  document.body.classList.toggle('mine', on);
  $('control').textContent = on ? 'Give back control' : 'Take control';
  $('kbd').hidden = !rfb || !on;
  if (!on) {
    releaseMods();
    keysOpen = false;
  } else if (isCoarsePointer()) {
    keysOpen = true;
  }
  updateToolbar();
  if (rfb) {
    rfb.viewOnly = !on;
    if (on) rfb.focus();
  }
  if (rfb) show(on ? 'You have control. The agent waits and cannot see the desktop.' : 'Watching');
}

function gone() {
  releaseMods();
  rfb = null;
  connecting = false;
  $('screen').hidden = true;
  $('control').hidden = true;
  $('zoom').hidden = true;
  $('kbd').hidden = true;
  $('keys').hidden = true;
  updateRotateUI();
  setMine(false);
}

function clearRetry() {
  if (retryTimer !== null) {
    clearTimeout(retryTimer);
    retryTimer = null;
  }
}

function again(status, help) {
  show(status, help);
  clearRetry();
  retryTimer = setTimeout(() => {
    retryTimer = null;
    void connect();
  }, wait);
  wait = Math.min(wait * 1.5, 15000);
}

async function connect() {
  if (rfb || connecting) return;
  clearRetry();
  const proxy = chaski.vncProxy || '';
  const address = chaski.network[0];
  if (!proxy && !address) {
    show('Not connected', 'Approve this plugin’s access on the Tools page to see the desktop. If nothing is waiting there, set DESKTOP_URL, DESKTOP_VIEW_URL, and DESKTOP_TOKEN in .env.');
    return;
  }
  connecting = true;
  try {
    ticket = (await chaski.call('desktop_ticket')).ticket;
  } catch {
    connecting = false;
    again('Waiting for the desktop…', 'It may still be downloading or starting. This page connects by itself.');
    return;
  }
  const wsUrl = proxy
    ? `${proxy}?ticket=${encodeURIComponent(ticket)}`
    : `${address}/vnc?ticket=${encodeURIComponent(ticket)}`;
  $('screen').hidden = false;
  let session;
  try {
    session = new RFB($('screen'), wsUrl, { wsProtocols: ['binary'] });
  } catch (err) {
    connecting = false;
    $('screen').hidden = true;
    show('Could not connect', err && err.message ? err.message : `Failed to open live view at ${proxy || address}.`);
    return;
  }
  session.scaleViewport = fit;
  session.clipViewport = false;
  session.viewOnly = true;
  session.background = '#000';
  let connected = false;
  session.addEventListener('connect', () => {
    connected = true;
    connecting = false;
    wait = 1000;
    rfb = session;
    $('control').hidden = false;
    $('zoom').hidden = false;
    updateZoomUI();
    updateRotateUI();
    setMine(false);
  });
  session.addEventListener('disconnect', () => {
    connecting = false;
    gone();
    const help = connected
      ? ''
      : proxy
        ? 'The desktop runs, but Chaski could not reach its live view. Check DESKTOP_URL and DESKTOP_VIEW_URL.'
        : `The desktop runs, but this browser cannot reach ${address}. From another machine, DESKTOP_VIEW_URL must name an address that works there.`;
    again('Reconnecting…', help);
  });
}

$('control').addEventListener('click', async () => {
  const on = !mine;
  const activeTicket = ticket;
  $('control').disabled = true;
  try {
    await chaski.call('desktop_control', { ticket: activeTicket, on });
    if (rfb && ticket === activeTicket) {
      setMine(on);
    }
  } catch (e) {
    chaski.toast(e.message);
  }
  $('control').disabled = false;
});

$('zoom').addEventListener('click', () => {
  fit = !fit;
  updateZoomUI();
});

$('kbd').addEventListener('click', () => {
  if (!rfb || !mine) return;
  keysOpen = !keysOpen;
  updateToolbar();
  if (keysOpen) rfb.focus();
});

$('rotate').addEventListener('click', async () => {
  try {
    if (screen.orientation?.lock) {
      await screen.orientation.lock('landscape');
      $('rotate-hint').removeAttribute('data-show');
      return;
    }
  } catch { /* fall through to hint */ }
  const showHint = $('rotate-hint').getAttribute('data-show') !== '1';
  if (showHint) $('rotate-hint').setAttribute('data-show', '1');
  else $('rotate-hint').removeAttribute('data-show');
});

$('keys').addEventListener('click', (e) => {
  const btn = e.target.closest('button');
  if (!btn || !rfb || !mine) return;

  const mod = btn.dataset.mod;
  if (mod && KEYSYMS[mod]) {
    mods[mod] = !mods[mod];
    btn.setAttribute('aria-pressed', String(mods[mod]));
    rfb.sendKey(KEYSYMS[mod], null, mods[mod]);
    rfb.focus();
    return;
  }

  const key = btn.dataset.key;
  if (key && KEYSYMS[key]) {
    rfb.sendKey(KEYSYMS[key], null, true);
    rfb.sendKey(KEYSYMS[key], null, false);
    releaseMods();
    rfb.focus();
    return;
  }

  if (btn.id === 'cad') {
    releaseMods();
    rfb.sendCtrlAltDel();
    rfb.focus();
    return;
  }

  if (btn.id === 'osk') {
    rfb.focus();
  }
});

// Tap-to-focus on touch devices: tapping the canvas raises the OSK without interfering with panning.
let downPos = null;
$('screen').addEventListener('pointerdown', (e) => {
  if (e.pointerType === 'touch') downPos = { x: e.clientX, y: e.clientY };
});
$('screen').addEventListener('pointerup', (e) => {
  if (e.pointerType !== 'touch' || !downPos) return;
  const dist = Math.hypot(e.clientX - downPos.x, e.clientY - downPos.y);
  downPos = null;
  if (dist < 10 && rfb && mine) {
    rfb.focus();
  }
});

window.addEventListener('resize', updateRotateUI);
window.addEventListener('orientationchange', updateRotateUI);

// Reconnect immediately when waking the phone or returning to this tab.
document.addEventListener('visibilitychange', () => {
  if (document.visibilityState === 'visible' && !rfb && !connecting) {
    wait = 1000;
    clearRetry();
    void connect();
  }
});

connect();
