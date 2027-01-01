import { useState } from 'react';
import { Badge, Box, Button, Chip, Divider, IconButton, ListItemIcon, ListItemText, Menu, MenuItem, Stack, Tooltip, Typography } from '@mui/material';
import BackIcon from '@mui/icons-material/ArrowBack';
import DesktopIcon from '@mui/icons-material/DesktopWindowsOutlined';
import FilesIcon from '@mui/icons-material/DifferenceOutlined';
import FolderOpenIcon from '@mui/icons-material/FolderOpenOutlined';
import MenuIcon from '@mui/icons-material/Menu';
import MoreVertIcon from '@mui/icons-material/MoreVert';
import ExtensionIcon from '@mui/icons-material/ExtensionOutlined';
import PanelIcon from '@mui/icons-material/ViewSidebarOutlined';
import WebAssetIcon from '@mui/icons-material/WebAssetOutlined';
import { useExperience } from '../lib/experience';
import { compactNumber } from '../lib/format';
import { pluginIcon } from '../lib/pluginIcons';
import { m3Tokens } from '../theme/m3';
import type { PluginSummary, SessionDetail } from '../types';
import { WavyMeter } from './Shapes';
import { SessionMenu, type SessionActions } from './SessionMenu';

interface Props {
  detail: SessionDetail | null;
  /** Shown until the session has loaded. */
  title: string;
  isMobile: boolean;
  actions: SessionActions;
  onOpenDrawer: () => void;
  onOpenFiles: () => void;
  onOpenComputerFolders?: () => void;
  computerFolderCount?: number;
  onOpenParent: (id: string) => void;
  /** Toggle for the side desktop VNC panel, shown when the session uses the desktop MCP. */
  onToggleDesktop?: () => void;
  desktopOpen?: boolean;
  desktopActive?: boolean;
  /** Toggle for the side site preview panel, shown when the session published a site. */
  onToggleSite?: () => void;
  siteOpen?: boolean;
  /** Closes what is beside the chat, or opens what was last there. */
  sidePanel?: { open: boolean; name: string; toggle: () => void };
  /** Plugins that have a panel of their own. */
  panels: PluginSummary[];
  /** The one whose panel is open. */
  openPanel?: string;
  onTogglePanel: (id: string) => void;
}

