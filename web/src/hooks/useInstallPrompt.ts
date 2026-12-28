import { useCallback, useEffect, useState } from 'react';

interface BeforeInstallPromptEvent extends Event {
  prompt: () => Promise<void>;
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>;
}

const DISMISS_KEY = 'chaski.installDismissed';

// Capture beforeinstallprompt at module load so fast navigations never miss it before React mounts.
let earlyPrompt: BeforeInstallPromptEvent | null = null;
if (typeof window !== 'undefined') {
  window.addEventListener('beforeinstallprompt', (e: Event) => {
    e.preventDefault();
    earlyPrompt = e as BeforeInstallPromptEvent;
  });
}

function detectStandalone(): boolean {
  if (typeof window === 'undefined') return false;
  return (
    window.matchMedia('(display-mode: standalone)').matches ||
    (navigator as { standalone?: boolean }).standalone === true
  );
}

function detectIosSafari(): boolean {
  if (typeof navigator === 'undefined') return false;
  const ua = navigator.userAgent;
  const isIos = /iPad|iPhone|iPod/.test(ua) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);
  const isSafari = /Safari/.test(ua) && !/CriOS|FxiOS|OPiOS|EdgiOS|Chrome/.test(ua);
  return isIos && isSafari;
}

export function useInstallPrompt() {
  const [deferred, setDeferred] = useState<BeforeInstallPromptEvent | null>(() => earlyPrompt);
  const [installed, setInstalled] = useState(detectStandalone);
  const [dismissed, setDismissed] = useState(() => {
    try { return localStorage.getItem(DISMISS_KEY) === '1'; } catch { return false; }
  });
  const isIos = !installed && detectIosSafari();
  const isSecureContext = typeof window === 'undefined' ? true : window.isSecureContext;

  useEffect(() => {
    if (earlyPrompt && !deferred) {
      setDeferred(earlyPrompt);
    }
    const mq = window.matchMedia('(display-mode: standalone)');
    const onChange = () => setInstalled(detectStandalone());
    const onBeforeInstall = (e: Event) => {
      e.preventDefault();
      earlyPrompt = e as BeforeInstallPromptEvent;
      setDeferred(earlyPrompt);
    };
    const onInstalled = () => {
      earlyPrompt = null;
      setDeferred(null);
      setInstalled(true);
    };
    mq.addEventListener('change', onChange);
    window.addEventListener('beforeinstallprompt', onBeforeInstall);
    window.addEventListener('appinstalled', onInstalled);
    return () => {
      mq.removeEventListener('change', onChange);
      window.removeEventListener('beforeinstallprompt', onBeforeInstall);
      window.removeEventListener('appinstalled', onInstalled);
    };
  }, []);

  const promptInstall = useCallback(async () => {
    const ev = deferred ?? earlyPrompt;
    if (!ev) return false;
    try {
      await ev.prompt();
      const { outcome } = await ev.userChoice;
      return outcome === 'accepted';
    } catch {
      return false;
    } finally {
      earlyPrompt = null;
      setDeferred(null);
    }
  }, [deferred]);

  const dismiss = useCallback(() => {
    setDismissed(true);
    try { localStorage.setItem(DISMISS_KEY, '1'); } catch { /* session only */ }
  }, []);

  return {
    canInstall: !installed && Boolean(deferred),
    isIos,
    isInstalled: installed,
    isSecureContext,
    dismissed,
    promptInstall,
    dismiss,
  };
}
