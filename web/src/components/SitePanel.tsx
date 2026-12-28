import { useCallback, useEffect, useState } from 'react';
import {
  Alert, Box, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle,
  Divider, Drawer, FormControl, FormControlLabel, IconButton, InputLabel,
  MenuItem, Radio, RadioGroup, Select, Stack, Switch, TextField, Tooltip, Typography,
} from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import ContentCopyIcon from '@mui/icons-material/ContentCopyOutlined';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import RefreshIcon from '@mui/icons-material/Refresh';
import ShareIcon from '@mui/icons-material/ShareOutlined';
import { api } from '../api';
import { copyText } from '../lib/clipboard';
import { m3Tokens } from '../theme/m3';
import type { PeerChannel, PeerServer, Site } from '../types';
import { Loader } from './Shapes';

interface PanelProps {
  open: boolean;
  isMobile: boolean;
  docked: boolean;
  /** Local Chaski site ID (shows Share/visibility controls and live status). */
  siteId?: string | null;
  /** Direct URL for viewing a remote shared site (e.g. from a Relay group card). */
  externalUrl?: string | null;
  title?: string;
  onClose: () => void;
  onToast: (msg: string) => void;
  onError: (e: unknown) => void;
}

export function SitePanel({ open, isMobile, docked, siteId, externalUrl, title, onClose, onToast, onError }: PanelProps) {
  const [site, setSite] = useState<Site | null>(null);
  const [reloadTick, setReloadTick] = useState(0);
  const [shareOpen, setShareOpen] = useState(false);

  const loadSite = useCallback(async () => {
    if (!siteId) { setSite(null); return; }
    try {
      const s = await api.getSite(siteId);
      setSite(s);
    } catch (e) {
      onError(e);
    }
  }, [siteId, onError]);

  useEffect(() => {
    if (open && siteId) void loadSite();
  }, [open, siteId, loadSite]);

  const frameSrc = externalUrl
    ? `${externalUrl}${externalUrl.includes('?') ? '&' : '?'}_r=${reloadTick}`
    : site
      ? `${site.preview_url}?_r=${reloadTick}`
      : '';

  const openFullUrl = externalUrl || site?.public_url || site?.preview_url || '';
  const heading = site?.title || title || siteId || 'Site Preview';

  const statusColor: 'success' | 'warning' | 'error' | 'default' =
    site?.status === 'ready' || site?.status === 'running'
      ? 'success'
      : site?.status === 'missing' || site?.status === 'stopped'
        ? 'warning'
        : 'default';

  const body = (
    <Stack sx={{ flex: 1, minHeight: 0, overflow: 'hidden' }}>
      <Stack
        direction="row"
        alignItems="center"
        spacing={0.75}
        sx={{ px: 1.5, py: 0.75, borderBottom: `1px solid ${m3Tokens.outlineVariant}`, flexShrink: 0 }}
      >
        <Typography component="h2" variant="subtitle2" fontWeight={600} sx={{ flex: 1, minWidth: 0 }} noWrap>
          {heading}
        </Typography>
        {site && (
          <Chip
            size="small"
            color={statusColor}
            variant="outlined"
            label={site.kind === 'server' ? `:${site.port} · ${site.status}` : site.status}
          />
        )}
        <Tooltip title="Reload preview">
          <IconButton size="small" aria-label="Reload preview" onClick={() => { setReloadTick((n) => n + 1); if (siteId) void loadSite(); }}>
            <RefreshIcon fontSize="small" />
          </IconButton>
        </Tooltip>
        {site && (
          <Tooltip title="Share">
            <IconButton size="small" aria-label="Share site" onClick={() => setShareOpen(true)}>
              <ShareIcon fontSize="small" />
            </IconButton>
          </Tooltip>
        )}
        {openFullUrl && (
          <Tooltip title="Open full page">
            <IconButton size="small" aria-label="Open full page" onClick={() => window.open(openFullUrl, '_blank', 'noopener,noreferrer')}>
              <OpenInNewIcon fontSize="small" />
            </IconButton>
          </Tooltip>
        )}
        <Tooltip title="Close">
          <IconButton size="small" aria-label="Close site preview" onClick={onClose}>
            <CloseIcon fontSize="small" />
          </IconButton>
        </Tooltip>
      </Stack>

      <Box sx={{ flex: 1, minHeight: 0, bgcolor: '#fff' }}>
        {frameSrc ? (
          <Box
            component="iframe"
            key={frameSrc}
            src={frameSrc}
            title={heading}
            sandbox="allow-scripts allow-forms allow-popups allow-downloads allow-modals"
            sx={{ width: '100%', height: '100%', border: 0, display: 'block' }}
          />
        ) : (
          <Box sx={{ height: '100%', display: 'grid', placeItems: 'center', bgcolor: m3Tokens.surface }}>
            <Loader label="Loading site" />
          </Box>
        )}
      </Box>

      {site && (
        <ShareSiteDialog
          open={shareOpen}
          site={site}
          onClose={() => setShareOpen(false)}
          onUpdated={(next) => setSite(next)}
          onToast={onToast}
          onError={onError}
        />
      )}
    </Stack>
  );

  if (isMobile) {
    return (
      <Drawer
        anchor="bottom"
        open={open}
        onClose={onClose}
        slotProps={{
          paper: {
            sx: {
              height: '78dvh',
              maxHeight: 'calc(100dvh - 32px)',
              borderRadius: '24px 24px 0 0',
              bgcolor: m3Tokens.surface,
              overflow: 'hidden',
              display: 'flex',
              flexDirection: 'column',
              pb: 'env(safe-area-inset-bottom, 0px)',
            },
          },
        }}
      >
        <Box sx={{ display: 'flex', justifyContent: 'center', pt: 1, pb: 0.5, flexShrink: 0 }}>
          <Box sx={{ width: 36, height: 4, borderRadius: 2, bgcolor: m3Tokens.outlineVariant }} />
        </Box>
        <Stack sx={{ flex: 1, minHeight: 0 }}>{open && body}</Stack>
      </Drawer>
    );
  }

  if (docked) {
    if (!open) return null;
    return (
      <Stack
        component="aside"
        aria-label="Site preview"
        sx={{
          width: 'clamp(380px, 46%, 720px)',
          minWidth: 0,
          flexShrink: 0,
          minHeight: 0,
          borderLeft: `1px solid ${m3Tokens.outlineVariant}`,
          bgcolor: m3Tokens.surface,
        }}
      >
        {body}
      </Stack>
    );
  }

  return (
    <Drawer
      anchor="right"
      open={open}
      onClose={onClose}
      slotProps={{
        paper: {
          sx: {
            width: 'min(600px, 65vw)',
            bgcolor: m3Tokens.surface,
            display: 'flex',
            flexDirection: 'column',
            overflow: 'hidden',
          },
        },
      }}
    >
      {open && body}
    </Drawer>
  );
}

