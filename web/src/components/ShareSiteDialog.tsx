import { useEffect, useMemo, useState } from 'react';
import {
  Autocomplete, Box, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, IconButton,
  Stack, Switch, TextField, ToggleButton, ToggleButtonGroup, Tooltip, Typography,
} from '@mui/material';
import ContentCopyIcon from '@mui/icons-material/ContentCopyOutlined';
import EditIcon from '@mui/icons-material/EditOutlined';
import GroupsIcon from '@mui/icons-material/GroupsOutlined';
import LinkIcon from '@mui/icons-material/Link';
import RevokeIcon from '@mui/icons-material/PersonRemoveOutlined';
import ViewIcon from '@mui/icons-material/VisibilityOutlined';
import { api } from '../api';
import { copyText } from '../lib/clipboard';
import { isPublic } from '../lib/sites';
import { m3Tokens, segmented } from '../theme/m3';
import type { PeerChannel, PeerServer, Site, SitePeerGrant } from '../types';
import { ConfirmDialog } from './ConfirmDialog';

type Mode = 'view' | 'edit';
interface Destination { channel: PeerChannel; server: PeerServer; label: string }

const channelLabel = (c: PeerChannel) => (c.kind === 'dm' ? c.peer_name || c.name : `#${c.name}`);

function grantLabel(g: SitePeerGrant, destinations: Destination[]): string {
  if (g.scope_type === 'server') return 'Everyone';
  const found = destinations.find(({ channel, server }) => server.id === g.server_id
    && (g.scope_type === 'user' ? channel.kind === 'dm' && channel.peer_member_id === g.scope_id : channel.remote_id === g.scope_id));
  return found?.label ?? (g.scope_type === 'user' ? 'A member' : 'A channel');
}

const section = { p: 2, borderRadius: '20px', bgcolor: m3Tokens.surfaceContainerLow } as const;

interface Props {
  open: boolean;
  site: Site;
  onClose: () => void;
  onUpdated: (s: Site) => void;
  onToast: (msg: string) => void;
  onError: (e: unknown) => void;
}

