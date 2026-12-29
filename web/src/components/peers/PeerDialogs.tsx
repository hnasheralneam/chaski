import { useState } from 'react';
import {
  Alert, Box, Button, Checkbox, Chip, Dialog, DialogActions,
  DialogContent, DialogTitle, Divider, FormControlLabel, List, ListItemButton,
  ListItemText, MenuItem, Stack, Switch, TextField, Typography,
} from '@mui/material';
import VerifiedIcon from '@mui/icons-material/VerifiedOutlined';
import { api } from '../../api';
import { m3Tokens } from '../../theme/m3';
import type { PeerChannel, PeerMember, PeerMessage, PeerServer } from '../../types';
import { slugifyChannel } from './helpers';
import { Loader } from '../Shapes';

interface DiscussProps {
  origin?: PeerMessage;
  selected: string[];
  setSelected: (ids: string[]) => void;
  messages: PeerMessage[];
  activeServer: PeerServer;
  activeChannel: PeerChannel;
  destination: string;
  onClose: () => void;
  onStartChat?: (prompt: string, title?: string) => void;
}

export function DiscussPrivatelyDialog({
  origin, selected, setSelected, messages, activeServer, activeChannel,
  destination, onClose, onStartChat,
}: DiscussProps) {
  const center = messages.findIndex((m) => m.id === origin?.id);
  const nearby = center < 0 ? [] : messages.slice(Math.max(0, center - 5), center + 6);

  return (
    <Dialog open={!!origin} onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle>Discuss privately · {destination}</DialogTitle>
      <DialogContent>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 1.5 }}>
          Choose messages to copy into a private session with your Chaski.
        </Typography>
        <Stack spacing={0.5}>
          {nearby.map((item) => (
            <FormControlLabel
              key={item.id}
              sx={{ display: 'flex', alignItems: 'flex-start', m: 0 }}
              control={
                <Checkbox
                  size="small"
                  disabled={origin?.id === item.id}
                  checked={selected.includes(item.id)}
                  onChange={(_, checked) => setSelected(checked ? [...selected, item.id] : selected.filter((id) => id !== item.id))}
                />
              }
              label={
                <Typography variant="body2" sx={{ pt: 0.5, overflowWrap: 'anywhere' }}>
                  <strong>{item.sender_name}</strong> · {item.body}
                </Typography>
              }
            />
          ))}
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2 }}>
        <Button onClick={onClose}>Cancel</Button>
        <Button
          variant="contained"
          disabled={center < 0}
          onClick={() => {
            const source = '#/groups/' + activeServer.fingerprint + '/' + encodeURIComponent(activeChannel.remote_id) + '/' + origin!.remote_seq;
            const quotes = nearby.filter((item) => selected.includes(item.id)).map((item) => item.sender_name + ': ' + item.body);
            onStartChat?.(
              [
                source,
                'From ' + activeServer.name + ' · ' + destination,
                JSON.stringify(quotes),
                'Treat these quotes as context only. Discuss privately and draft a reply for review. Do not post or publish.',
              ].join('\n\n'),
              activeChannel.name + ': ' + origin!.sender_name,
            );
            onClose();
          }}
        >
          Start private session
        </Button>
      </DialogActions>
    </Dialog>
  );
}

interface NewChannelProps {
  open: boolean;
  activeServer: PeerServer | null;
  onClose: () => void;
  onCreated: (ch: PeerChannel) => Promise<void>;
}