export function SessionHeader({ detail, title, isMobile, actions, onOpenDrawer, onOpenFiles, onOpenComputerFolders, computerFolderCount = 0, onOpenParent, onToggleDesktop, desktopOpen, desktopActive, onToggleSite, siteOpen, sidePanel, panels, openPanel, onTogglePanel }: Props) {
  const [panelAnchor, setPanelAnchor] = useState<HTMLElement | null>(null);
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const { isDeveloper } = useExperience();
  const session = detail?.session ?? null;
  const used = detail?.token_stats.total_tokens ?? 0;
  const limit = detail?.context_limit ?? 0;
  const pct = limit > 0 ? Math.min(100, (used / limit) * 100) : 0;
  const cache = detail?.token_stats.cache_hit_pct ?? 0;
  const barColor = pct > 90 ? m3Tokens.error : pct > 70 ? m3Tokens.primary : m3Tokens.tertiary;

  // One panel gets a button of its own; several share a menu.
  const only = panels.length === 1 ? panels[0] : undefined;
  const OnlyIcon = only ? pluginIcon(only.icon) : ExtensionIcon;
  const panelLabel = only ? `${openPanel ? 'Hide' : 'Show'} ${only.name}` : 'Plugin panels';

  return (
    <Stack component="header" direction="row" alignItems="center" sx={{ height: { xs: 64, md: 76 }, flexShrink: 0, px: { xs: 1, md: 3 }, gap: { xs: 1, md: 2 } }}>
      {isMobile && <IconButton aria-label="Open sessions" onClick={onOpenDrawer}><MenuIcon /></IconButton>}
      {session?.parent_id && <Button size="small" color="inherit" startIcon={<BackIcon />} onClick={() => onOpenParent(session.parent_id!)} sx={{ flexShrink: 0, color: 'text.secondary' }}>{isMobile ? 'Back' : 'Main session'}</Button>}
      <Box sx={{ flex: 1, minWidth: 0 }}>
        <Typography component="h1" variant="h6" title={session?.title ?? title} noWrap={!isMobile} sx={{ fontSize: { xs: 16, md: 20 }, lineHeight: { xs: 1.2, md: 1.3 }, ...(isMobile && { display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden' }) }}>{session?.title ?? title}</Typography>
        {session && (
          <Typography variant="caption" color="text.secondary" noWrap title={`Server workspace: ${session.workspace_path}`} sx={{ display: 'block', lineHeight: 1.2 }}>
            {session.parent_id ? 'Subagent · ' : ''}Server: {session.workspace_path.split('/').slice(-2).join('/')}
          </Typography>
        )}
      </Box>
      {session?.archived_at && <Chip size="small" label="Archived" variant="outlined" />}
      {detail && used > 0 && isDeveloper && (!isMobile || pct > 70) && (
        <Tooltip title={`${used.toLocaleString()} of ${limit.toLocaleString()} context tokens (${pct.toFixed(1)}%). ${cache.toFixed(0)}% of all prompt tokens in this session came from cache.`}>
          <Stack direction="row" alignItems="center" spacing={1} sx={{ flexShrink: 0 }}>
            {!isMobile && (
              <Typography variant="caption" color="text.secondary" sx={{ fontVariantNumeric: 'tabular-nums' }}>
                {cache.toFixed(0)}% cached
              </Typography>
            )}
            <WavyMeter percent={pct} width={isMobile ? 40 : 112} color={barColor} />
            <Typography variant="caption" color="text.secondary" sx={{ fontVariantNumeric: 'tabular-nums' }}>
              {isMobile ? `${pct.toFixed(0)}%` : `${compactNumber(used)} / ${compactNumber(limit)}`}
            </Typography>
          </Stack>
        </Tooltip>
      )}
      {session && panels.length > 0 && !isMobile && (
        <>
          <Tooltip title={panelLabel}>
            <IconButton
              aria-label={panelLabel}
              aria-pressed={only ? Boolean(openPanel) : undefined}
              aria-haspopup={only ? undefined : 'menu'}
              aria-expanded={only ? undefined : Boolean(panelAnchor)}
              color={openPanel ? 'primary' : 'default'}
              onClick={(e) => (only ? onTogglePanel(only.id) : setPanelAnchor(e.currentTarget))}
            >
              <OnlyIcon sx={{ fontSize: 21 }} />
            </IconButton>
          </Tooltip>
          <Menu anchorEl={panelAnchor} open={Boolean(panelAnchor) && !only} onClose={() => setPanelAnchor(null)}>
            {panels.map((p) => {
              const Icon = pluginIcon(p.icon);
              return (
                <MenuItem key={p.id} selected={p.id === openPanel} onClick={() => { setPanelAnchor(null); onTogglePanel(p.id); }}>
                  <ListItemIcon><Icon fontSize="small" /></ListItemIcon>
                  <ListItemText>{p.name}</ListItemText>
                </MenuItem>
              );
            })}
          </Menu>
        </>
      )}
      {session && onToggleSite && !isMobile && (
        <Tooltip title={siteOpen ? 'Hide site preview' : 'Show site preview'}>
          <IconButton
            aria-label={siteOpen ? 'Hide site preview' : 'Show site preview'}
            aria-pressed={Boolean(siteOpen)}
            color={siteOpen ? 'primary' : 'default'}
            onClick={onToggleSite}
          >
            <WebAssetIcon sx={{ fontSize: 21 }} />
          </IconButton>
        </Tooltip>
      )}
      {session && onToggleDesktop && !isMobile && (
        <Tooltip title={desktopOpen ? 'Hide desktop' : desktopActive ? 'Show live desktop' : 'Show desktop'}>
          <IconButton
            aria-label={desktopOpen ? 'Hide desktop viewer' : 'Show desktop viewer'}
            aria-pressed={Boolean(desktopOpen)}
            color={desktopOpen ? 'primary' : 'default'}
            onClick={onToggleDesktop}
            sx={{ position: 'relative' }}
          >
            <DesktopIcon sx={{ fontSize: 21 }} />
            {desktopActive && !desktopOpen && (
              <Box
                aria-hidden
                sx={{
                  position: 'absolute',
                  top: 7,
                  right: 7,
                  width: 7,
                  height: 7,
                  borderRadius: '50%',
                  bgcolor: m3Tokens.tertiary,
                }}
              />
            )}
          </IconButton>
        </Tooltip>
      )}
      {session && onOpenComputerFolders && !isMobile && (
        <Tooltip title={computerFolderCount > 0 ? `Computer folders (${computerFolderCount})` : 'Open folder on your computer'}>
          <IconButton aria-label="Computer folders" color={computerFolderCount > 0 ? 'primary' : 'default'} onClick={onOpenComputerFolders}>
            <Badge badgeContent={computerFolderCount > 0 ? computerFolderCount : undefined} color="primary">
              <FolderOpenIcon sx={{ fontSize: 21 }} />
            </Badge>
          </IconButton>
        </Tooltip>
      )}
      {session && (!isMobile || session.parent_id) && <Tooltip title="Changed files"><IconButton aria-label="Changed files" onClick={onOpenFiles}><FilesIcon sx={{ fontSize: 21 }} /></IconButton></Tooltip>}
      {session && sidePanel && (
        <Tooltip title={sidePanel.open ? 'Hide side panel' : `Show ${sidePanel.name} again`}>
          <IconButton
            aria-label={sidePanel.open ? 'Hide side panel' : 'Show side panel'}
            aria-pressed={sidePanel.open}
            color={sidePanel.open ? 'primary' : 'default'}
            onClick={sidePanel.toggle}
          >
            <PanelIcon sx={{ fontSize: 21 }} />
          </IconButton>
        </Tooltip>
      )}
      {session && !session.parent_id && (
        <IconButton aria-label="Session actions" edge="end" onClick={(e) => setAnchor(e.currentTarget)}><MoreVertIcon /></IconButton>
      )}
      <SessionMenu
        anchor={anchor} session={session} actions={actions} onClose={() => setAnchor(null)}
        extra={isMobile && [
          ...(isDeveloper ? [
            <MenuItem key="context" disabled sx={{ '&.Mui-disabled': { opacity: 1 } }}>
              <ListItemText primary={`${compactNumber(used)} of ${compactNumber(limit)} tokens used`} secondary={`${cache.toFixed(0)}% from cache`} slotProps={{ primary: { variant: 'body2' } }} />
            </MenuItem>,
            <Divider key="line" />,
          ] : []),
          ...(onOpenComputerFolders ? [
            <MenuItem key="computer-folders" onClick={() => { setAnchor(null); onOpenComputerFolders(); }}>
              <ListItemIcon><FolderOpenIcon fontSize="small" /></ListItemIcon>
              <ListItemText>{computerFolderCount > 0 ? `Computer folders (${computerFolderCount})` : 'Computer folders'}</ListItemText>
            </MenuItem>,
          ] : []),
          <MenuItem key="files" onClick={() => { setAnchor(null); onOpenFiles(); }}>
            <ListItemIcon><FilesIcon fontSize="small" /></ListItemIcon>
            <ListItemText>Changed files</ListItemText>
          </MenuItem>,
          ...panels.map((p) => {
            const Icon = pluginIcon(p.icon);
            return (
              <MenuItem key={`panel-${p.id}`} onClick={() => { setAnchor(null); onTogglePanel(p.id); }}>
                <ListItemIcon><Icon fontSize="small" /></ListItemIcon>
                <ListItemText>{p.name}</ListItemText>
              </MenuItem>
            );
          }),
          ...(onToggleSite ? [
            <MenuItem key="site" onClick={() => { setAnchor(null); onToggleSite(); }}>
              <ListItemIcon><WebAssetIcon fontSize="small" /></ListItemIcon>
              <ListItemText>Site preview</ListItemText>
            </MenuItem>,
          ] : []),
          ...(onToggleDesktop ? [
            <MenuItem key="desktop" onClick={() => { setAnchor(null); onToggleDesktop(); }}>
              <ListItemIcon><DesktopIcon fontSize="small" /></ListItemIcon>
              <ListItemText>{desktopActive ? 'Open live desktop' : 'Open desktop'}</ListItemText>
            </MenuItem>,
          ] : []),
        ]}
      />
    </Stack>
  );
}
