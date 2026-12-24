import { useEffect, useState } from 'react';
import { Button, FormControlLabel, Stack, Switch, Typography } from '@mui/material';
import { api } from '../api';
import { disablePush, enablePush, pushEnabled, pushProblem } from '../lib/push';

/** Applies at once and only to this browser, unlike the settings around it. */
export function NotificationSetting({ onError }: { onError: (e: unknown) => void }) {
  const [on, setOn] = useState(false);
  const [busy, setBusy] = useState(false);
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

  return (
    <Stack spacing={0.5} alignItems="flex-start">
      <Stack direction="row" alignItems="center">
        <FormControlLabel control={<Switch checked={on} disabled={busy || Boolean(problem)} onChange={(e) => toggle(e.target.checked)} />} label="Notify me in this browser" />
        {on && <Button size="small" onClick={() => api.pushTest().catch(onError)}>Send a test</Button>}
      </Stack>
      <Typography variant="caption" color="text.secondary">{problem || 'When Chaski needs your approval, or finishes something while you are elsewhere. Applies right away.'}</Typography>
    </Stack>
  );
}
