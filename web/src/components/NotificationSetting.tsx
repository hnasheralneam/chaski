import { useEffect, useState } from 'react';
import { Button } from '@mui/material';
import { api } from '../api';
import { chime, chimeOn, setChime } from '../lib/chime';
import { disablePush, enablePush, pushEnabled, pushProblem } from '../lib/push';
import { SettingGroup, SwitchRow } from './SettingRows';

/** Applies at once and only to this browser, unlike the settings around it. */
export function NotificationSetting({ onError }: { onError: (e: unknown) => void }) {
  const [on, setOn] = useState(false);
  const [busy, setBusy] = useState(false);
  const [sound, setSound] = useState(chimeOn);
  const problem = pushProblem();
  useEffect(() => { pushEnabled().then(setOn, () => setOn(false)); }, []);

  const toggle = async (next: boolean) => {
    setBusy(true);
    try {
      await (next ? enablePush() : disablePush());
      setOn(next);
    } catch (e) {
      onError(e);
    }
    setBusy(false);
  };

  const toggleSound = (next: boolean) => {
    setChime(next);
    setSound(next);
    if (next) chime();
  };

  return (
    <SettingGroup>
      <SwitchRow title="Play a sound when Chaski needs my approval" hint="While Chaski is open in this browser." checked={sound} onChange={toggleSound} />
      <SwitchRow
        title="Notify me in this browser" hint={problem || 'When Chaski needs your approval, or finishes something while you are elsewhere.'}
        checked={on} disabled={busy || Boolean(problem)} onChange={(next) => void toggle(next)}
      >
        {on && <Button size="small" variant="tonal" onClick={() => api.pushTest().catch(onError)}>Send a test</Button>}
      </SwitchRow>
    </SettingGroup>
  );
}
