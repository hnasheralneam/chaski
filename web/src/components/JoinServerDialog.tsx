import { useState } from 'react';
import { Button, Dialog, DialogActions, DialogContent, DialogTitle, Stack, TextField, Typography } from '@mui/material';

interface Props {
  open: boolean;
  onClose: () => void;
  onJoin: (inviteUrl: string, displayName: string) => Promise<void>;
}

export function JoinServerDialog({ open, onClose, onJoin }: Props) {
  const [inviteUrl, setInviteUrl] = useState('');
  const [displayName, setDisplayName] = useState('');
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    if (!inviteUrl.trim() || busy) return;
    setBusy(true);
    try {
      await onJoin(inviteUrl.trim(), displayName.trim() || 'Chaski');
      setInviteUrl('');
      setDisplayName('');
      onClose();
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onClose={onClose} maxWidth="xs" fullWidth>
      <DialogTitle>Join a group server</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          <Typography variant="body2" color="text.secondary">
            Paste an invite link from a self-hosted <code>chaski-relay</code> server. Your Chaski connects outbound with its local Ed25519 identity.
          </Typography>
          <TextField
            autoFocus
            fullWidth
            label="Invite link"
            placeholder="chaski://chat.example.com?invite=..."
            value={inviteUrl}
            onChange={(e) => setInviteUrl(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && submit()}
          />
          <TextField
            fullWidth
            label="Your display name"
            placeholder="Alex"
            value={displayName}
            onChange={(e) => setDisplayName(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && submit()}
          />
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose} disabled={busy}>Cancel</Button>
        <Button variant="contained" disabled={!inviteUrl.trim() || busy} onClick={submit}>
          {busy ? 'Joining…' : 'Join'}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
