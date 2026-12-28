import { useCallback, useMemo, useState } from 'react';
import {
  Alert, Button, Chip, IconButton, MenuItem, Select, Stack, Tooltip, Typography,
} from '@mui/material';
import BackIcon from '@mui/icons-material/ArrowBack';
import GroupIcon from '@mui/icons-material/GroupOutlined';
import LockIcon from '@mui/icons-material/LockOutlined';
import LockOpenIcon from '@mui/icons-material/LockOpenOutlined';
import { api } from '../api';
import type { TeamStatus } from '../lib/settings';
import { m3Tokens } from '../theme/m3';
import type {
  PeerErrorEvent, PeerMessage, PeerMessageEvent, PeerTypingEvent,
} from '../types';
import { JoinServerDialog } from './JoinServerDialog';
import { SitePanel } from './SitePanel';
import { PeerRequestCard } from './PeerRequestCard';
import { PeerComposer } from './peers/PeerComposer';
import {
  DiscussPrivatelyDialog, GroupSettingsDialog, NewChannelDialog, StartDMDialog,
} from './peers/PeerDialogs';
import { MembersDrawer, SharedWikiDrawer } from './peers/PeerDrawers';
import { PeerMessageStream } from './peers/PeerMessageStream';
import { PeersSidebar } from './peers/PeersSidebar';
import { usePeersData } from './peers/usePeersData';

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