export function ShareSiteDialog({
  open, site, onClose, onUpdated, onToast, onError,
}: {
  open: boolean;
  site: Site;
  onClose: () => void;
  onUpdated: (s: Site) => void;
  onToast: (msg: string) => void;
  onError: (e: unknown) => void;
}) {
  const [servers, setServers] = useState<PeerServer[]>([]);
  const [channels, setChannels] = useState<PeerChannel[]>([]);
  const [serverId, setServerId] = useState('');
  const [channelId, setChannelId] = useState('');
  const [mode, setMode] = useState<'view' | 'edit'>('view');
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!open) return;
    api.peerServers().then((res) => {
      const list = res.servers ?? [];
      setServers(list);
      if (list.length > 0 && !serverId) setServerId(list[0].id);
    }).catch(() => {});
  }, [open, serverId]);

  useEffect(() => {
    if (!open || !serverId) { setChannels([]); return; }
    api.peerChannels(serverId).then((res) => {
      const list = res.channels ?? [];
      setChannels(list);
      if (list.length > 0) setChannelId(list[0].id);
      else setChannelId('');
    }).catch(() => {});
  }, [open, serverId]);

  const togglePublic = async (checked: boolean) => {
    setBusy(true);
    try {
      const updated = await api.updateSite(site.id, { visibility: checked ? 'public' : 'private' });
      onUpdated(updated);
      onToast(checked ? 'Site is now public' : 'Site is now private');
    } catch (e) {
      onError(e);
    } finally {
      setBusy(false);
    }
  };

  const shareToGroup = async () => {
    if (!channelId) return;
    setBusy(true);
    try {
      await api.shareSitePeer(site.id, { channel_id: channelId, mode, note });
      const refreshed = await api.getSite(site.id);
      onUpdated(refreshed);
      setNote('');
      onToast(`Shared to group in ${mode === 'edit' ? 'edit mode' : 'view-only mode'}`);
    } catch (e) {
      onError(e);
    } finally {
      setBusy(false);
    }
  };

  const revokeGrant = async (grantId: string) => {
    setBusy(true);
    try {
      await api.deleteSiteGrant(site.id, grantId);
      const refreshed = await api.getSite(site.id);
      onUpdated(refreshed);
      onToast('Revoked relay access');
    } catch (e) {
      onError(e);
    } finally {
      setBusy(false);
    }
  };

  const copyUrl = async (url: string) => {
    if (await copyText(url)) onToast('Copied link');
  };

  return (
    <Dialog open={open} onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle>Share “{site.title}”</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2.5}>
          {site.cloud_sharing_enabled ? (
            <Stack spacing={1}>
              <FormControlLabel
                control={<Switch checked={site.visibility === 'public'} disabled={busy} onChange={(e) => void togglePublic(e.target.checked)} />}
                label="Public link (anyone with the URL can view full-page)"
              />
              {site.visibility === 'public' && site.public_url && (
                <Stack direction="row" spacing={1} alignItems="center">
                  <TextField size="small" fullWidth value={site.public_url} slotProps={{ input: { readOnly: true } }} />
                  <Tooltip title="Copy public link">
                    <IconButton onClick={() => void copyUrl(site.public_url!)}><ContentCopyIcon fontSize="small" /></IconButton>
                  </Tooltip>
                </Stack>
              )}
            </Stack>
          ) : (
            <Alert severity="info">
              Public cloud links on <strong>sites.mychaski.dev</strong> require the <strong>Hosted</strong> plan in Chaski Cloud. Local preview and editing work on all plans.
            </Alert>
          )}

          <Divider />

          <Stack spacing={1.5}>
            <Typography variant="subtitle2" fontWeight={600}>Share to a Relay Group</Typography>
            {servers.length === 0 ? (
              <Typography variant="body2" color="text.secondary">
                Connect a relay server in Groups to share this app with teammates.
              </Typography>
            ) : (
              <>
                <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5}>
                  <FormControl size="small" fullWidth>
                    <InputLabel>Relay Server</InputLabel>
                    <Select label="Relay Server" value={serverId} onChange={(e) => setServerId(e.target.value)}>
                      {servers.map((srv) => (
                        <MenuItem key={srv.id} value={srv.id}>{srv.name}</MenuItem>
                      ))}
                    </Select>
                  </FormControl>
                  <FormControl size="small" fullWidth>
                    <InputLabel>Channel / DM</InputLabel>
                    <Select label="Channel / DM" value={channelId} onChange={(e) => setChannelId(e.target.value)}>
                      {channels.map((ch) => (
                        <MenuItem key={ch.id} value={ch.id}>{ch.kind === 'dm' ? `@${ch.name}` : `#${ch.name}`}</MenuItem>
                      ))}
                    </Select>
                  </FormControl>
                </Stack>
                <RadioGroup row value={mode} onChange={(e) => setMode(e.target.value as 'view' | 'edit')}>
                  <FormControlLabel value="view" control={<Radio size="small" />} label="View-only" />
                  <FormControlLabel value="edit" control={<Radio size="small" />} label="Edit mode (peer agent can edit files in this site)" />
                </RadioGroup>
                <TextField
                  size="small"
                  label="Optional note"
                  placeholder="Check out the latest build!"
                  value={note}
                  onChange={(e) => setNote(e.target.value)}
                />
                <Button variant="contained" disabled={busy || !channelId} onClick={() => void shareToGroup()}>
                  Share to Group
                </Button>
              </>
            )}

            {site.grants && site.grants.length > 0 && (
              <Stack spacing={0.75} sx={{ pt: 1 }}>
                <Typography variant="caption" color="text.secondary" fontWeight={600}>
                  Active Relay Shares
                </Typography>
                {site.grants.map((g) => (
                  <Stack key={g.id} direction="row" alignItems="center" spacing={1} sx={{ px: 1, py: 0.5, borderRadius: 2, bgcolor: m3Tokens.surfaceContainerLow }}>
                    <Typography variant="body2" sx={{ flex: 1 }} noWrap>
                      {g.server_name || 'Relay'} · {g.scope_type} {g.scope_id}
                    </Typography>
                    <Chip size="small" color={g.mode === 'edit' ? 'primary' : 'default'} label={g.mode === 'edit' ? 'Edit' : 'View'} />
                    <Tooltip title="Revoke">
                      <IconButton size="small" onClick={() => void revokeGrant(g.id)} disabled={busy}>
                        <DeleteIcon fontSize="small" />
                      </IconButton>
                    </Tooltip>
                  </Stack>
                ))}
              </Stack>
            )}
          </Stack>
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Done</Button>
      </DialogActions>
    </Dialog>
  );
}
