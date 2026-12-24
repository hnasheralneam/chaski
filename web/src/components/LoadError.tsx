import { useState } from 'react';
import { Button, Stack, Typography } from '@mui/material';
import MissingIcon from '@mui/icons-material/SearchOff';
import OfflineIcon from '@mui/icons-material/CloudOffOutlined';
import type { LoadFailure } from '../hooks/useSessions';

interface Props {
  error: LoadFailure;
  onRetry: () => Promise<unknown>;
  onNew: () => void;
}

/** Takes the conversation's place when it cannot be opened. */
export function LoadError({ error, onRetry, onNew }: Props) {
  const [busy, setBusy] = useState(false);
  const Icon = error.missing ? MissingIcon : OfflineIcon;
  const retry = async () => {
    setBusy(true);
    await onRetry();
    setBusy(false);
  };
  return (
    <Stack role="alert" alignItems="center" justifyContent="center" spacing={1.5} sx={{ flex: 1, px: 3, pb: 8, textAlign: 'center' }}>
      <Icon sx={{ fontSize: 44, color: 'text.secondary' }} />
      <Typography variant="h5" component="p">{error.missing ? 'This session does not exist' : 'This session could not be loaded'}</Typography>
      <Typography variant="body2" color="text.secondary" sx={{ maxWidth: 420, overflowWrap: 'anywhere' }}>
        {error.missing ? 'It may have been deleted, or the link is incomplete.' : `${error.message}. Chaski keeps trying.`}
      </Typography>
      <Stack direction="row" spacing={1} sx={{ pt: 1 }}>
        {!error.missing && <Button variant="contained" disabled={busy} onClick={retry}>Try again</Button>}
        <Button variant={error.missing ? 'contained' : 'text'} onClick={onNew}>New session</Button>
      </Stack>
    </Stack>
  );
}
