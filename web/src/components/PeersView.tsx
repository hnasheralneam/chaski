import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Alert, Badge, Box, Button, Checkbox, Chip, CircularProgress, Dialog, DialogActions,
  DialogContent, DialogTitle, Divider, Drawer, FormControlLabel, IconButton, InputBase,
  List, ListItemButton, ListItemText, MenuItem, Paper, Select, Stack, Switch, TextField,
  Tooltip, Typography,
} from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import AttachFileIcon from '@mui/icons-material/AttachFile';
import BackIcon from '@mui/icons-material/ArrowBack';
import CloseIcon from '@mui/icons-material/Close';
import ContentCopyIcon from '@mui/icons-material/ContentCopyOutlined';
import ForumIcon from '@mui/icons-material/ForumOutlined';
import GroupIcon from '@mui/icons-material/GroupOutlined';
import KeyboardArrowDownIcon from '@mui/icons-material/KeyboardArrowDown';
import LockIcon from '@mui/icons-material/LockOutlined';
import LockOpenIcon from '@mui/icons-material/LockOpenOutlined';
import MenuBookIcon from '@mui/icons-material/MenuBookOutlined';
import PersonIcon from '@mui/icons-material/PersonOutline';
import RefreshIcon from '@mui/icons-material/Refresh';
import SendIcon from '@mui/icons-material/Send';
import SettingsIcon from '@mui/icons-material/SettingsOutlined';
import SmartToyIcon from '@mui/icons-material/SmartToyOutlined';
import TagIcon from '@mui/icons-material/Tag';
import VerifiedIcon from '@mui/icons-material/VerifiedOutlined';
import { api } from '../api';
import { LruCache } from '../lib/cache';
import { copyText } from '../lib/clipboard';
import type { TeamStatus } from '../lib/settings';
import type {
  PeerAttachment, PeerChannel, PeerErrorEvent, PeerGrant, PeerMember,
  PeerMessage, PeerMessageEvent, PeerRequest, PeerServer, PeerTypingEvent,
} from '../types';
import { m3Tokens } from '../theme/m3';
import { JoinServerDialog } from './JoinServerDialog';
import { Markdown } from './Markdown';
import { PeerRequestCard } from './PeerRequestCard';