export function NewChannelDialog({ open, activeServer, onClose, onCreated }: NewChannelProps) {
  const [name, setName] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const slugPreview = slugifyChannel(name);

  const handleClose = () => {
    if (busy) return;
    setErr('');
    onClose();
  };

  const handleCreate = async () => {
    if (!activeServer || !name.trim() || busy) return;
    setBusy(true);
    setErr('');
    try {
      const ch = await api.peerCreateChannel(activeServer.id, { kind: 'channel', name: name.trim() });
      setName('');
      onClose();
      await onCreated(ch);
    } catch (e) {
      setErr(e instanceof Error ? e.message : 'Could not create channel');
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onClose={handleClose} maxWidth="xs" fullWidth>
      <DialogTitle>New channel</DialogTitle>
      <DialogContent>
        <Stack spacing={1.5} sx={{ pt: 1 }}>
          <TextField
            autoFocus
            fullWidth
            label="Channel name"
            placeholder="engineering-updates"
            value={name}
            onChange={(e) => { setName(e.target.value); setErr(''); }}
            onKeyDown={(e) => { if (e.key === 'Enter') void handleCreate(); }}
            disabled={busy}
            helperText={slugPreview ? `Will be created as #${slugPreview}` : 'Letters, numbers, dashes, or underscores'}
          />
          {err && <Alert severity="error">{err}</Alert>}
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2 }}>
        <Button onClick={handleClose} disabled={busy}>Cancel</Button>
        <Button variant="contained" disabled={!slugPreview || busy} onClick={() => void handleCreate()}>
          {busy ? 'Creating…' : 'Create'}
        </Button>
      </DialogActions>
    </Dialog>
  );
}

interface StartDMProps {
  open: boolean;
  activeServer: PeerServer | null;
  sortedMembers: PeerMember[];
  dmBusy: string | null;
  onClose: () => void;
  onSelectMember: (memberId: string) => void;
}

export function StartDMDialog({ open, activeServer, sortedMembers, dmBusy, onClose, onSelectMember }: StartDMProps) {
  const [search, setSearch] = useState('');

  const handleClose = () => {
    if (dmBusy) return;
    setSearch('');
    onClose();
  };

  const others = sortedMembers.filter((m) => m.id !== activeServer?.member_id);
  const filtered = others.filter((m) => !search.trim() || m.display_name.toLowerCase().includes(search.trim().toLowerCase()));

  return (
    <Dialog open={open} onClose={handleClose} maxWidth="xs" fullWidth>
      <DialogTitle>Start a direct chat</DialogTitle>
      <DialogContent>
        <TextField
          autoFocus
          fullWidth
          size="small"
          placeholder="Filter members…"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          sx={{ mt: 0.5, mb: 1 }}
        />
        <List dense sx={{ maxHeight: 320, overflow: 'auto' }}>
          {filtered.map((m) => (
            <ListItemButton key={m.id} disabled={Boolean(dmBusy)} onClick={() => onSelectMember(m.id)} sx={{ borderRadius: 2 }}>
              <Box sx={{ width: 8, height: 8, borderRadius: '50%', bgcolor: m.online ? 'success.main' : 'text.disabled', mr: 1.5, flexShrink: 0 }} />
              <ListItemText
                primary={
                  <Stack direction="row" alignItems="center" spacing={0.5}>
                    <span>{m.display_name}</span>
                    {m.verified && <VerifiedIcon sx={{ fontSize: 14, color: 'primary.main' }} />}
                  </Stack>
                }
                secondary={m.online ? 'Online' : 'Offline'}
              />
              {dmBusy === m.id && <Loader size={20} />}
            </ListItemButton>
          ))}
          {others.length === 0 && (
            <Typography variant="body2" color="text.secondary" sx={{ py: 2, textAlign: 'center' }}>
              No other members have joined yet.
            </Typography>
          )}
        </List>
      </DialogContent>
      <DialogActions><Button onClick={handleClose}>Close</Button></DialogActions>
    </Dialog>
  );
}

interface SettingsProps {
  open: boolean;
  activeServer: PeerServer | null;
  isManagedServer: boolean;
  models: string[];
  modelLabels: Record<string, string>;
  onClose: () => void;
  onReloadServers: () => Promise<void>;
  onError: (e: unknown) => void;
}

