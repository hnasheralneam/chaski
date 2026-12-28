import { useEffect, useState } from 'react';
import {
  Box, Button, Chip, Drawer, IconButton, List, MenuItem, Stack, TextField, Typography,
} from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import VerifiedIcon from '@mui/icons-material/VerifiedOutlined';
import { api } from '../../api';
import { m3Tokens } from '../../theme/m3';
import type { PeerChannel, PeerGrant, PeerMember, PeerServer } from '../../types';

interface MembersDrawerProps {
  open: boolean;
  members: PeerMember[];
  sortedMembers: PeerMember[];
  activeServer: PeerServer | null;
  dmBusy: string | null;
  onClose: () => void;
  onOpenDM: (memberId: string) => void;
}

export function MembersDrawer({
  open, members, sortedMembers, activeServer, dmBusy, onClose, onOpenDM,
}: MembersDrawerProps) {
  return (
    <Drawer anchor="right" open={open} onClose={onClose}>
      <Box sx={{ width: 300, p: 2.5 }}>
        <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ mb: 1.5 }}>
          <Typography variant="h6">Members ({members.length})</Typography>
          <IconButton size="small" onClick={onClose}><CloseIcon fontSize="small" /></IconButton>
        </Stack>
        <List dense disablePadding>
          {sortedMembers.map((m) => {
            const isMe = m.id === activeServer?.member_id;
            return (
              <Stack
                key={m.id}
                direction="row"
                alignItems="center"
                spacing={1}
                sx={{ py: 0.75, px: 1, borderRadius: 2, '&:hover': { bgcolor: m3Tokens.surfaceContainerLow } }}
              >
                <Box sx={{ width: 8, height: 8, borderRadius: '50%', bgcolor: m.online ? 'success.main' : 'text.disabled', flexShrink: 0 }} />
                <Box sx={{ flex: 1, minWidth: 0 }}>
                  <Stack direction="row" alignItems="center" spacing={0.5}>
                    <Typography variant="body2" fontWeight={600} noWrap>
                      {m.display_name}{isMe ? ' (you)' : ''}
                    </Typography>
                    {m.verified && <VerifiedIcon sx={{ fontSize: 14, color: 'primary.main', flexShrink: 0 }} />}
                  </Stack>
                  {m.roles && m.roles.length > 0 && (
                    <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap sx={{ mt: 0.25 }}>
                      {m.roles.map((r) => <Chip key={r} label={r} size="small" sx={{ height: 17, fontSize: 10 }} />)}
                    </Stack>
                  )}
                </Box>
                {!isMe && (
                  <Button size="small" disabled={Boolean(dmBusy)} onClick={() => onOpenDM(m.id)}>
                    Message
                  </Button>
                )}
              </Stack>
            );
          })}
        </List>
      </Box>
    </Drawer>
  );
}

interface SharedWikiDrawerProps {
  open: boolean;
  activeServer: PeerServer | null;
  activeChannel: PeerChannel | null;
  grants: PeerGrant[];
  onClose: () => void;
  onChanged: () => Promise<void>;
  onToast: (msg: string) => void;
  onError: (e: unknown) => void;
}

