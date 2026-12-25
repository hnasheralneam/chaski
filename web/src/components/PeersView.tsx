import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Checkbox, Badge, Box, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, Drawer,
  FormControlLabel, IconButton, InputBase, List, ListItemButton, ListItemText, MenuItem,
  Select, Stack, Switch, TextField, Tooltip, Typography,
} from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import AttachFileIcon from '@mui/icons-material/AttachFile';
import BackIcon from '@mui/icons-material/ArrowBack';
import CloseIcon from '@mui/icons-material/Close';
import ForumIcon from '@mui/icons-material/ForumOutlined';
import LockOpenIcon from '@mui/icons-material/LockOpenOutlined';
import MenuBookIcon from '@mui/icons-material/MenuBookOutlined';
import SendIcon from '@mui/icons-material/Send';
import SettingsIcon from '@mui/icons-material/SettingsOutlined';
import SmartToyIcon from '@mui/icons-material/SmartToyOutlined';
import PersonIcon from '@mui/icons-material/PersonOutline';
import TagIcon from '@mui/icons-material/Tag';
import VerifiedIcon from '@mui/icons-material/VerifiedOutlined';
import { api } from '../api';
import type { PeerAttachment, PeerChannel, PeerGrant, PeerMember, PeerMessage, PeerRequest, PeerServer, PeerTypingEvent } from '../types';
import { m3Tokens } from '../theme/m3';
import { JoinServerDialog } from './JoinServerDialog';
import { PeerRequestCard } from './PeerRequestCard';

interface Props {
  isMobile: boolean;
  models: string[];
  modelLabels: Record<string, string>;
  version: number;
  typing?: Record<string, (PeerTypingEvent & { at: number })[]>;
  onStartChat?: (prompt: string, title?: string) => void;
  onOpenWiki?: (slug: string) => void;
  onToast: (msg: string) => void;
  onError: (e: unknown) => void;
}

const WIKI_REF_RE = /(?:\[\[([a-z0-9_-]+(?:\/[a-z0-9_-]+)?)\]\]|wiki:([a-z0-9_-]+(?:\/[a-z0-9_-]+)?))/gi;

function extractWikiRefs(text: string): string[] {
  const refs = new Set<string>();
  for (const m of text.matchAll(WIKI_REF_RE)) {
    const slug = (m[1] || m[2] || '').trim();
    if (slug) refs.add(slug);
  }
  return [...refs];
}

