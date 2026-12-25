import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Badge, Box, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, Drawer,
  FormControlLabel, IconButton, InputBase, List, ListItemButton, ListItemText, MenuItem,
  Select, Stack, Switch, TextField, Tooltip, Typography,
} from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import BackIcon from '@mui/icons-material/ArrowBack';
import LockOpenIcon from '@mui/icons-material/LockOpenOutlined';
import SendIcon from '@mui/icons-material/Send';
import SettingsIcon from '@mui/icons-material/SettingsOutlined';
import SmartToyIcon from '@mui/icons-material/SmartToyOutlined';
import PersonIcon from '@mui/icons-material/PersonOutline';
import TagIcon from '@mui/icons-material/Tag';
import { api } from '../api';
import type { PeerChannel, PeerGrant, PeerMember, PeerMessage, PeerRequest, PeerServer } from '../types';
import { m3Tokens } from '../theme/m3';
import { JoinServerDialog } from './JoinServerDialog';
import { PeerRequestCard } from './PeerRequestCard';

interface Props {
  isMobile: boolean;
  models: string[];
  modelLabels: Record<string, string>;
  version: number;
  onToast: (msg: string) => void;
  onError: (e: unknown) => void;
}

export function PeersView({ isMobile, models, modelLabels, version, onToast, onError }: Props) {
  const [servers, setServers] = useState<PeerServer[]>([]);
  const [serverId, setServerId] = useState<string>('');
  const [channels, setChannels] = useState<PeerChannel[]>([]);
  const [members, setMembers] = useState<PeerMember[]>([]);
  const [channelId, setChannelId] = useState<string>('');
  const [messages, setMessages] = useState<PeerMessage[]>([]);
  const [requests, setRequests] = useState<PeerRequest[]>([]);
  const [grants, setGrants] = useState<PeerGrant[]>([]);
  const [effectiveGrants, setEffectiveGrants] = useState<string[]>([]);
  const [composerText, setComposerText] = useState('');
  const [composerMode, setComposerMode] = useState<'human' | 'agent'>('human');
  const [joinOpen, setJoinOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [grantsOpen, setGrantsOpen] = useState(false);
  const [newChannelName, setNewChannelName] = useState('');
  const [newChannelOpen, setNewChannelOpen] = useState(false);
  const [newDMOpen, setNewDMOpen] = useState(false);
  const endRef = useRef<HTMLDivElement>(null);

  const activeServer = useMemo(() => servers.find((s) => s.id === serverId) ?? null, [servers, serverId]);
  const activeChannel = useMemo(() => channels.find((c) => c.id === channelId) ?? null, [channels, channelId]);

  const loadServers = useCallback(async () => {
    try {
      const r = await api.peerServers();
      const list = r.servers || [];
      setServers(list);
      setServerId((prev) => (prev && list.some((s) => s.id === prev) ? prev : list[0]?.id ?? ''));
    } catch (e) {
      onError(e);
    }
  }, [onError]);

  const loadChannels = useCallback(async (sid: string) => {
    if (!sid) {
      setChannels([]);
      setMembers([]);
      setChannelId('');
      return;
    }
    try {
      const [chRes, gRes] = await Promise.all([api.peerChannels(sid), api.peerGrants({ server_id: sid })]);
      const list = chRes.channels || [];
      setChannels(list);
      setMembers(chRes.members || []);
      setGrants(gRes.grants || []);
      setChannelId((prev) => (prev && list.some((c) => c.id === prev) ? prev : list[0]?.id ?? ''));
    } catch (e) {
      onError(e);
    }
  }, [onError]);

  const loadMessages = useCallback(async (cid: string) => {
    if (!cid) {
      setMessages([]);
      setRequests([]);
      setEffectiveGrants([]);
      return;
    }
    try {
      const r = await api.peerMessages(cid);
      setMessages(r.messages || []);
      setRequests(r.pending_requests || []);
      setEffectiveGrants(r.effective_grants || []);
    } catch (e) {
      onError(e);
    }
  }, [onError]);

  useEffect(() => { loadServers(); }, [loadServers, version]);
  useEffect(() => { loadChannels(serverId); }, [loadChannels, serverId, version]);
  useEffect(() => { loadMessages(channelId); }, [loadMessages, channelId, version]);
  useEffect(() => { endRef.current?.scrollIntoView({ behavior: 'smooth' }); }, [messages.length, requests.length]);

  const send = async () => {
    const text = composerText.trim();
    if (!text || !channelId) return;
    setComposerText('');
    try {
      await api.peerSendMessage(channelId, text, composerMode);
      if (composerMode === 'agent') onToast('Asked your Chaski to reply');
      loadMessages(channelId);
    } catch (e) {
      setComposerText(text);
      onError(e);
    }
  };

  const groupChannels = channels.filter((c) => c.kind === 'channel');
  const dmChannels = channels.filter((c) => c.kind === 'dm');

  const statusColor = (status?: string) =>
    status === 'connected' ? 'success.main' : status === 'error' ? 'error.main' : 'text.disabled';

  const sidebar = (
    <Stack sx={{ width: isMobile ? '100%' : 272, height: '100%', flexShrink: 0, bgcolor: m3Tokens.canvas, p: 1.5, gap: 1.5 }}>
      {/* Group switcher */}
      <Stack direction="row" alignItems="center" spacing={0.5}>
        <Select
          size="small"
          fullWidth
          displayEmpty
          value={serverId}
          onChange={(e) => { setServerId(e.target.value); setChannelId(''); }}
          sx={{ bgcolor: m3Tokens.surface, borderRadius: 3 }}
        >
          {servers.length === 0 && <MenuItem value="" disabled>No groups joined</MenuItem>}
          {servers.map((s) => (
            <MenuItem key={s.id} value={s.id}>
              <Stack direction="row" alignItems="center" spacing={1} sx={{ width: '100%' }}>
                <Box sx={{ width: 8, height: 8, borderRadius: '50%', bgcolor: statusColor(s.status), flexShrink: 0 }} />
                <Typography variant="body2" noWrap sx={{ flex: 1 }}>{s.name}</Typography>
                {s.pending_requests > 0 && <Chip size="small" color="primary" label={s.pending_requests} sx={{ height: 18 }} />}
              </Stack>
            </MenuItem>
          ))}
        </Select>
        <Tooltip title="Join group server">
          <IconButton size="small" onClick={() => setJoinOpen(true)}><AddIcon fontSize="small" /></IconButton>
        </Tooltip>
        {activeServer && (
          <Tooltip title="Group settings">
            <IconButton size="small" onClick={() => setSettingsOpen(true)}><SettingsIcon fontSize="small" /></IconButton>
          </Tooltip>
        )}
      </Stack>

      {/* Channels & Direct Chats */}
      {activeServer ? (
        <Box sx={{ flex: 1, overflow: 'auto' }}>
          <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ px: 1, mb: 0.5 }}>
            <Typography variant="overline" color="text.secondary">Channels</Typography>
            <IconButton size="small" aria-label="New channel" onClick={() => setNewChannelOpen(true)}><AddIcon sx={{ fontSize: 16 }} /></IconButton>
          </Stack>
          <List dense disablePadding>
            {groupChannels.map((c) => (
              <ListItemButton key={c.id} selected={c.id === channelId} onClick={() => setChannelId(c.id)} sx={{ borderRadius: 3, mb: 0.25 }}>
                <TagIcon sx={{ fontSize: 16, mr: 1, color: 'text.secondary' }} />
                <ListItemText primary={c.name} slotProps={{ primary: { variant: 'body2', noWrap: true, fontWeight: c.last_seq > c.seen_seq ? 700 : 400 } }} />
                {c.pending_requests > 0 && <Badge badgeContent={c.pending_requests} color="primary" sx={{ mr: 1 }} />}
              </ListItemButton>
            ))}
          </List>

          <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ px: 1, mt: 2, mb: 0.5 }}>
            <Typography variant="overline" color="text.secondary">Direct chats</Typography>
            <IconButton size="small" aria-label="New direct chat" onClick={() => setNewDMOpen(true)}><AddIcon sx={{ fontSize: 16 }} /></IconButton>
          </Stack>
          <List dense disablePadding>
            {dmChannels.map((c) => (
              <ListItemButton key={c.id} selected={c.id === channelId} onClick={() => setChannelId(c.id)} sx={{ borderRadius: 3, mb: 0.25 }}>
                <PersonIcon sx={{ fontSize: 16, mr: 1, color: 'text.secondary' }} />
                <ListItemText primary={c.peer_name || c.name} slotProps={{ primary: { variant: 'body2', noWrap: true, fontWeight: c.last_seq > c.seen_seq ? 700 : 400 } }} />
                {c.pending_requests > 0 && <Badge badgeContent={c.pending_requests} color="primary" sx={{ mr: 1 }} />}
              </ListItemButton>
            ))}
          </List>
        </Box>
      ) : (
        <Stack alignItems="center" justifyContent="center" spacing={1.5} sx={{ flex: 1, px: 2, textAlign: 'center' }}>
          <Typography variant="body2" color="text.secondary">
            Join a self-hosted <code>chaski-relay</code> server to connect your Chaski with friends, clubs, or teammates.
          </Typography>
          <Button variant="contained" startIcon={<AddIcon />} onClick={() => setJoinOpen(true)}>Join group</Button>
        </Stack>
      )}
    </Stack>
  );

  return (
    <Stack direction="row" sx={{ flex: 1, minHeight: 0, minWidth: 0 }}>
      {(!isMobile || !channelId) && sidebar}

      {activeChannel && activeServer ? (
        <Stack sx={{ flex: 1, minWidth: 0, bgcolor: m3Tokens.surface, borderRadius: isMobile ? 0 : '28px', overflow: 'hidden' }}>
          {/* Channel header */}
          <Stack direction="row" alignItems="center" spacing={1} sx={{ px: { xs: 1.5, md: 3 }, height: 64, flexShrink: 0, borderBottom: `1px solid ${m3Tokens.outlineVariant}` }}>
            {isMobile && <IconButton onClick={() => setChannelId('')}><BackIcon /></IconButton>}
            <Typography variant="h6" noWrap sx={{ flex: 1 }}>
              {activeChannel.kind === 'dm' ? `@${activeChannel.peer_name || activeChannel.name}` : `#${activeChannel.name}`}
            </Typography>
            <Select
              size="small"
              value={activeChannel.activation}
              onChange={async (e) => {
                try {
                  await api.peerUpdateChannel(activeChannel.id, { activation: e.target.value });
                  loadChannels(activeServer.id);
                } catch (err) { onError(err); }
              }}
              sx={{ fontSize: 13, height: 32, borderRadius: 2 }}
            >
              <MenuItem value="inherit">Default</MenuItem>
              <MenuItem value="mention_only">Mentions only</MenuItem>
              <MenuItem value="always">Auto-reply</MenuItem>
              <MenuItem value="muted">Muted</MenuItem>
            </Select>
            <Tooltip title="Shared wiki permissions">
              <Button size="small" variant="outlined" startIcon={<LockOpenIcon fontSize="small" />} onClick={() => setGrantsOpen(true)}>
                {effectiveGrants.length} shared
              </Button>
            </Tooltip>
          </Stack>

          {/* Message stream */}
          <Stack spacing={1.5} sx={{ flex: 1, overflow: 'auto', px: { xs: 2, md: 3 }, py: 2 }}>
            {messages.map((m) => (
              <Stack key={m.id} alignItems={m.is_self ? 'flex-end' : 'flex-start'}>
                <Stack direction="row" alignItems="center" spacing={0.75} sx={{ mb: 0.25, px: 0.5 }}>
                  <Typography variant="caption" fontWeight={600}>{m.sender_name}</Typography>
                  <Chip
                    size="small"
                    icon={m.sender_type === 'agent' ? <SmartToyIcon sx={{ fontSize: 12 }} /> : <PersonIcon sx={{ fontSize: 12 }} />}
                    label={m.sender_type === 'agent' ? 'Agent' : 'Human'}
                    sx={{ height: 18, fontSize: 10 }}
                  />
                </Stack>
                <Box
                  sx={{
                    maxWidth: '75%', px: 2, py: 1.25, borderRadius: 4, whiteSpace: 'pre-wrap', wordBreak: 'break-word',
                    bgcolor: m.is_self ? m3Tokens.secondaryContainer : m3Tokens.surfaceContainerHigh,
                    color: m.is_self ? m3Tokens.onSecondaryContainer : m3Tokens.onSurface,
                  }}
                >
                  <Typography variant="body2">{m.body}</Typography>
                </Box>
              </Stack>
            ))}
            {messages.length === 0 && (
              <Typography variant="body2" color="text.secondary" sx={{ textAlign: 'center', mt: 4 }}>
                No messages yet in this {activeChannel.kind === 'dm' ? 'direct chat' : 'channel'}.
              </Typography>
            )}
            <div ref={endRef} />
          </Stack>

          {/* Pending wiki permission prompts */}
          {requests.length > 0 && (
            <Stack spacing={1} sx={{ px: { xs: 2, md: 3 }, pb: 1.5 }}>
              {requests.map((r) => (
                <PeerRequestCard
                  key={r.id}
                  request={r}
                  isDM={activeChannel.kind === 'dm'}
                  serverName={activeServer.name}
                  onResolve={async (id, body) => {
                    try {
                      await api.peerResolveRequest(id, body);
                      loadMessages(activeChannel.id);
                      loadChannels(activeServer.id);
                    } catch (e) { onError(e); }
                  }}
                />
              ))}
            </Stack>
          )}

          {/* Composer: Human-to-channel by default, explicit toggle to instruct agent */}
          <Box sx={{ px: { xs: 2, md: 3 }, pb: 2, pt: 1 }}>
            <Stack
              direction="row"
              alignItems="center"
              spacing={1}
              sx={{
                px: 1.5, py: 0.75, borderRadius: 5,
                bgcolor: composerMode === 'agent' ? m3Tokens.primaryContainer : m3Tokens.surfaceContainerLow,
                border: `1px solid ${m3Tokens.outlineVariant}`,
              }}
            >
              <Tooltip title={composerMode === 'human' ? 'Posting directly as you — click to privately instruct your Chaski instead' : 'Privately instructing your Chaski — click to post directly as you'}>
                <Chip
                  size="small"
                  icon={composerMode === 'agent' ? <SmartToyIcon /> : <PersonIcon />}
                  label={composerMode === 'agent' ? 'Ask my agent' : 'You'}
                  color={composerMode === 'agent' ? 'primary' : 'default'}
                  onClick={() => setComposerMode((m) => (m === 'human' ? 'agent' : 'human'))}
                />
              </Tooltip>
              <InputBase
                fullWidth
                multiline
                maxRows={5}
                placeholder={composerMode === 'agent' ? 'Privately instruct your Chaski to reply here…' : `Message ${activeChannel.kind === 'dm' ? '@' + (activeChannel.peer_name || activeChannel.name) : '#' + activeChannel.name}`}
                value={composerText}
                onChange={(e) => setComposerText(e.target.value)}
                onKeyDown={(e) => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); send(); } }}
                sx={{ fontSize: 14 }}
              />
              <IconButton color="primary" disabled={!composerText.trim()} onClick={send}><SendIcon fontSize="small" /></IconButton>
            </Stack>
          </Box>
        </Stack>
      ) : !isMobile && (
        <Stack alignItems="center" justifyContent="center" sx={{ flex: 1, bgcolor: m3Tokens.surface, borderRadius: '28px' }}>
          <Typography variant="body2" color="text.secondary">Select a channel or direct chat</Typography>
        </Stack>
      )}

      {/* Dialogs & Drawers */}
      <JoinServerDialog
        open={joinOpen}
        onClose={() => setJoinOpen(false)}
        onJoin={async (url, name) => {
          const srv = await api.peerJoinServer(url, name);
          onToast(`Joined ${srv.name}`);
          await loadServers();
          setServerId(srv.id);
        }}
      />

      <Dialog open={newChannelOpen} onClose={() => setNewChannelOpen(false)} maxWidth="xs" fullWidth>
        <DialogTitle>New channel</DialogTitle>
        <DialogContent>
          <TextField autoFocus fullWidth label="Channel name" placeholder="routes" value={newChannelName} onChange={(e) => setNewChannelName(e.target.value)} sx={{ mt: 1 }} />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setNewChannelOpen(false)}>Cancel</Button>
          <Button variant="contained" disabled={!newChannelName.trim()} onClick={async () => {
            if (!activeServer) return;
            try {
              await api.peerCreateChannel(activeServer.id, { kind: 'channel', name: newChannelName.trim() });
              setNewChannelName('');
              setNewChannelOpen(false);
            } catch (e) { onError(e); }
          }}>Create</Button>
        </DialogActions>
      </Dialog>

      <Dialog open={newDMOpen} onClose={() => setNewDMOpen(false)} maxWidth="xs" fullWidth>
        <DialogTitle>Start a direct chat</DialogTitle>
        <DialogContent>
          <List dense>
            {members.filter((m) => m.id !== activeServer?.member_id).map((m) => (
              <ListItemButton key={m.id} onClick={async () => {
                if (!activeServer) return;
                try {
                  await api.peerCreateChannel(activeServer.id, { kind: 'dm', peer_member_id: m.id });
                  setNewDMOpen(false);
                } catch (e) { onError(e); }
              }}>
                <ListItemText primary={m.display_name} secondary={m.id} />
              </ListItemButton>
            ))}
            {members.filter((m) => m.id !== activeServer?.member_id).length === 0 && (
              <Typography variant="body2" color="text.secondary" sx={{ py: 2 }}>No other members have joined yet.</Typography>
            )}
          </List>
        </DialogContent>
        <DialogActions><Button onClick={() => setNewDMOpen(false)}>Close</Button></DialogActions>
      </Dialog>

      <Dialog open={settingsOpen && Boolean(activeServer)} onClose={() => setSettingsOpen(false)} maxWidth="xs" fullWidth>
        <DialogTitle>{activeServer?.name} settings</DialogTitle>
        {activeServer && (
          <DialogContent>
            <Stack spacing={2} sx={{ pt: 1 }}>
              <Typography variant="caption" color="text.secondary">{activeServer.url} · status: {activeServer.status}</Typography>
              <FormControlLabel
                control={<Switch checked={activeServer.enabled} onChange={async (e) => {
                  await api.peerUpdateServer(activeServer.id, { enabled: e.target.checked });
                  loadServers();
                }} />}
                label="Connected (uncheck to pause)"
              />
              <Select size="small" value={activeServer.mode} onChange={async (e) => {
                await api.peerUpdateServer(activeServer.id, { mode: e.target.value as PeerServer['mode'] });
                loadServers();
              }}>
                <MenuItem value="auto_reply">Auto-reply (using granted wiki pages)</MenuItem>
                <MenuItem value="inbox_only">Inbox only (never auto-reply)</MenuItem>
              </Select>
              {models.length > 0 && (
                <Select size="small" value={activeServer.model_alias} onChange={async (e) => {
                  await api.peerUpdateServer(activeServer.id, { model_alias: e.target.value });
                  loadServers();
                }}>
                  {models.map((m) => <MenuItem key={m} value={m}>{modelLabels[m] || m}</MenuItem>)}
                </Select>
              )}
              <Button color="error" variant="outlined" onClick={async () => {
                await api.peerLeaveServer(activeServer.id);
                setSettingsOpen(false);
                setChannelId('');
                loadServers();
              }}>Leave group</Button>
            </Stack>
          </DialogContent>
        )}
        <DialogActions><Button onClick={() => setSettingsOpen(false)}>Done</Button></DialogActions>
      </Dialog>

      <Drawer anchor="right" open={grantsOpen} onClose={() => setGrantsOpen(false)}>
        <Box sx={{ width: 320, p: 2.5 }}>
          <Typography variant="h6" sx={{ mb: 1 }}>Shared wiki pages</Typography>
          <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 2 }}>
            Revoking a page immediately resets your agent’s context for affected channels so it no longer recalls that page.
          </Typography>
          <Stack spacing={1}>
            {grants.map((g) => (
              <Stack key={g.id} direction="row" alignItems="center" justifyContent="space-between" sx={{ p: 1.25, borderRadius: 3, bgcolor: m3Tokens.surfaceContainerLow }}>
                <Box sx={{ minWidth: 0 }}>
                  <Typography variant="body2" fontWeight={600} noWrap>{g.wiki_slug}</Typography>
                  <Typography variant="caption" color="text.secondary">{g.scope_type === 'server' ? 'Whole group' : `${g.scope_type}: ${g.scope_label || g.scope_id}`}</Typography>
                </Box>
                <Button size="small" color="error" onClick={async () => {
                  await api.peerRevokeGrant(g.id);
                  if (activeServer) loadChannels(activeServer.id);
                  if (activeChannel) loadMessages(activeChannel.id);
                }}>Revoke</Button>
              </Stack>
            ))}
            {grants.length === 0 && <Typography variant="body2" color="text.secondary">No wiki pages are shared with this group yet.</Typography>}
          </Stack>
        </Box>
      </Drawer>
    </Stack>
  );
}