export function SharedWikiDrawer({
  open, activeServer, activeChannel, grants, onClose, onChanged, onToast, onError,
}: SharedWikiDrawerProps) {
  const [personalPages, setPersonalPages] = useState<string[]>([]);
  const [grantSlug, setGrantSlug] = useState('');
  const [grantScope, setGrantScope] = useState<'server' | 'channel' | 'user'>('channel');
  const [grantBusy, setGrantBusy] = useState(false);

  const channelId = activeChannel?.id;
  const channelKind = activeChannel?.kind;

  // Load personal wiki pages when opening the drawer so incoming messages don't reset grantScope or re-fetch wikiList.
  useEffect(() => {
    if (!open) return;
    setGrantScope(channelKind === 'dm' ? 'user' : channelId ? 'channel' : 'server');
    api.wikiList().then((r) => {
      const list = (r.pages || []).filter((p) => p !== 'user');
      setPersonalPages(list);
      setGrantSlug((prev) => (prev && list.includes(prev) ? prev : list[0] || ''));
    }).catch(() => {});
  }, [open, channelId, channelKind]);

  const handleGrantWiki = async () => {
    if (!activeServer || !grantSlug || grantBusy) return;
    const scope_id = grantScope === 'channel'
      ? activeChannel?.remote_id || ''
      : grantScope === 'user'
        ? activeChannel?.peer_member_id || ''
        : '';
    if (grantScope !== 'server' && !scope_id) return;
    setGrantBusy(true);
    try {
      await api.peerCreateGrant({
        server_id: activeServer.id,
        scope_type: grantScope,
        scope_id,
        wiki_slug: grantSlug,
      });
      onToast(`Shared "${grantSlug}"`);
      await onChanged();
    } catch (e) {
      onError(e);
    } finally {
      setGrantBusy(false);
    }
  };

  return (
    <Drawer anchor="right" open={open} onClose={onClose}>
      <Box sx={{ width: 340, p: 2.5 }}>
        <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ mb: 1 }}>
          <Typography variant="h6">Shared wiki pages</Typography>
          <IconButton size="small" onClick={onClose}><CloseIcon fontSize="small" /></IconButton>
        </Stack>
        <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 2 }}>
          Your Chaski only sees pages explicitly shared here. Revoking a page immediately resets your agent’s context for affected channels.
        </Typography>

        {activeServer && (
          <Stack spacing={1.25} sx={{ p: 1.5, mb: 2, borderRadius: 3, bgcolor: m3Tokens.surfaceContainerLow }}>
            <Typography variant="subtitle2" fontWeight={700}>Share a personal wiki page</Typography>
            {personalPages.length > 0 ? (
              <>
                <TextField
                  select
                  size="small"
                  label="Wiki page"
                  value={grantSlug}
                  onChange={(e) => setGrantSlug(e.target.value)}
                >
                  {personalPages.map((p) => <MenuItem key={p} value={p}>{p}</MenuItem>)}
                </TextField>
                <TextField
                  select
                  size="small"
                  label="Scope"
                  value={grantScope}
                  onChange={(e) => setGrantScope(e.target.value as 'server' | 'channel' | 'user')}
                >
                  <MenuItem value="server">Whole group ({activeServer.name})</MenuItem>
                  {activeChannel && activeChannel.kind === 'channel' && (
                    <MenuItem value="channel">This channel (#{activeChannel.name})</MenuItem>
                  )}
                  {activeChannel && activeChannel.kind === 'dm' && (
                    <MenuItem value="user">Direct chat with {activeChannel.peer_name || activeChannel.name}</MenuItem>
                  )}
                </TextField>
                <Button size="small" variant="contained" disabled={!grantSlug || grantBusy} onClick={() => void handleGrantWiki()}>
                  {grantBusy ? 'Sharing…' : 'Share page'}
                </Button>
              </>
            ) : (
              <Typography variant="caption" color="text.secondary">
                Create a personal wiki page first to share it with this group.
              </Typography>
            )}
          </Stack>
        )}

        <Stack spacing={1}>
          {grants.map((g) => (
            <Stack key={g.id} direction="row" alignItems="center" justifyContent="space-between" sx={{ p: 1.25, borderRadius: 3, bgcolor: m3Tokens.surfaceContainerLow }}>
              <Box sx={{ minWidth: 0 }}>
                <Typography variant="body2" fontWeight={600} noWrap>{g.wiki_slug}</Typography>
                <Typography variant="caption" color="text.secondary">
                  {g.scope_type === 'server' ? 'Whole group' : `${g.scope_type}: ${g.scope_label || g.scope_id}`}
                </Typography>
              </Box>
              <Button
                size="small"
                color="error"
                onClick={async () => {
                  try {
                    await api.peerRevokeGrant(g.id);
                    await onChanged();
                  } catch (e) { onError(e); }
                }}
              >
                Revoke
              </Button>
            </Stack>
          ))}
          {grants.length === 0 && (
            <Typography variant="body2" color="text.secondary">
              No wiki pages are shared with this group yet.
            </Typography>
          )}
        </Stack>
      </Box>
    </Drawer>
  );
}