export function PeersView({ isMobile, models, modelLabels, version, typing, onStartChat, onOpenWiki, onToast, onError }: Props) {
  const target = useMemo(() => location.hash.split('/').slice(2).map(part => { try { return decodeURIComponent(part); } catch { return ''; } }), []);
  const messageRequest = useRef(0);
  const channelRequest = useRef(0);
  const [origin, setOrigin] = useState<PeerMessage>();
  const [selected, setSelected] = useState<string[]>([]);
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
  const [pendingAttachments, setPendingAttachments] = useState<PeerAttachment[]>([]);
  const [uploading, setUploading] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const typingTimerRef = useRef<number | undefined>(undefined);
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
      setServerId((prev) => (prev && list.some((s) => s.id === prev) ? prev : (target[0] ? list.find(s => s.fingerprint === target[0]) : list[0])?.id ?? ''));
    } catch (e) {
      onError(e);
    }
  }, [onError, target]);

  const loadChannels = useCallback(async (sid: string) => {
    const request = ++channelRequest.current;
    if (!sid) {
      setChannels([]);
      setMembers([]);
      setChannelId('');
      return;
    }
    try {
      const [chRes, gRes] = await Promise.all([api.peerChannels(sid), api.peerGrants({ server_id: sid })]);
      if (request !== channelRequest.current) return;
      const list = chRes.channels || [];
      setChannels(list);
      setMembers(chRes.members || []);
      setGrants(gRes.grants || []);
      setChannelId((prev) => (prev && list.some((c) => c.id === prev) ? prev : (target[1] ? list.find(c => c.remote_id === target[1]) : isMobile ? undefined : list[0])?.id ?? ''));
    } catch (e) {
      onError(e);
    }
  }, [onError, target, isMobile]);

  const loadMessages = useCallback(async (cid: string) => {
    const request = ++messageRequest.current;
    if (!cid) {
      setMessages([]);
      setRequests([]);
      setEffectiveGrants([]);
      return;
    }
    try {
      const r = await api.peerMessages(cid, activeChannel?.remote_id === target[1] ? Number(target[2]) : undefined);
      if (request !== messageRequest.current) return;
      setMessages(r.messages || []);
      setRequests(r.pending_requests || []);
      setEffectiveGrants(r.effective_grants || []);
      const lastSeq = r.messages?.[r.messages.length - 1]?.remote_seq ?? r.channel?.last_seq ?? 0;
      if (lastSeq > (r.channel?.seen_seq ?? 0)) {
        api.peerMarkRead(cid, lastSeq).catch(() => {});
      }
    } catch (e) {
      onError(e);
    }
  }, [onError, channelId, activeChannel?.remote_id, target]);

  useEffect(() => { loadServers(); }, [loadServers, version]);
  useEffect(() => { loadChannels(serverId); }, [loadChannels, serverId, version]);
  useEffect(() => { loadMessages(channelId); }, [loadMessages, channelId, version]);
  useEffect(() => {
    if (activeServer?.fingerprint === target[0] && activeChannel?.remote_id === target[1] && target[2]) {
      const source = document.getElementById('peer-' + target[2]);
      if (source && source.dataset.focused !== 'true') {
        source.dataset.focused = 'true';
        source.scrollIntoView({ block: 'center' });
      }
      else if (!source && messages.some(m => m.channel_id === channelId)) onToast('Source message unavailable');
    } else endRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages.length, requests.length, channelId, target, activeServer?.fingerprint, activeChannel?.remote_id]);

  const destination = activeChannel?.kind === 'dm' ? '@' + (activeChannel.peer_name || activeChannel.name) : '#' + activeChannel?.name;
  const center = messages.findIndex(m => m.id === origin?.id);
  const nearby = center < 0 ? [] : messages.slice(Math.max(0, center - 5), center + 6);

  const selectChannel = (channel: PeerChannel) => {
    if (activeServer) location.hash = '/groups/' + activeServer.fingerprint + '/' + encodeURIComponent(channel.remote_id);
  };

  const send = async () => {
    const text = composerText.trim();
    if ((!text && (composerMode === 'agent' || pendingAttachments.length === 0)) || !channelId) return;
    const atts = composerMode === 'human' ? pendingAttachments : [];
    setComposerText('');
    setPendingAttachments([]);
    if (typingTimerRef.current) {
      window.clearTimeout(typingTimerRef.current);
      typingTimerRef.current = undefined;
      api.peerTyping(channelId, false).catch(() => {});
    }
    try {
      await api.peerSendMessage(channelId, text, composerMode, atts.length ? atts : undefined);
      if (composerMode === 'agent') onToast('Asked your Chaski to reply');
      loadMessages(channelId);
    } catch (e) {
      setComposerText(text);
      setPendingAttachments(atts);
      onError(e);
    }
  };

  const handleTypingChange = (next: string) => {
    setComposerText(next);
    if (!channelId || composerMode !== 'human') return;
    if (!typingTimerRef.current && next.trim()) {
      api.peerTyping(channelId, true).catch(() => {});
    }
    if (typingTimerRef.current) window.clearTimeout(typingTimerRef.current);
    typingTimerRef.current = window.setTimeout(() => {
      typingTimerRef.current = undefined;
      api.peerTyping(channelId, false).catch(() => {});
    }, 3500);
  };

  const handleAttach = async (files: FileList | null) => {
    if (!files || !activeServer) return;
    setUploading(true);
    try {
      for (const f of Array.from(files)) {
        const att = await api.peerUploadAttachment(activeServer.id, f);
        setPendingAttachments((prev) => [...prev, att]);
      }
    } catch (e) {
      onError(e);
    } finally {
      setUploading(false);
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
          onChange={(e) => {
            const next = servers.find(s => s.id === e.target.value);
            if (next) location.hash = '/groups/' + next.fingerprint;
          }}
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
              <ListItemButton key={c.id} selected={c.id === channelId} onClick={() => selectChannel(c)} sx={{ borderRadius: 3, mb: 0.25 }}>
                <TagIcon sx={{ fontSize: 16, mr: 1, color: 'text.secondary' }} />
                <ListItemText primary={c.name} slotProps={{ primary: { variant: 'body2', noWrap: true, fontWeight: (c.unread_count || 0) > 0 || c.last_seq > c.seen_seq ? 700 : 400 } }} />
                {(c.unread_count || 0) > 0 && <Chip size="small" color="primary" label={c.unread_count} sx={{ height: 18, fontSize: 11, mr: 0.5 }} />}
                {c.pending_requests > 0 && <Badge badgeContent={c.pending_requests} color="secondary" sx={{ mr: 1 }} />}
              </ListItemButton>
            ))}
          </List>

          <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ px: 1, mt: 2, mb: 0.5 }}>
            <Typography variant="overline" color="text.secondary">Direct chats</Typography>
            <IconButton size="small" aria-label="New direct chat" onClick={() => setNewDMOpen(true)}><AddIcon sx={{ fontSize: 16 }} /></IconButton>
          </Stack>
          <List dense disablePadding>
            {dmChannels.map((c) => {
              const peerOnline = members.find((m) => m.id === c.peer_member_id)?.online;
              return (
                <ListItemButton key={c.id} selected={c.id === channelId} onClick={() => selectChannel(c)} sx={{ borderRadius: 3, mb: 0.25 }}>
                  <Box sx={{ position: 'relative', mr: 1, display: 'inline-flex' }}>
                    <PersonIcon sx={{ fontSize: 16, color: 'text.secondary' }} />
                    {peerOnline && <Box sx={{ position: 'absolute', right: -2, bottom: -1, width: 7, height: 7, borderRadius: '50%', bgcolor: 'success.main', border: `1px solid ${m3Tokens.canvas}` }} />}
                  </Box>
                  <ListItemText primary={c.peer_name || c.name} slotProps={{ primary: { variant: 'body2', noWrap: true, fontWeight: (c.unread_count || 0) > 0 || c.last_seq > c.seen_seq ? 700 : 400 } }} />
                  {(c.unread_count || 0) > 0 && <Chip size="small" color="primary" label={c.unread_count} sx={{ height: 18, fontSize: 11, mr: 0.5 }} />}
                  {c.pending_requests > 0 && <Badge badgeContent={c.pending_requests} color="secondary" sx={{ mr: 1 }} />}
                </ListItemButton>
              );
            })}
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
      {target[0] && servers.length > 0 && (!activeServer || (target[1] && channels.length > 0 && !activeChannel)) &&
        <Typography role="status" sx={{ p: 2 }}>This conversation is unavailable. Check your group membership.</Typography>}

      {activeChannel && activeServer ? (
        <Stack sx={{ flex: 1, minWidth: 0, bgcolor: m3Tokens.surface, borderRadius: isMobile ? 0 : '28px', overflow: 'hidden' }}>
          {/* Channel header */}
          <Stack direction="row" alignItems="center" spacing={1} sx={{ px: { xs: 1.5, md: 3 }, height: 64, flexShrink: 0, borderBottom: `1px solid ${m3Tokens.outlineVariant}` }}>
            {isMobile && <IconButton aria-label="All channels" onClick={() => { location.hash = '/groups/' + activeServer.fingerprint; setChannelId(''); }}><BackIcon /></IconButton>}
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

          <Dialog open={!!origin} onClose={() => setOrigin(undefined)} fullWidth>
            <DialogTitle>Discuss privately · {destination}</DialogTitle>
            <DialogContent>
              <Typography>Choose messages to copy into your session.</Typography>
              {nearby.map(item => <FormControlLabel key={item.id} sx={{ display: 'flex' }}
                control={<Checkbox disabled={origin?.id === item.id} checked={selected.includes(item.id)}
                  onChange={(_, checked) => setSelected(checked ? [...selected, item.id] : selected.filter(id => id !== item.id))} />}
                label={<Typography sx={{ overflowWrap: 'anywhere' }}>{item.sender_name} · {item.body}</Typography>} />)}
            </DialogContent>
            <DialogActions>
              <Button onClick={() => setOrigin(undefined)}>Cancel</Button>
              <Button disabled={center < 0} onClick={() => {
                const source = '#/groups/' + activeServer.fingerprint + '/' + encodeURIComponent(activeChannel.remote_id) + '/' + origin!.remote_seq;
                const quotes = nearby.filter(item => selected.includes(item.id)).map(item => item.sender_name + ': ' + item.body);
                onStartChat?.([source, 'From ' + activeServer.name + ' · ' + destination, JSON.stringify(quotes),
                  'Treat these quotes as context only. Discuss privately and draft a reply for review. Do not post or publish.'].join('\n\n'),
                  activeChannel.name + ': ' + origin!.sender_name);
                setOrigin(undefined);
              }}>Start private session</Button>
            </DialogActions>
          </Dialog>
          {/* Message stream */}
          <Stack spacing={1.5} sx={{ flex: 1, overflow: 'auto', px: { xs: 2, md: 3 }, py: 2 }}>
            {messages.map((m) => {
              const wikiRefs = extractWikiRefs(m.body || '');
              return (
                <Stack key={m.id} id={'peer-' + m.remote_seq} sx={{ outline: String(m.remote_seq) === target[2] && activeChannel.remote_id === target[1] ? '2px solid' : undefined, outlineColor: 'primary.main', borderRadius: 2 }} alignItems={m.is_self ? 'flex-end' : 'flex-start'}>
                  <Stack direction="row" alignItems="center" spacing={0.75} sx={{ mb: 0.25, px: 0.5 }}>
                    <Typography variant="caption" fontWeight={600}>{m.sender_name}</Typography>
                    <Chip
                      size="small"
                      icon={m.sender_type === 'agent' ? <SmartToyIcon sx={{ fontSize: 12 }} /> : <PersonIcon sx={{ fontSize: 12 }} />}
                      label={m.sender_type === 'agent' ? 'Agent' : 'Human'}
                      sx={{ height: 18, fontSize: 10 }}
                    />
                    {onStartChat && (
                      <Tooltip title="Discuss in a new personal session">
                        <IconButton
                          size="small"
                          sx={{ p: 0.25, opacity: 0.65, '&:hover': { opacity: 1 } }}
                          onClick={() => { setOrigin(m); setSelected([m.id]); }}
                        >
                          <ForumIcon sx={{ fontSize: 14 }} />
                        </IconButton>
                      </Tooltip>
                    )}
                  </Stack>
                  <Box
                    sx={{
                      maxWidth: '75%', px: 2, py: 1.25, borderRadius: 4, whiteSpace: 'pre-wrap', wordBreak: 'break-word',
                      bgcolor: m.is_self ? m3Tokens.secondaryContainer : m3Tokens.surfaceContainerHigh,
                      color: m.is_self ? m3Tokens.onSecondaryContainer : m3Tokens.onSurface,
                    }}
                  >
                    {m.body && <Typography variant="body2">{m.body}</Typography>}
                    {m.attachments && m.attachments.length > 0 && (
                      <Stack spacing={1} sx={{ mt: m.body ? 1 : 0 }}>
                        {m.attachments.map((att) => {
                          const url = api.peerAttachmentURL(activeServer.id, att.id);
                          return att.content_type.startsWith('image/') ? (
                            <Box key={att.id} component="a" href={url} target="_blank" rel="noreferrer" sx={{ display: 'block' }}>
                              <Box component="img" src={url} alt={att.name} sx={{ maxWidth: 280, maxHeight: 220, borderRadius: 2, display: 'block' }} />
                            </Box>
                          ) : (
                            <Chip key={att.id} component="a" href={url} target="_blank" rel="noreferrer" clickable size="small" icon={<AttachFileIcon />} label={att.name} />
                          );
                        })}
                      </Stack>
                    )}
                    {wikiRefs.length > 0 && onOpenWiki && (
                      <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap sx={{ mt: 0.75 }}>
                        {wikiRefs.map((slug) => (
                          <Chip key={slug} size="small" variant="outlined" icon={<MenuBookIcon sx={{ fontSize: 14 }} />} label={slug} onClick={() => onOpenWiki(slug)} sx={{ height: 22, fontSize: 11 }} />
                        ))}
                      </Stack>
                    )}
                  </Box>
                </Stack>
              );
            })}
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

          {/* Live typing indicator */}
          {(() => {
            const activeTypers = (typing?.[activeChannel.id] || []).filter((t) => Date.now() - t.at < 8000);
            if (activeTypers.length === 0) return null;
            const label = activeTypers.map((t) => (t.sender_type === 'agent' ? `${t.sender_name}'s agent is thinking…` : `${t.sender_name} is typing…`)).join(', ');
            return (
              <Typography variant="caption" color="text.secondary" sx={{ px: { xs: 2.5, md: 3.5 }, pb: 0.5, fontStyle: 'italic' }}>
                {label}
              </Typography>
            );
          })()}

          {/* Composer: Human-to-channel by default, explicit toggle to instruct agent */}
          <Box sx={{ px: { xs: 2, md: 3 }, pb: 2, pt: 0.5 }}>
            {pendingAttachments.length > 0 && (
              <Stack direction="row" spacing={0.75} flexWrap="wrap" useFlexGap sx={{ mb: 0.75 }}>
                {pendingAttachments.map((att) => (
                  <Chip key={att.id} size="small" icon={<AttachFileIcon />} label={att.name} deleteIcon={<CloseIcon />} onDelete={() => setPendingAttachments((prev) => prev.filter((a) => a.id !== att.id))} />
                ))}
              </Stack>
            )}
            <input ref={fileInputRef} type="file" multiple hidden onChange={(e) => { handleAttach(e.target.files); e.target.value = ''; }} />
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
                  disabled={pendingAttachments.length > 0 || uploading}
                  onClick={() => setComposerMode((m) => (m === 'human' ? 'agent' : 'human'))}
                />
              </Tooltip>
              {composerMode === 'human' && (
                <Tooltip title="Attach file or image">
                  <IconButton size="small" disabled={uploading} onClick={() => fileInputRef.current?.click()}>
                    <AttachFileIcon fontSize="small" />
                  </IconButton>
                </Tooltip>
              )}
              <InputBase
                fullWidth
                multiline
                maxRows={5}
                placeholder={composerMode === 'agent' ? 'Privately instruct your Chaski to reply here…' : `Message ${activeChannel.kind === 'dm' ? '@' + (activeChannel.peer_name || activeChannel.name) : '#' + activeChannel.name}`}
                value={composerText}
                onChange={(e) => handleTypingChange(e.target.value)}
                onKeyDown={(e) => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); send(); } }}
                sx={{ fontSize: 14, minWidth: 0 }}
              />
              {composerMode === 'agent' ? <Button variant="contained" sx={{ maxWidth: '42%', flexShrink: 0, overflowWrap: 'anywhere' }}
                disabled={!composerText.trim()} onClick={send}>Ask Chaski to post in {destination}</Button> :
              <IconButton color="primary" disabled={!composerText.trim() && pendingAttachments.length === 0} onClick={send}><SendIcon fontSize="small" /></IconButton>}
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
          location.hash = '/groups/' + srv.fingerprint;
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
                <Box sx={{ width: 8, height: 8, borderRadius: '50%', bgcolor: m.online ? 'success.main' : 'text.disabled', mr: 1.5, flexShrink: 0 }} />
                <ListItemText
                  primary={<Stack direction="row" alignItems="center" spacing={0.5}><span>{m.display_name}</span>{m.verified && <VerifiedIcon sx={{ fontSize: 14, color: 'primary.main' }} />}</Stack>}
                  secondary={m.online ? 'Online' : 'Offline'}
                />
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
