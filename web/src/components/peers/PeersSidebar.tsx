import {
  Badge, Box, Button, Chip, CircularProgress, IconButton, List, ListItemButton,
  ListItemText, MenuItem, Select, Stack, Tooltip, Typography,
} from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import LockIcon from '@mui/icons-material/LockOutlined';
import PersonIcon from '@mui/icons-material/PersonOutline';
import RefreshIcon from '@mui/icons-material/Refresh';
import SettingsIcon from '@mui/icons-material/SettingsOutlined';
import TagIcon from '@mui/icons-material/Tag';
import { m3Tokens } from '../../theme/m3';
import type { PeerChannel, PeerMember, PeerServer } from '../../types';
import { statusColor } from './helpers';

interface Props {
  isMobile: boolean;
  servers: PeerServer[];
  serversLoaded: boolean;
  managedChatUrl: string;
  hasManagedServer: boolean;
  serverId: string;
  activeServer: PeerServer | null;
  groupChannels: PeerChannel[];
  dmChannels: PeerChannel[];
  members: PeerMember[];
  channelId: string;
  rejoiningTeam: boolean;
  onSelectServer: (srv: PeerServer) => void;
  onSelectChannel: (ch: PeerChannel) => void;
  onOpenJoin: () => void;
  onOpenSettings: () => void;
  onOpenNewChannel: () => void;
  onOpenNewDM: () => void;
  onRejoinTeamChat: () => void;
}

export function PeersSidebar({
  isMobile, servers, serversLoaded, managedChatUrl, hasManagedServer,
  serverId, activeServer, groupChannels, dmChannels, members, channelId,
  rejoiningTeam, onSelectServer, onSelectChannel, onOpenJoin, onOpenSettings,
  onOpenNewChannel, onOpenNewDM, onRejoinTeamChat,
}: Props) {
  return (
    <Stack sx={{ width: isMobile ? '100%' : 272, height: '100%', flexShrink: 0, bgcolor: m3Tokens.canvas, p: 1.5, gap: 1.5 }}>
      {/* Group switcher */}
      <Stack direction="row" alignItems="center" spacing={0.5}>
        <Select
          size="small"
          fullWidth
          displayEmpty
          value={serverId}
          inputProps={{ 'aria-label': 'Group server' }}
          onChange={(e) => {
            const next = servers.find((s) => s.id === e.target.value);
            if (next) onSelectServer(next);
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
          <IconButton size="small" onClick={onOpenJoin}><AddIcon fontSize="small" /></IconButton>
        </Tooltip>
        {activeServer && (
          <Tooltip title="Group settings">
            <IconButton size="small" onClick={onOpenSettings}><SettingsIcon fontSize="small" /></IconButton>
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
          onClick={onRejoinTeamChat}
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
              <IconButton size="small" aria-label="New channel" onClick={onOpenNewChannel}>
                <AddIcon sx={{ fontSize: 16 }} />
              </IconButton>
            </Tooltip>
          </Stack>
          <List dense disablePadding>
            {groupChannels.map((c) => {
              const unread = c.unread_count || 0;
              return (
                <Box key={c.id} component="li" sx={{ listStyle: 'none' }}>
                  <ListItemButton selected={c.id === channelId} onClick={() => onSelectChannel(c)} sx={{ borderRadius: 3, mb: 0.25 }}>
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
                </Box>
              );
            })}
          </List>

          <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ px: 1, mt: 2, mb: 0.5 }}>
            <Typography variant="overline" color="text.secondary">Direct chats</Typography>
            <Tooltip title="New direct chat">
              <IconButton size="small" aria-label="New direct chat" onClick={onOpenNewDM}>
                <AddIcon sx={{ fontSize: 16 }} />
              </IconButton>
            </Tooltip>
          </Stack>
          <List dense disablePadding>
            {dmChannels.map((c) => {
              const peerOnline = members.find((m) => m.id === c.peer_member_id)?.online;
              const unread = c.unread_count || 0;
              return (
                <Box key={c.id} component="li" sx={{ listStyle: 'none' }}>
                  <ListItemButton selected={c.id === channelId} onClick={() => onSelectChannel(c)} sx={{ borderRadius: 3, mb: 0.25 }}>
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
                </Box>
              );
            })}
            {dmChannels.length === 0 && (
              <Typography component="li" variant="caption" color="text.secondary" sx={{ listStyle: 'none', px: 1.5, display: 'block' }}>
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
              <Button variant="contained" startIcon={<RefreshIcon />} disabled={rejoiningTeam} onClick={onRejoinTeamChat}>
                {rejoiningTeam ? 'Connecting…' : 'Connect Team Chat'}
              </Button>
              <Button size="small" startIcon={<AddIcon />} onClick={onOpenJoin}>Join external group</Button>
            </>
          ) : (
            <>
              <Typography variant="body2" color="text.secondary">
                Join a self-hosted <code>chaski-relay</code> server to connect your Chaski with friends, clubs, or teammates.
              </Typography>
              <Button variant="contained" startIcon={<AddIcon />} onClick={onOpenJoin}>Join group</Button>
            </>
          )}
        </Stack>
      )}
    </Stack>
  );
}
