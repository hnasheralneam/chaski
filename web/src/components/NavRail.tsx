import { useState, type MouseEvent } from 'react';
import { Badge, BottomNavigation, BottomNavigationAction, Box, ButtonBase, Chip, Divider, Fab, LinearProgress, ListItemIcon, Menu, MenuItem, Stack, Tooltip, Typography } from '@mui/material';
import KeyIcon from '@mui/icons-material/VpnKeyOutlined';
import UpgradeIcon from '@mui/icons-material/SystemUpdateAltOutlined';
import AddIcon from '@mui/icons-material/Add';
import SearchIcon from '@mui/icons-material/Search';
import ChatIcon from '@mui/icons-material/ChatBubbleOutline';
import GroupsIcon from '@mui/icons-material/GroupsOutlined';
import WebAssetIcon from '@mui/icons-material/WebAssetOutlined';
import BookIcon from '@mui/icons-material/MenuBookOutlined';
import TuneIcon from '@mui/icons-material/Tune';
import ScheduleIcon from '@mui/icons-material/ScheduleOutlined';
import UsageIcon from '@mui/icons-material/BarChart';
import BellIcon from '@mui/icons-material/NotificationsOutlined';
import AccountIcon from '@mui/icons-material/AccountCircleOutlined';
import LogoutIcon from '@mui/icons-material/Logout';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import MoreIcon from '@mui/icons-material/MoreHoriz';
import SettingsIcon from '@mui/icons-material/SettingsOutlined';
import { useAppearance } from '../theme/appearance';
import { m3Tokens, motion, rounded } from '../theme/m3';
import { pluginIcon } from '../lib/pluginIcons';
import type { TeamStatus } from '../lib/settings';
import type { PluginSummary } from '../types';

export type View = 'chat' | 'groups' | 'sites' | 'tasks' | 'wiki' | 'tools' | 'usage' | 'settings' | 'plugin';

/** Where work happens, then what is only visited now and then. The rail puts the first, Sessions, right under New session. Keywords help the command palette find them. */
const WORK = [
  { view: 'chat' as const, label: 'Sessions', keywords: 'chat', Icon: ChatIcon },
  { view: 'groups' as const, label: 'Groups', keywords: 'peers servers channels dm network', Icon: GroupsIcon },
  { view: 'sites' as const, label: 'Sites', keywords: 'apps artifacts preview deploy share', Icon: WebAssetIcon },
  { view: 'tasks' as const, label: 'Tasks', keywords: 'schedule cron', Icon: ScheduleIcon },
  { view: 'wiki' as const, label: 'Wiki', keywords: 'notes pages', Icon: BookIcon },
];
const MANAGE = [
  { view: 'usage' as const, label: 'Usage', keywords: 'tokens stats telemetry', Icon: UsageIcon },
  { view: 'tools' as const, label: 'Tools', keywords: 'mcp system prompt', Icon: TuneIcon },
  { view: 'settings' as const, label: 'Settings', keywords: 'config preferences models appearance', Icon: SettingsIcon },
];
export const DESTINATIONS = [...WORK, ...MANAGE];

const pluginKey = (id: string) => `plugin:${id}`;
const withPage = (plugins: PluginSummary[]) => plugins.filter((p) => p.enabled && p.has_ui);

/** What Settings offers to hide. Sessions is home, and Settings is the way to bring items back. */
export const hideable = (plugins: PluginSummary[], sitesEnabled = true) => [
  ...DESTINATIONS.filter((d) => d.view !== 'chat' && d.view !== 'settings' && (sitesEnabled || d.view !== 'sites')).map((d) => ({ key: d.view as string, label: d.label })),
  ...withPage(plugins).map((p) => ({ key: pluginKey(p.id), label: p.nav || p.name })),
];

/** The items to show. A hidden page that is open, say from the command palette, shows until it is left. */
function useShown(view: View, pluginId: string | null, plugins: PluginSummary[], sitesEnabled = true) {
  const { hidden } = useAppearance();
  return {
    shows: (v: View) => {
      if (v === 'sites' && !sitesEnabled) return false;
      return v === 'chat' || v === 'settings' || v === view || !hidden.includes(v);
    },
    uiPlugins: withPage(plugins).filter((p) => (view === 'plugin' && pluginId === p.id) || !hidden.includes(pluginKey(p.id))),
  };
}