export function PeersView({
  active = true, isMobile, models, modelLabels, statusVersion, lastMessage, lastError,
  typing, team, onStartChat, onOpenWiki, onToast, onError,
}: Props) {
  const data = usePeersData({
    active, isMobile, statusVersion, lastMessage, lastError, onToast, onError,
  });

  const {
    target, servers, serversLoaded, managedChatUrl, serverId, activeServer,
    isManagedServer, hasManagedServer, groupChannels, dmChannels, members,
    sortedMembers, onlineCount, channelId, activeChannel, messages, loadingMessages,
    requests, grants, effectiveGrants, rejoiningTeam, unavailableTarget,
    nearBottomRef, unreadBelow, setUnreadBelow, initialScrollDoneForRef,
    loadServers, loadChannels, loadMessages, selectServer, selectChannel, handleRejoinTeamChat,
  } = data;

  const [joinOpen, setJoinOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [grantsOpen, setGrantsOpen] = useState(false);
  const [membersOpen, setMembersOpen] = useState(false);
  const [newChannelOpen, setNewChannelOpen] = useState(false);
  const [newDMOpen, setNewDMOpen] = useState(false);
  const [dmBusy, setDmBusy] = useState<string | null>(null);
  const [origin, setOrigin] = useState<PeerMessage>();
  const [selected, setSelected] = useState<string[]>([]);
  const [previewSiteUrl, setPreviewSiteUrl] = useState<string | null>(null);

  const handleDiscuss = useCallback((m: PeerMessage) => {
    setOrigin(m);
    setSelected([m.id]);
  }, []);

  const handleOpenDM = async (memberId: string) => {
    if (!activeServer || dmBusy) return;
    setDmBusy(memberId);
    try {
      const ch = await api.peerCreateChannel(activeServer.id, { kind: 'dm', peer_member_id: memberId });
      setNewDMOpen(false);
      setMembersOpen(false);
      await loadChannels(activeServer.id);
      if (ch?.remote_id) selectChannel(ch);
    } catch (e) {
      onError(e);
    } finally {
      setDmBusy(null);
    }
  };

  const destination = activeChannel?.kind === 'dm'
    ? '@' + (activeChannel.peer_name || activeChannel.name)
    : '#' + activeChannel?.name;
  const canSend = Boolean(activeServer && activeServer.enabled && activeServer.status === 'connected');

  const activeTypers = useMemo(() => {
    if (!activeChannel) return [];
    return (typing?.[activeChannel.id] || []).filter((t) => Date.now() - t.at < 8000);
  }, [typing, activeChannel]);

  return (
    <Stack direction="row" sx={{ flex: 1, minHeight: 0, minWidth: 0 }}>
      {!activeChannel && (
        <Typography component="h1" variant="h6" sx={{ position: 'absolute', width: 1, height: 1, overflow: 'hidden', clip: 'rect(0 0 0 0)', clipPath: 'inset(50%)', whiteSpace: 'nowrap' }}>
          Groups
        </Typography>
      )}
      {(!isMobile || !channelId) && (
        <PeersSidebar
          isMobile={isMobile}
          servers={servers}
          serversLoaded={serversLoaded}
          managedChatUrl={managedChatUrl}
          hasManagedServer={hasManagedServer}
          serverId={serverId}
          activeServer={activeServer}
          groupChannels={groupChannels}
          dmChannels={dmChannels}
          members={members}
          channelId={channelId}
          rejoiningTeam={rejoiningTeam}
          onSelectServer={selectServer}
          onSelectChannel={selectChannel}
          onOpenJoin={() => setJoinOpen(true)}
          onOpenSettings={() => setSettingsOpen(true)}
          onOpenNewChannel={() => setNewChannelOpen(true)}
          onOpenNewDM={() => setNewDMOpen(true)}
          onRejoinTeamChat={() => void handleRejoinTeamChat()}
        />
      )}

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
              <Typography component="h1" variant="h6" noWrap>{destination}</Typography>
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
                aria-label={`Members in this group: ${onlineCount > 0 ? `${onlineCount}/${members.length}` : members.length}`}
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
                inputProps={{ 'aria-label': 'When Chaski replies in this channel' }}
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
              <Button size="small" variant="outlined" startIcon={<LockOpenIcon fontSize="small" />} aria-label={`Shared wiki permissions: ${effectiveGrants.length} shared`} onClick={() => setGrantsOpen(true)}>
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
                !activeServer.enabled || activeServer.status === 'error' ? (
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
                    {!activeServer.enabled ? 'Resume' : 'Retry'}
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

          <DiscussPrivatelyDialog
            origin={origin}
            selected={selected}
            setSelected={setSelected}
            messages={messages}
            activeServer={activeServer}
            activeChannel={activeChannel}
            destination={destination}
            onClose={() => setOrigin(undefined)}
            onStartChat={onStartChat}
          />

          <PeerMessageStream
            activeServer={activeServer}
            activeChannel={activeChannel}
            destination={destination}
            target={target}
            messages={messages}
            requestsCount={requests.length}
            loadingMessages={loadingMessages}
            nearBottomRef={nearBottomRef}
            unreadBelow={unreadBelow}
            setUnreadBelow={setUnreadBelow}
            initialScrollDoneForRef={initialScrollDoneForRef}
            onOpenWiki={onOpenWiki}
            onOpenSite={(url) => setPreviewSiteUrl(url)}
            onDiscuss={onStartChat ? handleDiscuss : undefined}
            onToast={onToast}
          />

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

          <PeerComposer
            key={activeChannel.id}
            activeServer={activeServer}
            channelId={activeChannel.id}
            destination={destination}
            members={members}
            canSend={canSend}
            nearBottomRef={nearBottomRef}
            onToast={onToast}
            onError={onError}
          />
        </Stack>
      ) : !isMobile && (
        <Stack alignItems="center" justifyContent="center" sx={{ flex: 1, bgcolor: m3Tokens.surface, borderRadius: '28px' }}>
          <Typography variant="body2" color="text.secondary">Select a channel or direct chat</Typography>
        </Stack>
      )}

      {previewSiteUrl && (
        <SitePanel
          open={Boolean(previewSiteUrl)}
          isMobile={isMobile}
          docked={!isMobile}
          externalUrl={previewSiteUrl}
          title="Shared App"
          onClose={() => setPreviewSiteUrl(null)}
          onToast={onToast}
          onError={onError}
        />
      )}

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

      <NewChannelDialog
        open={newChannelOpen}
        activeServer={activeServer}
        onClose={() => setNewChannelOpen(false)}
        onCreated={async (ch) => {
          if (activeServer) await loadChannels(activeServer.id);
          if (ch?.remote_id) selectChannel(ch);
        }}
      />

      <StartDMDialog
        open={newDMOpen}
        activeServer={activeServer}
        sortedMembers={sortedMembers}
        dmBusy={dmBusy}
        onClose={() => setNewDMOpen(false)}
        onSelectMember={(memberId) => void handleOpenDM(memberId)}
      />

      <GroupSettingsDialog
        open={settingsOpen}
        activeServer={activeServer}
        isManagedServer={isManagedServer}
        models={models}
        modelLabels={modelLabels}
        onClose={() => setSettingsOpen(false)}
        onReloadServers={loadServers}
        onError={onError}
      />

      <MembersDrawer
        open={membersOpen}
        members={members}
        sortedMembers={sortedMembers}
        activeServer={activeServer}
        dmBusy={dmBusy}
        onClose={() => setMembersOpen(false)}
        onOpenDM={(memberId) => void handleOpenDM(memberId)}
      />

      <SharedWikiDrawer
        open={grantsOpen}
        activeServer={activeServer}
        activeChannel={activeChannel}
        grants={grants}
        onClose={() => setGrantsOpen(false)}
        onChanged={async () => {
          if (activeServer) await loadChannels(activeServer.id);
          if (activeChannel) await loadMessages(activeChannel.id);
        }}
        onToast={onToast}
        onError={onError}
      />
    </Stack>
  );
}
