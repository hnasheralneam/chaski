import { useEffect, useState } from 'react';
import { Box, Button, Stack, Typography } from '@mui/material';
import { api } from '../api';
import { mono } from '../theme/m3';
import type { SavedCredential } from '../types';
import { ConfirmDialog } from './ConfirmDialog';

/** Lists saved credentials without their values, and removes them. */
export function CredentialsSetting({ version, onError }: { version: number; onError: (e: unknown) => void }) {
  const [list, setList] = useState<SavedCredential[]>();
  const [removing, setRemoving] = useState('');

  useEffect(() => {
    let current = true;
    api.credentials().then((r) => { if (current) setList(r.credentials); }).catch(onError);
    return () => { current = false; };
  }, [version, onError]);

  const remove = async (name: string) => {
    setRemoving('');
    try {
      await api.removeCredential(name);
      setList((prev) => prev?.filter((c) => c.name !== name));
    } catch (e) {
      onError(e);
    }
  };

  return (
    <Stack spacing={1.5}>
      {list?.length === 0 && <Typography variant="body2" color="text.secondary">None saved. Chaski asks for one when a task needs it.</Typography>}
      {list?.map((c) => (
        <Stack key={c.name} direction="row" alignItems="center" spacing={2}>
          <Box sx={{ flex: 1, minWidth: 0 }}>
            <Typography variant="body2" fontWeight={600}>{c.name}</Typography>
            <Typography variant="caption" color="text.secondary" sx={{ fontFamily: mono, overflowWrap: 'anywhere' }}>{c.fields.join(', ')}</Typography>
          </Box>
          <Button size="small" color="error" aria-label={`Remove ${c.name}`} onClick={() => setRemoving(c.name)}>Remove</Button>
        </Stack>
      ))}
      <ConfirmDialog
        open={Boolean(removing)}
        title={`Remove ${removing}?`}
        body="Its values are deleted from this server. Commands that are already running keep them until they end."
        confirmLabel="Remove"
        onConfirm={() => remove(removing)}
        onClose={() => setRemoving('')}
      />
    </Stack>
  );
}