const SHORTCUT = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘K' : 'Ctrl+K';

interface RailProps {
  view: View;
  pluginId: string | null;
  plugins: PluginSummary[];
  sitesEnabled?: boolean;
  onNavigate: (view: View, id?: string | null) => void;
  onNew: () => void;
  onSearch: () => void;
  unread: number;
  groupsUnread?: number;
  /** A session waits for the user. */
  needsAttention: boolean;
  /** A newer build of Chaski can be installed. */
  updateReady: boolean;
  /** Opens past notifications next to the element. */
  onNotices: (anchor: HTMLElement) => void;
  /** Present when the user is signed in (access token or managed SSO). */
  onLogout?: () => void;
  /** Present when this instance is managed by Chaski Enterprise. */
  relayUrl?: string;
  team?: TeamStatus;
  onUpgradeWorkspace?: () => void;
}

function consoleLink(base: string, hash = '') {
  const clean = base.replace(/\/+$/, '');
  const ret = encodeURIComponent(window.location.pathname + window.location.hash);
  return `${clean}/?return_to=${ret}${hash}`;
}

function fmtTokens(n: number) {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
  return String(n);
}

function QuotaMeter({ team }: { team: TeamStatus }) {
  const l = team.usage_limit;
  if (!l?.enabled || (!l.daily_limit && !l.monthly_limit)) return null;
  const rows: { label: string; used: number; limit: number }[] = [];
  if (l.daily_limit > 0) rows.push({ label: 'Daily quota', used: l.daily_used, limit: l.daily_limit });
  if (l.monthly_limit > 0) rows.push({ label: 'Monthly quota', used: l.monthly_used, limit: l.monthly_limit });
  return (
    <Box sx={{ px: 2, py: 1, minWidth: 210 }}>
      {rows.map((r) => {
        const pct = Math.min(100, Math.round((r.used / r.limit) * 100));
        return (
          <Box key={r.label} sx={{ mb: 0.75, '&:last-child': { mb: 0 } }}>
            <Stack direction="row" justifyContent="space-between" sx={{ mb: 0.25 }}>
              <Typography variant="caption" color="text.secondary">{r.label}</Typography>
              <Typography variant="caption" fontWeight={600}>{fmtTokens(r.used)} / {fmtTokens(r.limit)}</Typography>
            </Stack>
            <LinearProgress variant="determinate" value={pct} color={pct >= 90 ? 'error' : pct >= 75 ? 'warning' : 'primary'} sx={{ height: 5, borderRadius: 3 }} />
          </Box>
        );
      })}
    </Box>
  );
}

/** Why a destination has a dot, if it has one. */
const markFor = (view: View, { needsAttention, updateReady }: Pick<RailProps, 'needsAttention' | 'updateReady'>) =>
  view === 'chat' && needsAttention ? 'needs your attention' : view === 'settings' && updateReady ? 'update available' : undefined;
const markedLabel = (label: string, mark?: string) => (mark ? `${label}, ${mark}` : undefined);

