import { useState } from 'react';
import { Button, Dialog, DialogActions, DialogContent, DialogTitle, TextField, Typography } from '@mui/material';
import { api, UnauthorizedError } from '../api';

interface Props {
  open: boolean;
  onUnlocked: () => void;
}

export function AuthDialog({ open, onUnlocked }: Props) {
  const [token, setToken] = useState('');
  const [error, setError] = useState('');

  const submit = async () => {
    try {
      setError('');
      await api.login(token);
      setToken('');
      onUnlocked();
    } catch (e: any) {
      setError(e instanceof UnauthorizedError ? 'That token is not correct.' : e.message);
    }
  };

  return (
    <Dialog open={open} maxWidth="xs" fullWidth>
      <DialogTitle>Unlock Chaski</DialogTitle>
      <DialogContent>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
          Enter the configured access token to continue.
        </Typography>
        <TextField
          autoFocus
          fullWidth
          type="password"
          label="Access Token"
          value={token}
          onChange={(e) => setToken(e.target.value)}
          onKeyDown={(e) => e.key === 'Enter' && submit()}
          error={!!error}
          helperText={error}
        />
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2 }}>
        <Button variant="contained" onClick={submit} disabled={!token}>
          Unlock
        </Button>
      </DialogActions>
    </Dialog>
  );
}
