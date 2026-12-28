import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { api } from '../../api';
import { LruCache } from '../../lib/cache';
import type {
  PeerChannel, PeerErrorEvent, PeerGrant, PeerMember,
  PeerMessage, PeerMessageEvent, PeerRequest, PeerServer,
} from '../../types';
import { parseGroupHash } from './helpers';

interface UsePeersDataArgs {
  active: boolean;
  isMobile: boolean;
  statusVersion: number;
  lastMessage: PeerMessageEvent | null;
  lastError: PeerErrorEvent | null;
  onToast: (msg: string) => void;
  onError: (e: unknown) => void;
}

type CachedChannel = {
  messages: PeerMessage[];
  pending_requests: PeerRequest[];
  effective_grants: string[];
};

export function usePeersData({
  active, isMobile, statusVersion, lastMessage, lastError, onToast, onError,
}: UsePeersDataArgs) {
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
  const [rejoiningTeam, setRejoiningTeam] = useState(false);

  const nearBottomRef = useRef(true);
  const [unreadBelow, setUnreadBelow] = useState(false);
  const initialScrollDoneForRef = useRef('');

  const serverRequest = useRef(0);
  const channelRequest = useRef(0);
  const messageRequest = useRef(0);
  const lastHandledErrorRef = useRef(0);
  const lastHandledMessageRef = useRef(0);
  const messageCache = useRef(new LruCache<string, CachedChannel>(20));
  const activeRef = useRef(active);
  activeRef.current = active;
  const wasActiveRef = useRef(active);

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

  // Listen for hash changes reactively instead of remounting the entire component.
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
    const req = ++serverRequest.current;
    try {
      const r = await api.peerServers();
      if (req !== serverRequest.current) return;
      const list = r.servers || [];
      setServers(list);
      setManagedChatUrl(r.managed_chat_url || '');
      setServersLoaded(true);
    } catch (e) {
      if (req === serverRequest.current) onError(e);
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
      if (req === channelRequest.current) onError(e);
    }
  }, [onError]);

  // Reset channelsLoaded when switching serverId so stale channels don't flash "conversation unavailable".
  useEffect(() => {
    setChannelsLoaded(false);
  }, [serverId]);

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

  // Refresh servers/channels/messages whenever active flips false -> true so missed messages while frozen are caught up.
  useEffect(() => {
    const returned = active && !wasActiveRef.current;
    wasActiveRef.current = active;
    if (!returned) return;
    if (lastMessage && lastMessage.at !== lastHandledMessageRef.current) {
      lastHandledMessageRef.current = lastMessage.at;
    }
    void loadServers();
    if (serverId) void loadChannels(serverId);
    if (channelId) void loadMessages(channelId, targetSourceSeq);
  }, [active, lastMessage, serverId, channelId, targetSourceSeq, loadServers, loadChannels, loadMessages]);

  // Handle real-time incoming peer_message without refetching everything.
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

  const selectServer = useCallback((srv: PeerServer) => {
    location.hash = '/groups/' + srv.fingerprint;
  }, []);

  const selectChannel = useCallback((ch: PeerChannel, srv = activeServer) => {
    if (srv) location.hash = '/groups/' + srv.fingerprint + '/' + encodeURIComponent(ch.remote_id);
  }, [activeServer]);

  const handleRejoinTeamChat = useCallback(async () => {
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
  }, [rejoiningTeam, onToast, onError, loadServers, selectServer]);

  const groupChannels = useMemo(() => channels.filter((c) => c.kind === 'channel'), [channels]);
  const dmChannels = useMemo(() => channels.filter((c) => c.kind === 'dm'), [channels]);
  const sortedMembers = useMemo(() => [...members].sort((a, b) => {
    if (Boolean(a.online) !== Boolean(b.online)) return a.online ? -1 : 1;
    return a.display_name.localeCompare(b.display_name);
  }), [members]);
  const onlineCount = useMemo(() => members.filter((m) => m.online).length, [members]);

  const unavailableTarget = Boolean(
    target[0] && serversLoaded && (
      !activeServer || (target[1] && channelsLoaded && !activeChannel)
    ),
  );

  return {
    target,
    servers,
    serversLoaded,
    managedChatUrl,
    serverId,
    activeServer,
    isManagedServer,
    hasManagedServer,
    channels,
    channelsLoaded,
    groupChannels,
    dmChannels,
    members,
    sortedMembers,
    onlineCount,
    channelId,
    activeChannel,
    messages,
    loadingMessages,
    requests,
    grants,
    effectiveGrants,
    rejoiningTeam,
    unavailableTarget,
    nearBottomRef,
    unreadBelow,
    setUnreadBelow,
    initialScrollDoneForRef,
    loadServers,
    loadChannels,
    loadMessages,
    selectServer,
    selectChannel,
    handleRejoinTeamChat,
  };
}
