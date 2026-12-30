import { useColorScheme } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import StopIcon from '@mui/icons-material/StopCircleOutlined';
import EditIcon from '@mui/icons-material/DriveFileRenameOutline';
import CompressIcon from '@mui/icons-material/Compress';
import RefreshIcon from '@mui/icons-material/Refresh';
import DownloadIcon from '@mui/icons-material/DownloadOutlined';
import ArchiveIcon from '@mui/icons-material/ArchiveOutlined';
import UnarchiveIcon from '@mui/icons-material/UnarchiveOutlined';
import PinIcon from '@mui/icons-material/PushPinOutlined';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import LightIcon from '@mui/icons-material/LightModeOutlined';
import DarkIcon from '@mui/icons-material/DarkModeOutlined';
import SystemIcon from '@mui/icons-material/BrightnessAutoOutlined';
import LogoutIcon from '@mui/icons-material/Logout';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import KeyIcon from '@mui/icons-material/VpnKeyOutlined';
import SettingsIcon from '@mui/icons-material/SettingsOutlined';
import { exportURL } from '../api';
import type { Command } from '../components/CommandPalette';
import { DESTINATIONS, type View } from '../components/NavRail';
import type { SessionActions } from '../components/SessionMenu';
import { pluginIcon } from '../lib/pluginIcons';
import { SETTINGS_SECTION_KEYWORDS, SETTINGS_SECTIONS, type SettingsSectionTitle } from '../lib/settings';
import { setAppearance } from '../theme/appearance';
import type { PluginSummary, Session } from '../types';

interface Options {
  view: View;
  pluginId: string | null;
  plugins: PluginSummary[];
  sitesEnabled?: boolean;
  /** The session on screen, if any. */
  session: Session | null;
  actions: SessionActions;
  onNew: () => void;
  onNavigate: (view: View, id?: string | null) => void;
  onOpenSetting?: (section: SettingsSectionTitle) => void;
  showUpdates?: boolean;
  onStop: (id: string) => void;
  onLogout?: () => void;
  enterpriseUrl?: string;
  byokAllowed?: boolean;
}

const THEMES = [
  { mode: 'light' as const, label: 'Use light theme', Icon: LightIcon },
  { mode: 'dark' as const, label: 'Use dark theme', Icon: DarkIcon },
  { mode: 'system' as const, label: 'Use system theme', Icon: SystemIcon },
];

function download(url: string) {
  const a = document.createElement('a');
  a.href = url;
  a.download = '';
  a.click();
}

/** What the command palette can run right now. */
export function useCommands({ view, pluginId, plugins, sitesEnabled = true, session, actions, onNew, onNavigate, onOpenSetting, showUpdates, onStop, onLogout, enterpriseUrl, byokAllowed }: Options): Command[] {
  const { mode, setMode } = useColorScheme();
  const commands: Command[] = [{ id: 'new', group: 'Go to', label: 'New session', keywords: 'chat create start', Icon: AddIcon, run: onNew }];

  for (const d of DESTINATIONS) {
    if (d.view === 'sites' && !sitesEnabled) continue;
    if (d.view !== view) commands.push({ id: `go-${d.view}`, group: 'Go to', label: d.label, keywords: `go to open ${d.keywords}`, Icon: d.Icon, run: () => onNavigate(d.view) });
  }
  for (const p of plugins) {
    if (p.enabled && p.has_ui && !(view === 'plugin' && pluginId === p.id)) {
      commands.push({ id: `plugin-${p.id}`, group: 'Go to', label: p.name, keywords: `plugin ${p.id} ${p.nav} ${p.description}`, Icon: pluginIcon(p.icon), run: () => onNavigate('plugin', p.id) });
    }
  }

  if (session) {
    const add = (id: string, label: string, keywords: string, Icon: Command['Icon'], run: () => void) => commands.push({ id, group: 'This session', label, keywords: `session ${keywords}`, Icon, run });
    const idle = session.status === 'idle';
    if (!idle) add('stop', session.parent_id ? 'Stop subagent' : 'Stop session', 'cancel interrupt', StopIcon, () => onStop(session.id));
    // Subagent sessions belong to their main session and have no actions of their own.
    if (!session.parent_id) {
      add('rename', 'Rename session', 'title', EditIcon, () => actions.rename(session));
      if (idle) add('compact', 'Compact context', 'summarize shrink tokens', CompressIcon, () => actions.compact(session));
      add('reload', 'Reload prompt and tools', 'refresh', RefreshIcon, () => actions.reloadTools(session));
      add('export-md', 'Export as Markdown', 'download save', DownloadIcon, () => download(exportURL(session.id, 'md')));
      add('export-json', 'Export as JSON', 'download save', DownloadIcon, () => download(exportURL(session.id, 'json')));
      add('pin', session.pinned_at ? 'Unpin session' : 'Pin session to top', 'favorite keep', PinIcon, () => actions.togglePin(session));
      add('archive', session.archived_at ? 'Unarchive session' : 'Archive session', 'hide', session.archived_at ? UnarchiveIcon : ArchiveIcon, () => actions.toggleArchive(session));
      add('delete', 'Delete session', 'remove', DeleteIcon, () => actions.remove(session));
    }
  }

  for (const t of THEMES) {
    if (t.mode !== (mode ?? 'system')) commands.push({ id: `theme-${t.mode}`, group: 'Theme', label: t.label, keywords: 'appearance mode color', Icon: t.Icon, run: () => { setMode(t.mode); setAppearance({ mode: t.mode }); } });
  }
  if (onOpenSetting) {
    const sections = SETTINGS_SECTIONS.filter((s) => (s !== 'Updates' || showUpdates) && (s !== 'Backup' || !enterpriseUrl)); // managed instances have no backups
    for (const section of sections) {
      commands.push({
        id: `setting-${section}`,
        group: 'Settings',
        label: section,
        keywords: `settings ${SETTINGS_SECTION_KEYWORDS[section]}`,
        searchOnly: true,
        Icon: SettingsIcon,
        run: () => onOpenSetting(section),
      });
    }
  }
  if (enterpriseUrl) {
    const go = (hash = '') => {
      const clean = enterpriseUrl.replace(/\/+$/, '');
      const ret = encodeURIComponent(window.location.pathname + window.location.hash);
      window.location.href = `${clean}/?return_to=${ret}${hash}`;
    };
    commands.push({ id: 'enterprise-console', group: 'Organization', label: 'Open Enterprise Console', keywords: 'enterprise admin console dashboard team quota', Icon: OpenInNewIcon, run: () => go() });
    if (byokAllowed) {
      commands.push({ id: 'enterprise-keys', group: 'Organization', label: 'Manage personal API keys', keywords: 'byok keys api enterprise', Icon: KeyIcon, run: () => go('#my') });
    }
  }
  if (onLogout) {
    commands.push({ id: 'logout', group: 'Session', label: 'Sign out', keywords: 'logout lock token auth', Icon: LogoutIcon, run: onLogout });
  }
  return commands;
}