interface Props {
  active?: boolean;
  isMobile: boolean;
  models: string[];
  modelLabels: Record<string, string>;
  statusVersion: number;
  lastMessage: PeerMessageEvent | null;
  lastError: PeerErrorEvent | null;
  typing?: Record<string, (PeerTypingEvent & { at: number })[]>;
  team?: TeamStatus;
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

function parseGroupHash(hash: string): [string, string, string] {
  const parts = hash.split('/').slice(2).map((p) => {
    try { return decodeURIComponent(p); } catch { return ''; }
  });
  return [parts[0] || '', parts[1] || '', parts[2] || ''];
}

function slugifyChannel(raw: string): string {
  return raw
    .toLowerCase()
    .trim()
    .replace(/^#+/, '')
    .replace(/\s+/g, '-')
    .replace(/[^a-z0-9_-]/g, '')
    .replace(/-{2,}/g, '-')
    .replace(/^[-_]+|[-_]+$/g, '')
    .slice(0, 48);
}

function formatDayLabel(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const now = new Date();
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const day = new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const diff = Math.round((today - day) / 86_400_000);
  if (diff === 0) return 'Today';
  if (diff === 1) return 'Yesterday';
  return d.toLocaleDateString(undefined, {
    month: 'short',
    day: 'numeric',
    year: d.getFullYear() !== now.getFullYear() ? 'numeric' : undefined,
  });
}

function formatTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' });
}

function sameDay(a: string, b: string): boolean {
  const da = new Date(a);
  const db = new Date(b);
  return da.getFullYear() === db.getFullYear() && da.getMonth() === db.getMonth() && da.getDate() === db.getDate();
}

function withinMinutes(a: string, b: string, mins: number): boolean {
  const diff = Math.abs(new Date(b).getTime() - new Date(a).getTime());
  return !Number.isNaN(diff) && diff <= mins * 60_000;
}

export function PeersView({
  active = true, isMobile, models, modelLabels, statusVersion, lastMessage, lastError,
  typing, team, onStartChat, onOpenWiki, onToast, onError,
}: Props) {
  const [target, setTarget] = useState<[string, string, string]>(() => parseGroupHash(location.hash));
  const [servers, setServers] = useState<PeerServer[]>([]);
  const [serversLoaded, setServersLoaded] = useState(false);
  const [managedChatUrl, setManagedChatUrl] = useState('');
  const [serverId, setServerId] = useState('');
  const [channels, setChannels] = useState<PeerChannel[]>([]);
  const [channelsLoaded, setChannelsLoaded] = useState(false);
  const [members, setMembers] = useState<PeerMember[]>([]);
  const [channelId, setChannelId] = useState('');
  const [messages, setMessages] = useState<PeerMessage[]>([]);
  const [loadingMessages, setLoadingMessages] = useState(false);
  const [requests, setRequests] = useState<PeerRequest[]>([]);
  const [grants, setGrants] = useState<PeerGrant[]>([]);
  const [effectiveGrants, setEffectiveGrants] = useState<string[]>([]);

  const [composerText, setComposerText] = useState('');
  const [composerMode, setComposerMode] = useState<'human' | 'agent'>('human');
  const [pendingAttachments, setPendingAttachments] = useState<PeerAttachment[]>([]);
  const [uploading, setUploading] = useState(false);
  const [sending, setSending] = useState(false);
  const [rejoiningTeam, setRejoiningTeam] = useState(false);

  const [joinOpen, setJoinOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [confirmLeave, setConfirmLeave] = useState(false);
  const [grantsOpen, setGrantsOpen] = useState(false);
  const [membersOpen, setMembersOpen] = useState(false);
  const [newChannelOpen, setNewChannelOpen] = useState(false);
  const [newChannelName, setNewChannelName] = useState('');
  const [newChannelBusy, setNewChannelBusy] = useState(false);
  const [newChannelErr, setNewChannelErr] = useState('');
  const [newDMOpen, setNewDMOpen] = useState(false);
  const [dmSearch, setDmSearch] = useState('');
  const [dmBusy, setDmBusy] = useState<string | null>(null);

  // Wiki sharing picker inside Grants drawer
  const [personalPages, setPersonalPages] = useState<string[]>([]);
  const [grantSlug, setGrantSlug] = useState('');
  const [grantScope, setGrantScope] = useState<'server' | 'channel' | 'user'>('channel');
  const [grantBusy, setGrantBusy] = useState(false);

  // Discuss privately dialog
  const [origin, setOrigin] = useState<PeerMessage>();
  const [selected, setSelected] = useState<string[]>([]);

  // @mention autocomplete state
  const [mentionIdx, setMentionIdx] = useState(0);

  // Scroll management
  const streamRef = useRef<HTMLDivElement>(null);
  const endRef = useRef<HTMLDivElement>(null);
  const nearBottomRef = useRef(true);
  const [unreadBelow, setUnreadBelow] = useState(false);
  const initialScrollDoneForRef = useRef('');

  const fileInputRef = useRef<HTMLInputElement>(null);
  const typingTimerRef = useRef<number | undefined>(undefined);
  const messageRequest = useRef(0);
  const channelRequest = useRef(0);
  const lastHandledErrorRef = useRef(0);
  const lastHandledMessageRef = useRef(0);
  const messageCache = useRef(new LruCache<string, { messages: PeerMessage[]; pending_requests: PeerRequest[]; effective_grants: string[] }>(20));
  const activeRef = useRef(active);
  activeRef.current = active;

  // When returning to a hidden Groups view, mark the visible channel read if new messages arrived.
  useEffect(() => {
    if (!active || !channelId || messages.length === 0) return;
    const ch = channels.find((c) => c.id === channelId);
    const lastSeq = messages[messages.length - 1]?.remote_seq ?? 0;
    if (ch && lastSeq > ch.seen_seq) {
      api.peerMarkRead(channelId, lastSeq).catch(() => {});
      setChannels((prev) => prev.map((c) => (c.id === channelId ? { ...c, seen_seq: Math.max(c.seen_seq, lastSeq), unread_count: 0 } : c)));
    }
  }, [active, channelId]); // eslint-disable-line react-hooks/exhaustive-deps

  // Listen for hash changes reactively instead of remounting the entire component!
  useEffect(() => {
    const onHash = () => {
      if (!location.hash.startsWith('#/groups')) return;
      setTarget(parseGroupHash(location.hash));
    };
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  const activeServer = useMemo(() => servers.find((s) => s.id === serverId) ?? null, [servers, serverId]);
  const activeChannel = useMemo(() => channels.find((c) => c.id === channelId) ?? null, [channels, channelId]);
  const isManagedServer = Boolean(activeServer && managedChatUrl && activeServer.url === managedChatUrl);
  const hasManagedServer = Boolean(managedChatUrl && servers.some((s) => s.url === managedChatUrl));

  const loadServers = useCallback(async () => {
    try {
      const r = await api.peerServers();
      const list = r.servers || [];
      setServers(list);
      setManagedChatUrl(r.managed_chat_url || '');
      setServersLoaded(true);
    } catch (e) {
      onError(e);
    }
  }, [onError]);

  // Resolve serverId whenever servers or target[0] changes.
  useEffect(() => {
    if (!serversLoaded) return;
    if (target[0]) {
      const matched = servers.find((s) => s.fingerprint === target[0]);
      setServerId(matched?.id ?? '');
      return;
    }
    setServerId((prev) => (prev && servers.some((s) => s.id === prev) ? prev : servers[0]?.id ?? ''));
  }, [servers, serversLoaded, target[0]]);

  const loadChannels = useCallback(async (sid: string) => {
    const req = ++channelRequest.current;
    if (!sid) {
      setChannels([]);
      setMembers([]);
      setGrants([]);
      setChannelId('');
      setChannelsLoaded(false);
      return;
    }
    try {
      const [chRes, gRes] = await Promise.all([api.peerChannels(sid), api.peerGrants({ server_id: sid })]);
      if (req !== channelRequest.current) return;
      setChannels(chRes.channels || []);
      setMembers(chRes.members || []);
      setGrants(gRes.grants || []);
      setChannelsLoaded(true);
    } catch (e) {
      onError(e);
    }
  }, [onError]);

  // Resolve channelId whenever channels or target[1] changes.
  useEffect(() => {
    if (!serverId || !channelsLoaded) {
      if (!serverId) setChannelId('');
      return;
    }
    if (target[1]) {
      const matched = channels.find((c) => c.remote_id === target[1]);
      setChannelId(matched?.id ?? '');
      return;
    }
    if (isMobile) {
      setChannelId('');
      return;
    }
    setChannelId((prev) => {
      if (prev && channels.some((c) => c.id === prev)) return prev;
      const general = channels.find((c) => c.kind === 'channel' && c.name === 'general');
      return (general ?? channels[0])?.id ?? '';
    });
  }, [serverId, channels, channelsLoaded, target[1], isMobile]);

  const loadMessages = useCallback(async (cid: string, sourceSeq?: number) => {
    const req = ++messageRequest.current;
    if (!cid) {
      setMessages([]);
      setRequests([]);
      setEffectiveGrants([]);
      setLoadingMessages(false);
      return;
    }
    const cached = !sourceSeq ? messageCache.current.get(cid) : undefined;
    if (cached) {
      setMessages(cached.messages);
      setRequests(cached.pending_requests);
      setEffectiveGrants(cached.effective_grants);
      setLoadingMessages(false);
    } else {
      setLoadingMessages(true);
    }
    try {
      const r = await api.peerMessages(cid, sourceSeq);
      if (req !== messageRequest.current) return;
      const list = r.messages || [];
      const pending_requests = r.pending_requests || [];
      const effective_grants = r.effective_grants || [];
      if (!sourceSeq) {
        messageCache.current.set(cid, { messages: list, pending_requests, effective_grants });
      }
      setMessages(list);
      setRequests(pending_requests);
      setEffectiveGrants(effective_grants);
      setLoadingMessages(false);
      const lastSeq = list[list.length - 1]?.remote_seq ?? r.channel?.last_seq ?? 0;
      if (activeRef.current && lastSeq > (r.channel?.seen_seq ?? 0)) {
        api.peerMarkRead(cid, lastSeq).catch(() => {});
        setChannels((prev) => prev.map((c) => (c.id === cid ? { ...c, seen_seq: Math.max(c.seen_seq, lastSeq), unread_count: 0 } : c)));
      }
    } catch (e) {
      if (req === messageRequest.current) setLoadingMessages(false);
      if (!cached) onError(e);
    }
  }, [onError]);

  // Initial load & status/grants/requests updates
  useEffect(() => { void loadServers(); }, [loadServers, statusVersion]);
  useEffect(() => { void loadChannels(serverId); }, [loadChannels, serverId, statusVersion]);

  // Load messages when channelId changes (or target[2] source seq changes)
  const targetSourceSeq = activeChannel?.remote_id === target[1] && target[2] ? Number(target[2]) || undefined : undefined;
  useEffect(() => {
    initialScrollDoneForRef.current = '';
    setUnreadBelow(false);
    nearBottomRef.current = true;
    void loadMessages(channelId, targetSourceSeq);
  }, [loadMessages, channelId, targetSourceSeq]);

  // Refresh pending requests / effective grants when statusVersion bumps for the active channel
  useEffect(() => {
    if (!channelId || statusVersion === 0) return;
    void loadMessages(channelId, targetSourceSeq);
  }, [statusVersion]); // eslint-disable-line react-hooks/exhaustive-deps

  // Handle real-time incoming peer_message without refetching everything!
  useEffect(() => {
    if (!lastMessage || lastMessage.at === lastHandledMessageRef.current) return;
    lastHandledMessageRef.current = lastMessage.at;
    const { channel_id: cid, server_id: sid, message: msg } = lastMessage;
    const cached = messageCache.current.get(cid);
    if (cached && !cached.messages.some((m) => m.id === msg.id || m.remote_seq === msg.remote_seq)) {
      messageCache.current.set(cid, { ...cached, messages: [...cached.messages, msg] });
    }
    if (cid === channelId) {
      setMessages((prev) => {
        if (prev.some((m) => m.id === msg.id || m.remote_seq === msg.remote_seq)) return prev;
        return [...prev, msg];
      });
      if (activeRef.current && !msg.is_self) {
        api.peerMarkRead(cid, msg.remote_seq).catch(() => {});
      }
      if (activeRef.current) {
        setChannels((prev) => prev.map((c) => (c.id === cid ? { ...c, last_seq: Math.max(c.last_seq, msg.remote_seq), seen_seq: Math.max(c.seen_seq, msg.remote_seq), unread_count: 0 } : c)));
      } else {
        setChannels((prev) => prev.map((c) => (c.id === cid ? { ...c, last_seq: Math.max(c.last_seq, msg.remote_seq), unread_count: (c.unread_count || 0) + (msg.is_self ? 0 : 1) } : c)));
      }
      if (!nearBottomRef.current && !msg.is_self) {
        setUnreadBelow(true);
      }
    } else if (sid === serverId) {
      setChannels((prev) => prev.map((c) => (c.id === cid ? {
        ...c,
        last_seq: Math.max(c.last_seq, msg.remote_seq),
        unread_count: (c.unread_count || 0) + (msg.is_self ? 0 : 1),
      } : c)));
    }
  }, [lastMessage, channelId, serverId]);

  // Surface relay errors cleanly as toasts
  useEffect(() => {
    if (!lastError || lastError.at === lastHandledErrorRef.current) return;
    lastHandledErrorRef.current = lastError.at;
    onError(new Error(lastError.error));
  }, [lastError, onError]);

  // Smart scrolling: instant on channel open, smooth on new messages only if near bottom
  useEffect(() => {
    if (!channelId || loadingMessages) return;
    if (activeServer?.fingerprint === target[0] && activeChannel?.remote_id === target[1] && target[2]) {
      const sourceEl = document.getElementById('peer-' + target[2]);
      if (sourceEl && sourceEl.dataset.focused !== 'true') {
        sourceEl.dataset.focused = 'true';
        sourceEl.scrollIntoView({ block: 'center' });
        initialScrollDoneForRef.current = channelId;
      } else if (!sourceEl && messages.length > 0 && initialScrollDoneForRef.current !== channelId) {
        initialScrollDoneForRef.current = channelId;
        onToast('Source message unavailable');
      }
      return;
    }
    if (initialScrollDoneForRef.current !== channelId) {
      initialScrollDoneForRef.current = channelId;
      endRef.current?.scrollIntoView({ behavior: 'auto' });
      nearBottomRef.current = true;
      setUnreadBelow(false);
    } else if (nearBottomRef.current) {
      endRef.current?.scrollIntoView({ behavior: 'smooth' });
    }
  }, [messages.length, requests.length, channelId, loadingMessages, target, activeServer?.fingerprint, activeChannel?.remote_id, onToast]);

  // Load personal wiki pages when opening the Grants drawer so user can share proactively
  useEffect(() => {
    if (!grantsOpen) return;
    setGrantScope(activeChannel?.kind === 'dm' ? 'user' : activeChannel ? 'channel' : 'server');
    api.wikiList().then((r) => {
      const list = (r.pages || []).filter((p) => p !== 'user');
      setPersonalPages(list);
      setGrantSlug((prev) => (prev && list.includes(prev) ? prev : list[0] || ''));
    }).catch(() => {});
  }, [grantsOpen, activeChannel]);

  // Clear typing timer on unmount or channel change
  useEffect(() => () => {
    if (typingTimerRef.current) {
      window.clearTimeout(typingTimerRef.current);
      typingTimerRef.current = undefined;
    }
  }, [channelId]);

  const selectServer = (srv: PeerServer) => {
    location.hash = '/groups/' + srv.fingerprint;
  };

  const selectChannel = (ch: PeerChannel, srv = activeServer) => {
    if (srv) location.hash = '/groups/' + srv.fingerprint + '/' + encodeURIComponent(ch.remote_id);
  };

  const handleStreamScroll = () => {
    const el = streamRef.current;
    if (!el) return;
    const dist = el.scrollHeight - el.scrollTop - el.clientHeight;
    nearBottomRef.current = dist < 140;
    if (nearBottomRef.current && unreadBelow) setUnreadBelow(false);
  };

  // @mention autocomplete calculation
  const mentionQuery = useMemo(() => {
    if (composerMode !== 'human') return null;
    const m = /(?:^|\s)@([^\s@]*)$/.exec(composerText);
    return m ? m[1].toLowerCase() : null;
  }, [composerText, composerMode]);

  const mentionCandidates = useMemo(() => {
    if (mentionQuery === null) return [];
    const items: { label: string; sub?: string; online?: boolean }[] = [
      ...members.map((m) => ({ label: m.display_name, sub: m.online ? 'Online' : 'Offline', online: m.online })),
      { label: 'chaski', sub: 'Trigger agents' },
    ];
    const seen = new Set<string>();
    return items.filter((item) => {
      const key = item.label.toLowerCase();
      if (seen.has(key)) return false;
      seen.add(key);
      return key.includes(mentionQuery);
    }).slice(0, 6);
  }, [mentionQuery, members]);

  useEffect(() => { setMentionIdx(0); }, [mentionQuery]);

  const insertMention = (name: string) => {
    setComposerText((prev) => prev.replace(/(^|\s)@[^\s@]*$/, `$1@${name} `));
  };

  const send = async () => {
    const text = composerText.trim();
    if ((!text && (composerMode === 'agent' || pendingAttachments.length === 0)) || !channelId || sending) return;
    const atts = composerMode === 'human' ? pendingAttachments : [];
    const mode = composerMode;
    setSending(true);
    setComposerText('');
    setPendingAttachments([]);
    if (typingTimerRef.current) {
      window.clearTimeout(typingTimerRef.current);
      typingTimerRef.current = undefined;
      api.peerTyping(channelId, false).catch(() => {});
    }
    try {
      await api.peerSendMessage(channelId, text, mode, atts.length ? atts : undefined);
      nearBottomRef.current = true;
      if (mode === 'agent') onToast('Asked your Chaski to reply');
    } catch (e) {
      setComposerText(text);
      setPendingAttachments(atts);
      onError(e);
    } finally {
      setSending(false);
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

  const handleCreateChannel = async () => {
    if (!activeServer || !newChannelName.trim() || newChannelBusy) return;
    setNewChannelBusy(true);
    setNewChannelErr('');
    try {
      const ch = await api.peerCreateChannel(activeServer.id, { kind: 'channel', name: newChannelName.trim() });
      setNewChannelName('');
      setNewChannelOpen(false);
      await loadChannels(activeServer.id);
      if (ch?.remote_id) selectChannel(ch);
    } catch (e) {
      setNewChannelErr(e instanceof Error ? e.message : 'Could not create channel');
    } finally {
      setNewChannelBusy(false);
    }
  };

  const handleOpenDM = async (memberId: string) => {
    if (!activeServer || dmBusy) return;
    setDmBusy(memberId);
    try {
      const ch = await api.peerCreateChannel(activeServer.id, { kind: 'dm', peer_member_id: memberId });
      setNewDMOpen(false);
      setMembersOpen(false);
      setDmSearch('');
      await loadChannels(activeServer.id);
      if (ch?.remote_id) selectChannel(ch);
    } catch (e) {
      onError(e);
    } finally {
      setDmBusy(null);
    }
  };

  const handleRejoinTeamChat = async () => {
    if (rejoiningTeam) return;
    setRejoiningTeam(true);
    try {
      const srv = await api.peerRejoinManaged();
      onToast(`Connected to ${srv.name}`);
      await loadServers();
      selectServer(srv);
    } catch (e) {
      onError(e);
    } finally {
      setRejoiningTeam(false);
    }
  };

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
      await loadChannels(activeServer.id);
      if (activeChannel) await loadMessages(activeChannel.id);
    } catch (e) {
      onError(e);
    } finally {
      setGrantBusy(false);
    }
  };

  const groupChannels = useMemo(() => channels.filter((c) => c.kind === 'channel'), [channels]);
  const dmChannels = useMemo(() => channels.filter((c) => c.kind === 'dm'), [channels]);
  const sortedMembers = useMemo(() => [...members].sort((a, b) => {
    if (Boolean(a.online) !== Boolean(b.online)) return a.online ? -1 : 1;
    return a.display_name.localeCompare(b.display_name);
  }), [members]);
  const onlineCount = useMemo(() => members.filter((m) => m.online).length, [members]);

  const destination = activeChannel?.kind === 'dm' ? '@' + (activeChannel.peer_name || activeChannel.name) : '#' + activeChannel?.name;
  const center = messages.findIndex((m) => m.id === origin?.id);
  const nearby = center < 0 ? [] : messages.slice(Math.max(0, center - 5), center + 6);
  const canSend = Boolean(activeServer && activeServer.enabled && activeServer.status === 'connected');
  const slugPreview = slugifyChannel(newChannelName);

  const statusColor = (status?: string) =>
    status === 'connected' ? 'success.main' : status === 'error' ? 'error.main' : status === 'connecting' ? 'warning.main' : 'text.disabled';

  const activeTypers = useMemo(() => {
    if (!activeChannel) return [];
    return (typing?.[activeChannel.id] || []).filter((t) => Date.now() - t.at < 8000);
  }, [typing, activeChannel]);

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
            const next = servers.find((s) => s.id === e.target.value);
            if (next) selectServer(next);
          }}
          sx={{ bgcolor: m3Tokens.surface, borderRadius: 3 }}
        >
          {servers.length === 0 && <MenuItem value="" disabled>No groups joined</MenuItem>}
          {servers.map((s) => {
            const isTeam = Boolean(managedChatUrl && s.url === managedChatUrl);
            return (
              <MenuItem key={s.id} value={s.id}>
                <Stack direction="row" alignItems="center" spacing={1} sx={{ width: '100%', minWidth: 0 }}>
                  <Box sx={{ width: 8, height: 8, borderRadius: '50%', bgcolor: statusColor(s.status), flexShrink: 0 }} />
                  <Typography variant="body2" noWrap sx={{ flex: 1 }}>{s.name}</Typography>
                  {isTeam && <Chip size="small" label="Team" variant="outlined" sx={{ height: 18, fontSize: 10 }} />}
                  {s.unread_count > 0 && <Chip size="small" color="primary" label={s.unread_count} sx={{ height: 18, fontSize: 10 }} />}
                  {s.pending_requests > 0 && <Chip size="small" color="secondary" label={s.pending_requests} sx={{ height: 18, fontSize: 10 }} />}
                </Stack>
              </MenuItem>
            );
          })}
        </Select>
        <Tooltip title="Join group server">
          <IconButton size="small" onClick={() => setJoinOpen(true)}><AddIcon fontSize="small" /></IconButton>
        </Tooltip>
        {activeServer && (
          <Tooltip title="Group settings">
            <IconButton size="small" onClick={() => { setConfirmLeave(false); setSettingsOpen(true); }}><SettingsIcon fontSize="small" /></IconButton>
          </Tooltip>
        )}
      </Stack>

      {/* Reconnect Team Chat prompt when managed chat is available but not joined */}
      {managedChatUrl && !hasManagedServer && serversLoaded && (
        <Button
          size="small"
          variant="outlined"
          startIcon={rejoiningTeam ? <CircularProgress size={14} /> : <RefreshIcon fontSize="small" />}
          disabled={rejoiningTeam}
          onClick={handleRejoinTeamChat}
          sx={{ borderRadius: 3 }}
        >
          {rejoiningTeam ? 'Connecting…' : 'Reconnect Team Chat'}
        </Button>
      )}

      {/* Channels & Direct Chats */}
      {activeServer ? (
        <Box sx={{ flex: 1, overflow: 'auto' }}>
          <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ px: 1, mb: 0.5 }}>
            <Typography variant="overline" color="text.secondary">Channels</Typography>
            <Tooltip title="New channel">
              <IconButton size="small" aria-label="New channel" onClick={() => { setNewChannelErr(''); setNewChannelOpen(true); }}>
                <AddIcon sx={{ fontSize: 16 }} />
              </IconButton>
            </Tooltip>
          </Stack>
          <List dense disablePadding>
            {groupChannels.map((c) => {
              const unread = c.unread_count || 0;
              return (
                <ListItemButton key={c.id} selected={c.id === channelId} onClick={() => selectChannel(c)} sx={{ borderRadius: 3, mb: 0.25 }}>
                  {c.role_scope ? (
                    <Tooltip title={`Restricted to role: ${c.role_scope}`}>
                      <LockIcon sx={{ fontSize: 15, mr: 1, color: 'text.secondary' }} />
                    </Tooltip>
                  ) : (
                    <TagIcon sx={{ fontSize: 16, mr: 1, color: 'text.secondary' }} />
                  )}
                  <ListItemText
                    primary={c.name}
                    slotProps={{ primary: { variant: 'body2', noWrap: true, fontWeight: unread > 0 ? 700 : 400 } }}
                  />
                  {unread > 0 && <Chip size="small" color="primary" label={unread} sx={{ height: 18, fontSize: 11, mr: 0.5 }} />}
                  {c.pending_requests > 0 && <Badge badgeContent={c.pending_requests} color="secondary" sx={{ mr: 1 }} />}
                </ListItemButton>
              );
            })}
          </List>

          <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ px: 1, mt: 2, mb: 0.5 }}>
            <Typography variant="overline" color="text.secondary">Direct chats</Typography>
            <Tooltip title="New direct chat">
              <IconButton size="small" aria-label="New direct chat" onClick={() => { setDmSearch(''); setNewDMOpen(true); }}>
                <AddIcon sx={{ fontSize: 16 }} />
              </IconButton>
            </Tooltip>
          </Stack>
          <List dense disablePadding>
            {dmChannels.map((c) => {
              const peerOnline = members.find((m) => m.id === c.peer_member_id)?.online;
              const unread = c.unread_count || 0;
              return (
                <ListItemButton key={c.id} selected={c.id === channelId} onClick={() => selectChannel(c)} sx={{ borderRadius: 3, mb: 0.25 }}>
                  <Box sx={{ position: 'relative', mr: 1, display: 'inline-flex' }}>
                    <PersonIcon sx={{ fontSize: 16, color: 'text.secondary' }} />
                    {peerOnline && (
                      <Box sx={{ position: 'absolute', right: -2, bottom: -1, width: 7, height: 7, borderRadius: '50%', bgcolor: 'success.main', border: `1px solid ${m3Tokens.canvas}` }} />
                    )}
                  </Box>
                  <ListItemText
                    primary={c.peer_name || c.name}
                    slotProps={{ primary: { variant: 'body2', noWrap: true, fontWeight: unread > 0 ? 700 : 400 } }}
                  />
                  {unread > 0 && <Chip size="small" color="primary" label={unread} sx={{ height: 18, fontSize: 11, mr: 0.5 }} />}
                  {c.pending_requests > 0 && <Badge badgeContent={c.pending_requests} color="secondary" sx={{ mr: 1 }} />}
                </ListItemButton>
              );
            })}
            {dmChannels.length === 0 && (
              <Typography variant="caption" color="text.secondary" sx={{ px: 1.5, display: 'block' }}>
                No direct chats yet
              </Typography>
            )}
          </List>
        </Box>
      ) : (
        <Stack alignItems="center" justifyContent="center" spacing={1.5} sx={{ flex: 1, px: 2, textAlign: 'center' }}>
          {!serversLoaded ? (
            <CircularProgress size={24} />
          ) : managedChatUrl ? (
            <>
              <Typography variant="body2" color="text.secondary">
                Connect to your organization’s team chat, or join an external <code>chaski-relay</code> group.
              </Typography>
              <Button variant="contained" startIcon={<RefreshIcon />} disabled={rejoiningTeam} onClick={handleRejoinTeamChat}>
                {rejoiningTeam ? 'Connecting…' : 'Connect Team Chat'}
              </Button>
              <Button size="small" startIcon={<AddIcon />} onClick={() => setJoinOpen(true)}>Join external group</Button>
            </>
          ) : (
            <>
              <Typography variant="body2" color="text.secondary">
                Join a self-hosted <code>chaski-relay</code> server to connect your Chaski with friends, clubs, or teammates.
              </Typography>
              <Button variant="contained" startIcon={<AddIcon />} onClick={() => setJoinOpen(true)}>Join group</Button>
            </>
          )}
        </Stack>
      )}
    </Stack>
  );

  const unavailableTarget = Boolean(
    target[0] && serversLoaded && (
      !activeServer || (target[1] && channelsLoaded && !activeChannel)
    ),
  );

  return (
    <Stack direction="row" sx={{ flex: 1, minHeight: 0, minWidth: 0 }}>
      {(!isMobile || !channelId) && sidebar}

      {unavailableTarget ? (
        <Stack alignItems="center" justifyContent="center" spacing={1.5} sx={{ flex: 1, bgcolor: m3Tokens.surface, borderRadius: isMobile ? 0 : '28px', p: 3 }}>
          <Typography role="status" variant="body1" color="text.secondary">
            This conversation is unavailable. Check your group membership.
          </Typography>
          <Button variant="outlined" onClick={() => { location.hash = '/groups'; }}>Back to groups</Button>
        </Stack>
      ) : activeChannel && activeServer ? (
        <Stack sx={{ flex: 1, minWidth: 0, bgcolor: m3Tokens.surface, borderRadius: isMobile ? 0 : '28px', overflow: 'hidden', position: 'relative' }}>
          {/* Channel header */}
          <Stack direction="row" alignItems="center" spacing={1} sx={{ px: { xs: 1.5, md: 3 }, height: 64, flexShrink: 0, borderBottom: `1px solid ${m3Tokens.outlineVariant}` }}>
            {isMobile && (
              <IconButton aria-label="All channels" onClick={() => { location.hash = '/groups/' + activeServer.fingerprint; }}>
                <BackIcon />
              </IconButton>
            )}
            <Stack direction="row" alignItems="center" spacing={0.75} sx={{ flex: 1, minWidth: 0 }}>
              {activeChannel.role_scope && (
                <Tooltip title={`Visible to role: ${activeChannel.role_scope}`}>
                  <LockIcon sx={{ fontSize: 18, color: 'text.secondary', flexShrink: 0 }} />
                </Tooltip>
              )}
              <Typography variant="h6" noWrap>
                {destination}
              </Typography>
              {activeChannel.role_scope && !isMobile && (
                <Chip size="small" variant="outlined" label={activeChannel.role_scope} sx={{ height: 22, fontSize: 11 }} />
              )}
            </Stack>

            <Tooltip title="Members in this group">
              <Button
                size="small"
                variant="text"
                color="inherit"
                startIcon={<GroupIcon fontSize="small" />}
                onClick={() => setMembersOpen(true)}
                sx={{ minWidth: 0, px: 1 }}
              >
                {onlineCount > 0 ? `${onlineCount}/${members.length}` : members.length}
              </Button>
            </Tooltip>

            <Tooltip title="When your Chaski replies in this channel">
              <Select
                size="small"
                value={activeChannel.activation}
                onChange={async (e) => {
                  try {
                    await api.peerUpdateChannel(activeChannel.id, { activation: e.target.value });
                    void loadChannels(activeServer.id);
                  } catch (err) { onError(err); }
                }}
                sx={{ fontSize: 13, height: 32, borderRadius: 2 }}
              >
                <MenuItem value="inherit">Default</MenuItem>
                <MenuItem value="mention_only">Mentions only</MenuItem>
                <MenuItem value="always">Auto-reply</MenuItem>
                <MenuItem value="muted">Muted</MenuItem>
              </Select>
            </Tooltip>

            <Tooltip title="Shared wiki permissions">
              <Button size="small" variant="outlined" startIcon={<LockOpenIcon fontSize="small" />} onClick={() => setGrantsOpen(true)}>
                {effectiveGrants.length} shared
              </Button>
            </Tooltip>
          </Stack>

          {/* Connection status banner */}
          {(!activeServer.enabled || activeServer.status !== 'connected') && (
            <Alert
              severity={activeServer.status === 'error' ? 'error' : 'info'}
              sx={{ borderRadius: 0, py: 0.5, px: { xs: 2, md: 3 }, flexShrink: 0 }}
              action={
                !activeServer.enabled ? (
                  <Button
                    size="small"
                    color="inherit"
                    onClick={async () => {
                      try {
                        await api.peerUpdateServer(activeServer.id, { enabled: true });
                        void loadServers();
                      } catch (e) { onError(e); }
                    }}
                  >
                    Resume
                  </Button>
                ) : activeServer.status === 'error' ? (
                  <Button
                    size="small"
                    color="inherit"
                    onClick={async () => {
                      try {
                        await api.peerUpdateServer(activeServer.id, { enabled: true });
                        void loadServers();
                      } catch (e) { onError(e); }
                    }}
                  >
                    Retry
                  </Button>
                ) : undefined
              }
            >
              {!activeServer.enabled
                ? 'Paused — your Chaski is disconnected from this group.'
                : activeServer.status === 'connecting'
                  ? `Connecting to ${activeServer.name}…`
                  : `Disconnected${activeServer.last_error ? `: ${activeServer.last_error}` : ''}`}
            </Alert>
          )}

          {/* Discuss privately dialog */}
          <Dialog open={!!origin} onClose={() => setOrigin(undefined)} fullWidth maxWidth="sm">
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
              <Button onClick={() => setOrigin(undefined)}>Cancel</Button>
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
                  setOrigin(undefined);
                }}
              >
                Start private session
              </Button>
            </DialogActions>
          </Dialog>

          {/* Message stream */}
          <Box
            ref={streamRef}
            onScroll={handleStreamScroll}
            sx={{ flex: 1, overflow: 'auto', px: { xs: 2, md: 3 }, py: 2 }}
          >
            {loadingMessages && messages.length === 0 ? (
              <Stack alignItems="center" justifyContent="center" sx={{ py: 6 }}>
                <CircularProgress size={24} />
              </Stack>
            ) : (
              <Stack spacing={0.75}>
                {messages.map((m, idx) => {
                  const prev = idx > 0 ? messages[idx - 1] : null;
                  const showDay = !prev || !sameDay(prev.created_at, m.created_at);
                  const grouped = Boolean(
                    !showDay && prev &&
                    prev.sender_id === m.sender_id &&
                    prev.sender_type === m.sender_type &&
                    withinMinutes(prev.created_at, m.created_at, 5),
                  );
                  const wikiRefs = extractWikiRefs(m.body || '');
                  const highlighted = String(m.remote_seq) === target[2] && activeChannel.remote_id === target[1];

                  return (
                    <Box key={m.id}>
                      {showDay && (
                        <Divider sx={{ my: 1.5 }}>
                          <Typography variant="caption" color="text.secondary" fontWeight={600}>
                            {formatDayLabel(m.created_at)}
                          </Typography>
                        </Divider>
                      )}
                      <Stack
                        id={'peer-' + m.remote_seq}
                        alignItems={m.is_self ? 'flex-end' : 'flex-start'}
                        sx={{
                          mt: grouped ? 0.25 : 1.25,
                          p: highlighted ? 0.75 : 0,
                          borderRadius: 3,
                          outline: highlighted ? '2px solid' : undefined,
                          outlineColor: 'primary.main',
                          '& .msg-actions': { opacity: 0, transition: 'opacity 120ms ease' },
                          '&:hover .msg-actions, &:focus-within .msg-actions': { opacity: 1 },
                        }}
                      >
                        {!grouped && (
                          <Stack direction="row" alignItems="center" spacing={0.75} sx={{ mb: 0.35, px: 0.5 }}>
                            <Typography variant="caption" fontWeight={700}>{m.sender_name}</Typography>
                            {m.sender_type === 'agent' && (
                              <Chip
                                size="small"
                                icon={<SmartToyIcon sx={{ fontSize: 12 }} />}
                                label="Agent"
                                sx={{ height: 18, fontSize: 10 }}
                              />
                            )}
                            <Tooltip title={new Date(m.created_at).toLocaleString()}>
                              <Typography variant="caption" color="text.secondary" sx={{ fontSize: 11 }}>
                                {formatTime(m.created_at)}
                              </Typography>
                            </Tooltip>
                          </Stack>
                        )}
                        <Stack direction={m.is_self ? 'row-reverse' : 'row'} alignItems="center" spacing={0.5} sx={{ maxWidth: '85%' }}>
                          <Box
                            sx={{
                              px: 2,
                              py: 1,
                              borderRadius: m.is_self ? '18px 18px 6px 18px' : '18px 18px 18px 6px',
                              bgcolor: m.is_self ? m3Tokens.secondaryContainer : m3Tokens.surfaceContainerHigh,
                              color: m.is_self ? m3Tokens.onSecondaryContainer : m3Tokens.onSurface,
                              wordBreak: 'break-word',
                              '& > div': { fontSize: 14, lineHeight: 1.5 },
                              '& p': { my: 0.35 },
                              '& p:first-of-type': { mt: 0 },
                              '& p:last-of-type': { mb: 0 },
                              '& pre': { my: 0.75 },
                              '& ul, & ol': { my: 0.5, pl: 2.5 },
                            }}
                          >
                            {m.body && <Markdown text={m.body} />}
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
                          <Stack direction="row" className="msg-actions" sx={{ flexShrink: 0 }}>
                            {m.body && (
                              <Tooltip title="Copy">
                                <IconButton
                                  size="small"
                                  aria-label="Copy message"
                                  onClick={() => {
                                    void copyText(m.body).then((ok) => { if (ok) onToast('Copied'); });
                                  }}
                                >
                                  <ContentCopyIcon sx={{ fontSize: 14 }} />
                                </IconButton>
                              </Tooltip>
                            )}
                            {onStartChat && (
                              <Tooltip title="Discuss privately with Chaski">
                                <IconButton
                                  size="small"
                                  aria-label="Discuss privately"
                                  onClick={() => { setOrigin(m); setSelected([m.id]); }}
                                >
                                  <ForumIcon sx={{ fontSize: 14 }} />
                                </IconButton>
                              </Tooltip>
                            )}
                          </Stack>
                        </Stack>
                      </Stack>
                    </Box>
                  );
                })}
                {messages.length === 0 && (
                  <Stack alignItems="center" spacing={0.75} sx={{ py: 6, textAlign: 'center' }}>
                    <Typography variant="body2" color="text.secondary">
                      No messages yet in {destination}.
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      Mention <code>@{activeServer.display_name}</code> or <code>@chaski</code> to summon agents, or switch to “Ask my agent” to privately instruct yours.
                    </Typography>
                  </Stack>
                )}
                <div ref={endRef} />
              </Stack>
            )}
          </Box>

          {/* Jump to latest pill when scrolled up */}
          {unreadBelow && (
            <Button
              size="small"
              variant="contained"
              endIcon={<KeyboardArrowDownIcon />}
              onClick={() => {
                nearBottomRef.current = true;
                setUnreadBelow(false);
                endRef.current?.scrollIntoView({ behavior: 'smooth' });
              }}
              sx={{ position: 'absolute', bottom: 88, left: '50%', transform: 'translateX(-50%)', borderRadius: 5, zIndex: 2 }}
            >
              New messages
            </Button>
          )}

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
                      void loadMessages(activeChannel.id);
                      void loadChannels(activeServer.id);
                    } catch (e) { onError(e); }
                  }}
                />
              ))}
            </Stack>
          )}

          {/* Live typing indicator */}
          {activeTypers.length > 0 && (
            <Typography variant="caption" color="text.secondary" sx={{ px: { xs: 2.5, md: 3.5 }, pb: 0.5, fontStyle: 'italic' }}>
              {activeTypers.map((t) => (t.sender_type === 'agent' ? `${t.sender_name}'s agent is thinking…` : `${t.sender_name} is typing…`)).join(', ')}
            </Typography>
          )}

          {/* Composer */}
          <Box sx={{ px: { xs: 2, md: 3 }, pb: 2, pt: 0.5, position: 'relative' }}>
            {/* @mention autocomplete popover */}
            {mentionCandidates.length > 0 && (
              <Paper
                elevation={4}
                sx={{
                  position: 'absolute',
                  bottom: '100%',
                  left: { xs: 16, md: 24 },
                  mb: 0.5,
                  minWidth: 220,
                  maxWidth: 320,
                  borderRadius: 3,
                  overflow: 'hidden',
                  zIndex: 10,
                }}
              >
                <List dense disablePadding>
                  {mentionCandidates.map((cand, i) => (
                    <ListItemButton
                      key={cand.label}
                      selected={i === mentionIdx}
                      onMouseDown={(e) => { e.preventDefault(); insertMention(cand.label); }}
                    >
                      <ListItemText
                        primary={`@${cand.label}`}
                        secondary={cand.sub}
                        slotProps={{ primary: { variant: 'body2', fontWeight: 600 }, secondary: { variant: 'caption' } }}
                      />
                    </ListItemButton>
                  ))}
                </List>
              </Paper>
            )}

            {pendingAttachments.length > 0 && (
              <Stack direction="row" spacing={0.75} flexWrap="wrap" useFlexGap sx={{ mb: 0.75 }}>
                {pendingAttachments.map((att) => (
                  <Chip
                    key={att.id}
                    size="small"
                    icon={<AttachFileIcon />}
                    label={att.name}
                    deleteIcon={<CloseIcon />}
                    onDelete={() => setPendingAttachments((prev) => prev.filter((a) => a.id !== att.id))}
                  />
                ))}
              </Stack>
            )}
            <input ref={fileInputRef} type="file" multiple hidden onChange={(e) => { void handleAttach(e.target.files); e.target.value = ''; }} />
            <Stack
              direction="row"
              alignItems="center"
              spacing={1}
              sx={{
                px: 1.5,
                py: 0.75,
                borderRadius: 5,
                bgcolor: composerMode === 'agent' ? m3Tokens.primaryContainer : m3Tokens.surfaceContainerLow,
                border: `1px solid ${m3Tokens.outlineVariant}`,
                opacity: canSend ? 1 : 0.65,
              }}
            >
              <Tooltip title={composerMode === 'human' ? 'Posting directly as you — click to privately instruct your Chaski instead' : 'Privately instructing your Chaski — click to post directly as you'}>
                <Chip
                  size="small"
                  icon={composerMode === 'agent' ? <SmartToyIcon /> : <PersonIcon />}
                  label={composerMode === 'agent' ? 'Ask my agent' : 'You'}
                  color={composerMode === 'agent' ? 'primary' : 'default'}
                  disabled={!canSend || pendingAttachments.length > 0 || uploading}
                  onClick={() => setComposerMode((m) => (m === 'human' ? 'agent' : 'human'))}
                />
              </Tooltip>
              {composerMode === 'human' && (
                <Tooltip title="Attach file or image">
                  <IconButton size="small" disabled={!canSend || uploading} onClick={() => fileInputRef.current?.click()}>
                    {uploading ? <CircularProgress size={16} /> : <AttachFileIcon fontSize="small" />}
                  </IconButton>
                </Tooltip>
              )}
              <InputBase
                fullWidth
                multiline
                maxRows={5}
                disabled={!canSend}
                placeholder={
                  !canSend
                    ? `Reconnect to ${activeServer.name} to send messages`
                    : composerMode === 'agent'
                      ? `Privately instruct your Chaski to reply in ${destination}…`
                      : `Message ${destination} (type @ to mention)`
                }
                value={composerText}
                onChange={(e) => handleTypingChange(e.target.value)}
                onKeyDown={(e) => {
                  if (mentionCandidates.length > 0) {
                    if (e.key === 'ArrowDown') {
                      e.preventDefault();
                      setMentionIdx((i) => (i + 1) % mentionCandidates.length);
                      return;
                    }
                    if (e.key === 'ArrowUp') {
                      e.preventDefault();
                      setMentionIdx((i) => (i - 1 + mentionCandidates.length) % mentionCandidates.length);
                      return;
                    }
                    if (e.key === 'Enter' || e.key === 'Tab') {
                      e.preventDefault();
                      insertMention(mentionCandidates[mentionIdx].label);
                      return;
                    }
                    if (e.key === 'Escape') {
                      e.preventDefault();
                      setComposerText((prev) => prev.replace(/@([^\s@]*)$/, '$1'));
                      return;
                    }
                  }
                  if (e.key === 'Enter' && !e.shiftKey) {
                    e.preventDefault();
                    void send();
                  }
                }}
                sx={{ fontSize: 14, minWidth: 0 }}
              />
              {composerMode === 'agent' ? (
                <Button
                  size="small"
                  variant="contained"
                  sx={{ maxWidth: '42%', flexShrink: 0, overflowWrap: 'anywhere', borderRadius: 4 }}
                  disabled={!canSend || sending || !composerText.trim()}
                  onClick={() => void send()}
                >
                  Ask Chaski
                </Button>
              ) : (
                <IconButton
                  color="primary"
                  aria-label="Send message"
                  disabled={!canSend || sending || (!composerText.trim() && pendingAttachments.length === 0)}
                  onClick={() => void send()}
                >
                  <SendIcon fontSize="small" />
                </IconButton>
              )}
            </Stack>
          </Box>
        </Stack>
      ) : !isMobile && (
        <Stack alignItems="center" justifyContent="center" sx={{ flex: 1, bgcolor: m3Tokens.surface, borderRadius: '28px' }}>
          <Typography variant="body2" color="text.secondary">Select a channel or direct chat</Typography>
        </Stack>
      )}

      {/* Join Server Dialog */}
      <JoinServerDialog
        open={joinOpen}
        defaultDisplayName={team?.display_name || team?.username || activeServer?.display_name || ''}
        onClose={() => setJoinOpen(false)}
        onJoin={async (url, name) => {
          const srv = await api.peerJoinServer(url, name);
          onToast(`Joined ${srv.name}`);
          await loadServers();
          selectServer(srv);
        }}
      />

      {/* New Channel Dialog */}
      <Dialog open={newChannelOpen} onClose={() => !newChannelBusy && setNewChannelOpen(false)} maxWidth="xs" fullWidth>
        <DialogTitle>New channel</DialogTitle>
        <DialogContent>
          <Stack spacing={1.5} sx={{ pt: 1 }}>
            <TextField
              autoFocus
              fullWidth
              label="Channel name"
              placeholder="engineering-updates"
              value={newChannelName}
              onChange={(e) => { setNewChannelName(e.target.value); setNewChannelErr(''); }}
              onKeyDown={(e) => { if (e.key === 'Enter') void handleCreateChannel(); }}
              disabled={newChannelBusy}
              helperText={slugPreview ? `Will be created as #${slugPreview}` : 'Letters, numbers, dashes, or underscores'}
            />
            {newChannelErr && <Alert severity="error">{newChannelErr}</Alert>}
          </Stack>
        </DialogContent>
        <DialogActions sx={{ px: 3, pb: 2 }}>
          <Button onClick={() => setNewChannelOpen(false)} disabled={newChannelBusy}>Cancel</Button>
          <Button variant="contained" disabled={!slugPreview || newChannelBusy} onClick={() => void handleCreateChannel()}>
            {newChannelBusy ? 'Creating…' : 'Create'}
          </Button>
        </DialogActions>
      </Dialog>

      {/* Start DM Dialog */}
      <Dialog open={newDMOpen} onClose={() => !dmBusy && setNewDMOpen(false)} maxWidth="xs" fullWidth>
        <DialogTitle>Start a direct chat</DialogTitle>
        <DialogContent>
          <TextField
            autoFocus
            fullWidth
            size="small"
            placeholder="Filter members…"
            value={dmSearch}
            onChange={(e) => setDmSearch(e.target.value)}
            sx={{ mt: 0.5, mb: 1 }}
          />
          <List dense sx={{ maxHeight: 320, overflow: 'auto' }}>
            {sortedMembers
              .filter((m) => m.id !== activeServer?.member_id)
              .filter((m) => !dmSearch.trim() || m.display_name.toLowerCase().includes(dmSearch.trim().toLowerCase()))
              .map((m) => (
                <ListItemButton key={m.id} disabled={Boolean(dmBusy)} onClick={() => void handleOpenDM(m.id)} sx={{ borderRadius: 2 }}>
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
                  {dmBusy === m.id && <CircularProgress size={16} />}
                </ListItemButton>
              ))}
            {sortedMembers.filter((m) => m.id !== activeServer?.member_id).length === 0 && (
              <Typography variant="body2" color="text.secondary" sx={{ py: 2, textAlign: 'center' }}>
                No other members have joined yet.
              </Typography>
            )}
          </List>
        </DialogContent>
        <DialogActions><Button onClick={() => setNewDMOpen(false)}>Close</Button></DialogActions>
      </Dialog>

      {/* Group Settings Dialog */}
      <Dialog open={settingsOpen && Boolean(activeServer)} onClose={() => setSettingsOpen(false)} maxWidth="xs" fullWidth>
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
                        void loadServers();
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
                    void loadServers();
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
                    void loadServers();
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
                      void loadServers();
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
                          setSettingsOpen(false);
                          setConfirmLeave(false);
                          location.hash = '/groups';
                          void loadServers();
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
        <DialogActions><Button onClick={() => setSettingsOpen(false)}>Done</Button></DialogActions>
      </Dialog>

      {/* Members Drawer */}
      <Drawer anchor="right" open={membersOpen} onClose={() => setMembersOpen(false)}>
        <Box sx={{ width: 300, p: 2.5 }}>
          <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ mb: 1.5 }}>
            <Typography variant="h6">Members ({members.length})</Typography>
            <IconButton size="small" onClick={() => setMembersOpen(false)}><CloseIcon fontSize="small" /></IconButton>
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
                    <Button size="small" disabled={Boolean(dmBusy)} onClick={() => void handleOpenDM(m.id)}>
                      Message
                    </Button>
                  )}
                </Stack>
              );
            })}
          </List>
        </Box>
      </Drawer>

      {/* Shared Wiki Pages Drawer */}
      <Drawer anchor="right" open={grantsOpen} onClose={() => setGrantsOpen(false)}>
        <Box sx={{ width: 340, p: 2.5 }}>
          <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ mb: 1 }}>
            <Typography variant="h6">Shared wiki pages</Typography>
            <IconButton size="small" onClick={() => setGrantsOpen(false)}><CloseIcon fontSize="small" /></IconButton>
          </Stack>
          <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 2 }}>
            Your Chaski only sees pages explicitly shared here. Revoking a page immediately resets your agent’s context for affected channels.
          </Typography>

          {/* Proactive Share Form */}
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
                      if (activeServer) void loadChannels(activeServer.id);
                      if (activeChannel) void loadMessages(activeChannel.id);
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
    </Stack>
  );
}