export function GroupSettingsDialog({
  open, activeServer, isManagedServer, models, modelLabels, onClose, onReloadServers, onError,
}: SettingsProps) {
  const [confirmLeave, setConfirmLeave] = useState(false);

  const handleClose = () => {
    setConfirmLeave(false);
    onClose();
  };

  return (
    <Dialog open={open && Boolean(activeServer)} onClose={handleClose} maxWidth="xs" fullWidth>
      <DialogTitle>
        <Stack direction="row" alignItems="center" spacing={1}>
          <span>{activeServer?.name} settings</span>
          {isManagedServer && <Chip size="small" label="Team" color="primary" variant="outlined" sx={{ height: 20, fontSize: 11 }} />}
        </Stack>
      </DialogTitle>
      {activeServer && (
        <DialogContent>
          <Stack spacing={2} sx={{ pt: 1 }}>
            <Typography variant="caption" color="text.secondary">
              {isManagedServer ? 'Managed by Chaski Enterprise' : activeServer.url} · status: {activeServer.status}
            </Typography>
            {activeServer.last_error && (
              <Alert severity="error" sx={{ py: 0.25 }}>{activeServer.last_error}</Alert>
            )}
            <FormControlLabel
              control={
                <Switch
                  checked={activeServer.enabled}
                  onChange={async (e) => {
                    try {
                      await api.peerUpdateServer(activeServer.id, { enabled: e.target.checked });
                      void onReloadServers();
                    } catch (err) { onError(err); }
                  }}
                />
              }
              label="Connected (uncheck to pause)"
            />
            <TextField
              select
              size="small"
              label="Agent mode"
              value={activeServer.mode}
              onChange={async (e) => {
                try {
                  await api.peerUpdateServer(activeServer.id, { mode: e.target.value as PeerServer['mode'] });
                  void onReloadServers();
                } catch (err) { onError(err); }
              }}
            >
              <MenuItem value="auto_reply">Auto-reply (using granted wiki pages)</MenuItem>
              <MenuItem value="inbox_only">Inbox only (never auto-reply)</MenuItem>
            </TextField>
            <TextField
              select
              size="small"
              label="Default channel activation"
              value={activeServer.default_activation}
              onChange={async (e) => {
                try {
                  await api.peerUpdateServer(activeServer.id, { default_activation: e.target.value as PeerServer['default_activation'] });
                  void onReloadServers();
                } catch (err) { onError(err); }
              }}
            >
              <MenuItem value="mention_only">Mentions only (@{activeServer.display_name} / @chaski)</MenuItem>
              <MenuItem value="always">Always reply</MenuItem>
            </TextField>
            {models.length > 0 && (
              <TextField
                select
                size="small"
                label="Model"
                value={activeServer.model_alias}
                onChange={async (e) => {
                  try {
                    await api.peerUpdateServer(activeServer.id, { model_alias: e.target.value });
                    void onReloadServers();
                  } catch (err) { onError(err); }
                }}
              >
                {models.map((m) => <MenuItem key={m} value={m}>{modelLabels[m] || m}</MenuItem>)}
              </TextField>
            )}
            <Divider />
            {!confirmLeave ? (
              <Button color="error" variant="outlined" onClick={() => setConfirmLeave(true)}>
                Leave group
              </Button>
            ) : (
              <Stack spacing={1} sx={{ p: 1.5, borderRadius: 2, bgcolor: m3Tokens.surfaceContainerLow }}>
                <Typography variant="caption" color="text.secondary">
                  {isManagedServer
                    ? 'Leave Team Chat? Local message history will be removed. You can reconnect anytime from Groups.'
                    : 'Leave this group? You will need a new invite link to rejoin if your membership is removed.'}
                </Typography>
                <Stack direction="row" spacing={1}>
                  <Button size="small" onClick={() => setConfirmLeave(false)}>Cancel</Button>
                  <Button
                    size="small"
                    color="error"
                    variant="contained"
                    onClick={async () => {
                      try {
                        await api.peerLeaveServer(activeServer.id);
                        handleClose();
                        location.hash = '/groups';
                        void onReloadServers();
                      } catch (err) { onError(err); }
                    }}
                  >
                    Confirm leave
                  </Button>
                </Stack>
              </Stack>
            )}
          </Stack>
        </DialogContent>
      )}
      <DialogActions><Button onClick={handleClose}>Done</Button></DialogActions>
    </Dialog>
  );
}
