import RFB from '@novnc/novnc';

const $ = (id) => document.getElementById(id);
const chaski = window.chaski;
let rfb = null;
let ticket = '';
let mine = false;
let wait = 1000;

function show(status, help = '') {
  $('status').textContent = status;
  $('empty').textContent = help;
  $('empty').hidden = !help;
}

function setMine(on) {
  mine = on;
  document.body.classList.toggle('mine', on);
  $('control').textContent = on ? 'Give back control' : 'Take control';
  if (rfb) {
    rfb.viewOnly = !on;
    if (on) rfb.focus();
  }
  if (rfb) show(on ? 'You have control. The agent waits and cannot see the desktop.' : 'Watching');
}

function gone() {
  rfb = null;
  $('screen').hidden = true;
  $('control').hidden = true;
  setMine(false);
}

function again(status, help) {
  show(status, help);
  setTimeout(connect, wait);
  wait = Math.min(wait * 1.5, 15000);
}

async function connect() {
  const address = chaski.network[0];
  if (!address) {
    show('Not connected', 'Approve this plugin’s access on the Tools page to see the desktop. If nothing is waiting there, set DESKTOP_URL, DESKTOP_VIEW_URL, and DESKTOP_TOKEN in .env.');
    return;
  }
  try {
    ticket = (await chaski.call('desktop_ticket')).ticket;
  } catch {
    again('Waiting for the desktop…', 'It may still be downloading or starting. This page connects by itself.');
    return;
  }
  $('screen').hidden = false;
  const session = new RFB($('screen'), `${address}/vnc?ticket=${encodeURIComponent(ticket)}`, { wsProtocols: ['binary'] });
  session.scaleViewport = true;
  session.viewOnly = true;
  session.background = '#000';
  let connected = false;
  session.addEventListener('connect', () => {
    connected = true;
    wait = 1000;
    rfb = session;
    $('control').hidden = false;
    setMine(false);
  });
  session.addEventListener('disconnect', () => {
    gone();
    again('Reconnecting…', connected ? '' : `The desktop runs, but this browser cannot reach ${address}. From another machine, DESKTOP_VIEW_URL must name an address that works there.`);
  });
}

$('control').addEventListener('click', async () => {
  const on = !mine;
  $('control').disabled = true;
  try {
    if (!on) setMine(false);
    await chaski.call('desktop_control', { ticket, on });
    if (on) setMine(true);
  } catch (e) {
    chaski.toast(e.message);
  }
  $('control').disabled = false;
});

connect();