function RailItem({ label, Icon, selected, badge = 0, mark, onClick }: { label: string; Icon: typeof ChatIcon; selected?: boolean; badge?: number; mark?: string; onClick: (e: MouseEvent<HTMLElement>) => void }) {
  return (
    <ButtonBase
      onClick={onClick}
      aria-current={selected ? 'page' : undefined}
      aria-label={markedLabel(label, mark)}
      title={mark && mark[0].toUpperCase() + mark.slice(1)}
      sx={{
        flexDirection: 'column', gap: 0.1, width: 76, py: 0.15, borderRadius: 3,
        color: selected ? m3Tokens.onSurface : m3Tokens.onSurfaceVariant,
        '&:hover .pill, &.Mui-focusVisible .pill': { bgcolor: selected ? m3Tokens.secondaryContainer : m3Tokens.surfaceContainerHighest },
        '&:active .pill': { borderRadius: '10px' },
      }}
    >
      <Box className="pill" sx={{ display: 'grid', placeItems: 'center', width: selected ? 58 : 46, height: 26, borderRadius: '13px', bgcolor: selected ? m3Tokens.secondaryContainer : 'transparent', color: selected ? m3Tokens.onSecondaryContainer : 'inherit', transition: `width ${motion.fast}, border-radius ${motion.fast}, background-color ${motion.effects}` }}>
        {mark || badge > 0 ? (
          <Badge variant={mark ? 'dot' : 'standard'} badgeContent={mark ? 1 : badge} color="primary"><Icon sx={{ fontSize: 21 }} /></Badge>
        ) : (
          <Icon sx={{ fontSize: 21 }} />
        )}
      </Box>
      <Typography variant="caption" fontWeight={selected ? 700 : 500} sx={rounded}>{label}</Typography>
    </ButtonBase>
  );
}

export function NavRail({ view, pluginId, plugins, sitesEnabled = true, onNavigate, onNew, onSearch, unread, groupsUnread = 0, needsAttention, updateReady, onNotices, onLogout, relayUrl, team, onUpgradeWorkspace }: RailProps) {
  const [accountAnchor, setAccountAnchor] = useState<HTMLElement | null>(null);
  const { shows, uiPlugins } = useShown(view, pluginId, plugins, sitesEnabled);
  const items = (group: typeof DESTINATIONS) => group.filter((d) => shows(d.view)).map((d) => (
    <RailItem key={d.view} label={d.label} Icon={d.Icon} selected={view === d.view} badge={d.view === 'groups' ? groupsUnread : 0} mark={markFor(d.view, { needsAttention, updateReady })} onClick={() => onNavigate(d.view)} />
  ));
  return (
    <Stack component="nav" alignItems="center" sx={{ width: 96, flexShrink: 0, py: 0.75, gap: 0.2, overflowY: 'auto', scrollbarWidth: 'thin' }}>
      <Tooltip title="New session" placement="right">
        <Fab size="medium" color="primary" aria-label="New session" onClick={onNew} sx={{ flexShrink: 0, borderRadius: '16px', mb: 0.25, '&:hover': { borderRadius: '24px' }, '&:active': { borderRadius: '12px' }, '& svg': { transition: `transform ${motion.spatial}` }, '&:hover svg': { transform: 'rotate(90deg)' } }}>
          <AddIcon />
        </Fab>
      </Tooltip>
      {items(WORK.slice(0, 1))}
      <Tooltip title={`Search and commands (${SHORTCUT})`} placement="right">
        <span><RailItem label="Search" Icon={SearchIcon} onClick={onSearch} /></span>
      </Tooltip>
      {items(WORK.slice(1))}
      {uiPlugins.length > 0 && (
        <>
          <Box sx={{ width: 32, height: '1px', bgcolor: m3Tokens.outlineVariant, my: 0.25, flexShrink: 0 }} />
          {uiPlugins.map((p) => (
            <RailItem key={p.id} label={p.nav || p.name} Icon={pluginIcon(p.icon)} selected={view === 'plugin' && pluginId === p.id} onClick={() => onNavigate('plugin', p.id)} />
          ))}
        </>
      )}
      <Box sx={{ flex: 1 }} />
      {items(MANAGE)}
      <Tooltip title={unread ? `Notifications (${unread} unread)` : 'Notifications'} placement="right">
        <span><RailItem label="Alerts" Icon={BellIcon} badge={unread} onClick={(e) => onNotices(e.currentTarget)} /></span>
      </Tooltip>
      {onLogout && (
        <>
          <Tooltip title={team?.display_name || team?.username || (relayUrl ? 'Enterprise account' : 'Session')} placement="right">
            <span><RailItem label={team?.username ? team.username.slice(0, 9) : 'Account'} Icon={AccountIcon} badge={team?.update_available ? 1 : 0} onClick={(e) => setAccountAnchor(e.currentTarget)} /></span>
          </Tooltip>
          <Menu
            anchorEl={accountAnchor}
            open={Boolean(accountAnchor)}
            onClose={() => setAccountAnchor(null)}
            anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
            transformOrigin={{ vertical: 'bottom', horizontal: 'left' }}
          >
            <Box sx={{ px: 2, py: 1, maxWidth: 260 }}>
              <Typography variant="body2" fontWeight={600} noWrap>
                {team?.display_name || team?.username || (relayUrl ? 'Chaski Enterprise' : 'Signed in with access token')}
              </Typography>
              {team?.roles && team.roles.length > 0 && (
                <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap sx={{ mt: 0.5 }}>
                  {team.roles.map((r) => <Chip key={r} label={r} size="small" sx={{ height: 20, fontSize: 11 }} />)}
                  {team.is_admin && <Chip label="Admin" size="small" color="primary" sx={{ height: 20, fontSize: 11 }} />}
                </Stack>
              )}
            </Box>
            {team && <QuotaMeter team={team} />}
            <Divider />
            {relayUrl && (
              <MenuItem component="a" href={consoleLink(relayUrl)} onClick={() => setAccountAnchor(null)}>
                <ListItemIcon><OpenInNewIcon fontSize="small" /></ListItemIcon>Enterprise Console
              </MenuItem>
            )}
            {relayUrl && team?.byok_allowed && (
              <MenuItem component="a" href={consoleLink(relayUrl, '#my')} onClick={() => setAccountAnchor(null)}>
                <ListItemIcon><KeyIcon fontSize="small" /></ListItemIcon>Personal API keys
              </MenuItem>
            )}
            {team?.update_available && onUpgradeWorkspace && (
              <MenuItem onClick={() => { setAccountAnchor(null); onUpgradeWorkspace(); }}>
                <ListItemIcon><UpgradeIcon fontSize="small" color="primary" /></ListItemIcon>Upgrade workspace
              </MenuItem>
            )}
            <MenuItem onClick={() => { setAccountAnchor(null); onLogout(); }}>
              <ListItemIcon><LogoutIcon fontSize="small" /></ListItemIcon>Sign out
            </MenuItem>
          </Menu>
        </>
      )}
    </Stack>
  );
}