export function ShareSiteDialog({ open, site, onClose, onUpdated, onToast, onError }: Props) {
  const [destinations, setDestinations] = useState<Destination[] | null>(null);
  const [failed, setFailed] = useState(false);
  const [target, setTarget] = useState<Destination | null>(null);
  const hosted = site.cloud_sharing_enabled;
  const [chosenMode, setMode] = useState<Mode>('view');
  const mode = hosted ? chosenMode : 'edit';
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const [confirming, setConfirming] = useState(false);

  useEffect(() => {
    if (!open) return;
    let live = true;
    setFailed(false);
    void (async () => {
      const servers = (await api.peerServers()).servers ?? [];
      const lists = await Promise.allSettled(servers.map((s) => api.peerChannels(s.id)));
      if (!live) return;
      setDestinations(lists.flatMap((r, i) => (r.status === 'fulfilled' ? (r.value.channels ?? []).map((channel) => ({ channel, server: servers[i], label: channelLabel(channel) })) : [])));
      setFailed(lists.some((r) => r.status === 'rejected'));
    })().catch(() => { if (live) { setDestinations([]); setFailed(true); } });
    return () => { live = false; };
  }, [open]);

  const grants = useMemo(() => (site.grants ?? []).map((g) => ({ grant: g, label: grantLabel(g, destinations ?? []) })), [site.grants, destinations]);

  const run = async (fn: () => Promise<unknown>, done: string) => {
    setBusy(true);
    try {
      await fn();
      onUpdated(await api.getSite(site.id));
      onToast(done);
      return true;
    } catch (e) {
      onError(e);
      return false;
    } finally {
      setBusy(false);
    }
  };

  const setPublic = (on: boolean) => run(() => api.updateSite(site.id, { visibility: on ? 'public' : 'private' }), on ? 'Anyone with the link can open this site' : 'The public link is off');
  const share = async () => {
    setConfirming(false);
    if (!target) return;
    if (await run(() => api.shareSitePeer(site.id, { channel_id: target.channel.id, mode, note }), `Shared with ${target.label}`)) {
      setNote('');
      setTarget(null);
    }
  };
  const copy = async (url: string) => onToast(await copyText(url) ? 'Copied link' : 'Copying is blocked by the browser');

  return (
    <Dialog open={open} onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle sx={{ overflowWrap: 'anywhere' }}>Share {site.title}</DialogTitle>
      <DialogContent>
        <Stack spacing={1.5}>
          <Box component="section" aria-label="Public link" sx={section}>
            <Stack direction="row" alignItems="center" spacing={1.5}>
              <LinkIcon color="secondary" />
              <Box sx={{ flex: 1, minWidth: 0 }}>
                <Typography component="h3" variant="subtitle1">Public link</Typography>
                <Typography variant="body2" color="text.secondary">
                  {hosted ? 'Anyone with the link can open the site.' : 'Needs the Hosted plan in Chaski Cloud. Previews on this server work on every plan.'}
                </Typography>
              </Box>
              {hosted && <Switch checked={site.visibility === 'public'} disabled={busy} slotProps={{ input: { 'aria-label': 'Public link' } }} onChange={(e) => void setPublic(e.target.checked)} />}
            </Stack>
            {isPublic(site) && (
              <Stack direction="row" alignItems="center" spacing={1} sx={{ mt: 1.5, pl: 2, pr: 0.5, py: 0.5, borderRadius: '20px', bgcolor: m3Tokens.surfaceContainerHighest }}>
                <Typography variant="body2" noWrap title={site.public_url} sx={{ flex: 1, minWidth: 0 }}>{site.public_url}</Typography>
                <Tooltip title="Copy link"><IconButton aria-label="Copy public link" onClick={() => void copy(site.public_url!)}><ContentCopyIcon fontSize="small" /></IconButton></Tooltip>
              </Stack>
            )}
          </Box>

          <Box component="section" aria-label="Groups" sx={section}>
            <Stack direction="row" alignItems="center" spacing={1.5}>
              <GroupsIcon color="secondary" />
              <Box sx={{ flex: 1, minWidth: 0 }}>
                <Typography component="h3" variant="subtitle1">Groups</Typography>
                <Typography variant="body2" color="text.secondary">
                  {destinations?.length === 0 && !failed ? 'Join a server in Groups to share with teammates.' : 'Post the site in a channel or direct chat.'}
                </Typography>
              </Box>
            </Stack>
            {failed && <Typography variant="body2" color="error" sx={{ mt: 1 }}>Some channels could not be loaded. Close this and try again.</Typography>}

            {grants.length > 0 && (
              <Box component="ul" aria-label="Shared with" sx={{ ...segmented, listStyle: 'none', p: 0, m: 0, mt: 1.5, '& > *': { ...segmented['& > *'], bgcolor: m3Tokens.surfaceContainerHighest } }}>
                {grants.map(({ grant, label }) => (
                  <Stack component="li" key={grant.id} direction="row" alignItems="center" spacing={1} sx={{ pl: 2, pr: 0.5, py: 0.5 }}>
                    <Box sx={{ flex: 1, minWidth: 0 }}>
                      <Typography variant="body2" fontWeight={550} noWrap>{label}</Typography>
                      <Typography variant="caption" color="text.secondary" noWrap component="p">{grant.server_name || 'Group server'}</Typography>
                    </Box>
                    <Chip size="small" label={grant.mode === 'edit' ? 'Can edit' : 'Can view'} />
                    <Tooltip title="Stop sharing">
                      <span><IconButton aria-label={`Stop sharing with ${label}`} disabled={busy} onClick={() => void run(() => api.deleteSiteGrant(site.id, grant.id), isPublic(site) ? `Stopped sharing with ${label}. The public link still works.` : `Stopped sharing with ${label}`)}><RevokeIcon fontSize="small" /></IconButton></span>
                    </Tooltip>
                  </Stack>
                ))}
              </Box>
            )}

            {Boolean(destinations?.length) && (
              <Stack spacing={1.5} sx={{ mt: 2 }}>
                <Autocomplete
                  size="small" options={destinations!} value={target} onChange={(_, next) => setTarget(next)}
                  groupBy={(d) => d.server.name} getOptionLabel={(d) => d.label} getOptionKey={(d) => d.channel.id}
                  isOptionEqualToValue={(a, b) => a.channel.id === b.channel.id}
                  renderInput={(params) => <TextField {...params} label="Channel or person" />}
                />
                <ToggleButtonGroup exclusive fullWidth value={mode} onChange={(_, next: Mode | null) => next && setMode(next)} aria-label="Access">
                  <ToggleButton value="view" disabled={!hosted}><ViewIcon fontSize="small" />Can view</ToggleButton>
                  <ToggleButton value="edit"><EditIcon fontSize="small" />Can edit</ToggleButton>
                </ToggleButtonGroup>
                <TextField size="small" label="Note (optional)" value={note} onChange={(e) => setNote(e.target.value)} />
                <Typography variant="body2" color="text.secondary">
                  {!hosted
                    ? 'View access needs public hosting, because members cannot reach this server. With edit access they can still have the files changed through chat.'
                    : isPublic(site)
                      ? 'Members open the site through its public link.'
                      : 'Sharing also turns on the public link, so anyone with it can open the site. It stays on when you stop sharing with a group.'}
                </Typography>
                <Button variant="contained" disabled={busy || !target} onClick={() => (mode === 'edit' ? setConfirming(true) : void share())}>
                  {hosted && !isPublic(site) ? 'Make public and share' : 'Share'}
                </Button>
              </Stack>
            )}
          </Box>
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}><Button onClick={onClose}>Done</Button></DialogActions>
      <ConfirmDialog
        open={confirming} destructive={false} title="Allow edits?" confirmLabel="Allow edits and share"
        body={`People in ${target?.label ?? 'this chat'} will be able to have the files of “${site.title}” on this server read and changed.`}
        onConfirm={() => void share()} onClose={() => setConfirming(false)}
      />
    </Dialog>
  );
}
