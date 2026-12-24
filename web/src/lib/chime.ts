const KEY = 'chaski-chime';
const LAST = 'chaski-chimed';

export function chimeOn(): boolean {
  try { return localStorage.getItem(KEY) !== 'off'; } catch { return true; }
}

export function setChime(on: boolean) {
  try { localStorage.setItem(KEY, on ? 'on' : 'off'); } catch { /* applies until the page closes */ }
}

let audio: AudioContext | undefined;

/** Two soft rising notes. Browsers stay silent until the page has been clicked or typed in once. */
export function chime() {
  try {
    audio ??= new AudioContext();
    const start = (ctx: AudioContext) => {
      [[659.25, 0], [987.77, 0.14]].forEach(([pitch, delay]) => {
        const at = ctx.currentTime + delay;
        const tone = ctx.createOscillator();
        const volume = ctx.createGain();
        tone.type = 'sine';
        tone.frequency.value = pitch;
        volume.gain.setValueAtTime(0, at);
        volume.gain.linearRampToValueAtTime(0.16, at + 0.02);
        volume.gain.exponentialRampToValueAtTime(0.0001, at + 0.7);
        tone.connect(volume).connect(ctx.destination);
        tone.start(at);
        tone.stop(at + 0.75);
      });
    };
    const ctx = audio;
    if (ctx.state === 'running') start(ctx);
    else void Promise.race([ctx.resume(), new Promise((_, no) => { setTimeout(no, 500); })]).then(() => start(ctx), () => undefined);
  } catch { /* no sound on this device */ }
}

/** Plays once per request, however many Chaski tabs are open. */
export function chimeFor(id: string) {
  if (!chimeOn()) return;
  try {
    if (localStorage.getItem(LAST) === id) return;
    localStorage.setItem(LAST, id);
  } catch { /* every tab plays */ }
  chime();
}