/** A phone's bar holds what is used most, with New in the middle; everything else opens from More. */
const MORE = DESTINATIONS.filter((d) => d.view !== 'chat' && d.view !== 'tasks');

interface BarProps extends RailProps {
  /** Opens the session list, when Sessions is tapped while already there. */
  onOpenSessions: () => void;
}

export function BottomBar({ view, pluginId, plugins, sitesEnabled = true, onNavigate, onNew, onSearch, unread, groupsUnread = 0, needsAttention, updateReady, onNotices, onLogout, relayUrl, team, onUpgradeWorkspace, onOpenSessions }: BarProps) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const { shows, uiPlugins } = useShown(view, pluginId, plugins, sitesEnabled);
  const marks = { needsAttention, updateReady };
  const chatMark = markFor('chat', marks);
  const inMore = view === 'plugin' || MORE.some((d) => d.view === view);
  return (
    <>
      <BottomNavigation value={inMore ? 'more' : view} showLabels sx={{ flexShrink: 0, height: 'calc(68px + env(safe-area-inset-bottom, 0px))', pb: 'env(safe-area-inset-bottom, 0px)', pl: 'env(safe-area-inset-left, 0px)', pr: 'env(safe-area-inset-right, 0px)', bgcolor: m3Tokens.canvas, '& .MuiBottomNavigationAction-root': { color: 'text.secondary', gap: 0.25, minWidth: 0, px: 0.5 }, '& .MuiBottomNavigationAction-root svg': { width: 56, height: 32, p: 0.5, borderRadius: '16px', transition: `background-color ${motion.effects}` }, '& .Mui-selected': { color: 'text.primary' }, '& .Mui-selected svg': { bgcolor: m3Tokens.secondaryContainer, color: m3Tokens.onSecondaryContainer }, '& .MuiBottomNavigationAction-root.new svg': { bgcolor: m3Tokens.accent, color: m3Tokens.onAccent }, '& .MuiBottomNavigationAction-label, & .MuiBottomNavigationAction-label.Mui-selected': { fontSize: 12, fontWeight: 600, ...rounded } }}>
        <BottomNavigationAction value="chat" label="Sessions" aria-label={markedLabel('Sessions', chatMark)} icon={<Badge variant="dot" overlap="circular" color="primary" invisible={!chatMark}><ChatIcon /></Badge>} onClick={() => (view === 'chat' ? onOpenSessions() : onNavigate('chat'))} />
        {shows('tasks') && <BottomNavigationAction value="tasks" label="Tasks" icon={<ScheduleIcon />} onClick={() => onNavigate('tasks')} />}
        <BottomNavigationAction className="new" value="new" label="New" aria-label="New session" icon={<AddIcon />} onClick={onNew} />
        <BottomNavigationAction value="search" label="Search" icon={<SearchIcon />} onClick={onSearch} />
        <BottomNavigationAction value="more" label="More" icon={<Badge variant="dot" overlap="circular" color="primary" invisible={!unread && !groupsUnread && !team?.update_available && !updateReady}><MoreIcon /></Badge>} aria-haspopup="menu" onClick={(e) => setAnchor(e.currentTarget)} />
      </BottomNavigation>
      <Menu anchorEl={anchor} open={Boolean(anchor)} onClose={() => setAnchor(null)} anchorOrigin={{ vertical: 'top', horizontal: 'right' }} transformOrigin={{ vertical: 'bottom', horizontal: 'right' }}>
        <MenuItem onClick={(e) => { setAnchor(null); onNotices(e.currentTarget); }}>
          <ListItemIcon><BellIcon fontSize="small" /></ListItemIcon>{unread ? `Notifications (${unread})` : 'Notifications'}
        </MenuItem>
        {uiPlugins.map((p) => {
          const Icon = pluginIcon(p.icon);
          return (
            <MenuItem key={p.id} selected={view === 'plugin' && pluginId === p.id} onClick={() => { setAnchor(null); onNavigate('plugin', p.id); }}>
              <ListItemIcon><Icon fontSize="small" /></ListItemIcon>{p.nav || p.name}
            </MenuItem>
          );
        })}
        {MORE.filter((d) => shows(d.view)).map(({ view: v, label, Icon }) => {
          const mark = markFor(v, marks);
          return (
            <MenuItem key={v} selected={v === view} aria-label={markedLabel(label, mark)} onClick={() => { setAnchor(null); onNavigate(v); }}>
              <ListItemIcon><Badge variant={mark ? 'dot' : 'standard'} badgeContent={mark ? 1 : v === 'groups' ? groupsUnread : 0} color="primary"><Icon fontSize="small" /></Badge></ListItemIcon>{label}
            </MenuItem>
          );
        })}
        {onLogout && [
          <Divider key="session-divider" />,
          ...(relayUrl ? [
            <MenuItem key="console" component="a" href={consoleLink(relayUrl)} onClick={() => setAnchor(null)}>
              <ListItemIcon><OpenInNewIcon fontSize="small" /></ListItemIcon>Enterprise Console
            </MenuItem>,
          ] : []),
          ...(relayUrl && team?.byok_allowed ? [
            <MenuItem key="keys" component="a" href={consoleLink(relayUrl, '#my')} onClick={() => setAnchor(null)}>
              <ListItemIcon><KeyIcon fontSize="small" /></ListItemIcon>Personal API keys
            </MenuItem>,
          ] : []),
          ...(team?.update_available && onUpgradeWorkspace ? [
            <MenuItem key="upgrade" onClick={() => { setAnchor(null); onUpgradeWorkspace(); }}>
              <ListItemIcon><UpgradeIcon fontSize="small" color="primary" /></ListItemIcon>Upgrade workspace
            </MenuItem>,
          ] : []),
          <MenuItem key="logout" onClick={() => { setAnchor(null); onLogout(); }}>
            <ListItemIcon><LogoutIcon fontSize="small" /></ListItemIcon>Sign out
          </MenuItem>,
        ]}
      </Menu>
    </>
  );
}
