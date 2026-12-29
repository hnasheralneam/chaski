import { useCallback, useEffect, useState } from 'react';
import {
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  IconButton,
  Link,
  Stack,
  Switch,
  Tooltip,
  Typography,
} from '@mui/material';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import DownloadIcon from '@mui/icons-material/Download';
import OpenIcon from '@mui/icons-material/OpenInNew';
import RefreshIcon from '@mui/icons-material/Refresh';
import { api } from '../api';
import { plural } from '../lib/format';
import { pluginIcon } from '../lib/pluginIcons';
import { mono, segmented } from '../theme/m3';
import type { PluginCatalog, PluginCatalogEntry, PluginSummary } from '../types';
import { PluginAccessDialog } from './PluginAccessDialog';
import { ActionRow, Section, SettingGroup, SettingRow } from './SettingRows';
import { Loader, ShapeIcon, type Tone } from './Shapes';

interface Props {
  plugins: PluginSummary[];
  onUpdated: (plugins: PluginSummary[]) => void;
  onOpen: (id: string) => void;
  onError: (e: unknown) => void;
}

/** For a label that can be longer than a phone is wide. */
const WRAPPING = { height: 'auto', minHeight: 24, maxWidth: '100%', '& .MuiChip-label': { py: 0.25, whiteSpace: 'normal', overflowWrap: 'anywhere' } } as const;

/** A plugin's icon, colored while the plugin is in use. */
function PluginBadge({ icon, tone }: { icon?: string; tone: Tone }) {
  const Icon = pluginIcon(icon);
  return <ShapeIcon size={44} tone={tone}><Icon /></ShapeIcon>;
}

/** What a plugin brings along, as labels. */
function Brings({ plugin }: { plugin: Pick<PluginSummary, 'has_ui' | 'has_skill' | 'tools' | 'actions'> }) {
  const count = plugin.tools.length + plugin.actions.length;
  return (
    <>
      {plugin.has_ui && <Chip size="small" label="Page" variant="outlined" />}
      {plugin.has_skill && <Chip size="small" label="Skill" variant="outlined" />}
      {count > 0 && <Chip size="small" label={plural(count, 'tool')} variant="outlined" />}
    </>
  );
}

function CatalogDialog({
  installedIds,
  onInstalled,
  onClose,
}: {
  installedIds: Set<string>;
  onInstalled: (plugins: PluginSummary[], id: string) => void;
  onClose: () => void;
}) {
  const [catalog, setCatalog] = useState<PluginCatalog | null>(null);
  const [loading, setLoading] = useState(true);
  const [installing, setInstalling] = useState('');
  const [error, setError] = useState('');
  const [done, setDone] = useState('');

  const load = useCallback(async (refresh = false) => {
    setLoading(true);
    setError('');
    setDone('');
    try {
      setCatalog(await api.pluginCatalog(refresh));
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not load official plugins');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load(false);
  }, [load]);

  const install = async (entry: PluginCatalogEntry) => {
    setInstalling(entry.id);
    setError('');
    setDone('');
    try {
      const res = await api.installPlugin(entry.id);
      onInstalled(res.plugins, entry.id);
      const version = res.plugins.find((p) => p.id === entry.id)?.version;
      await load();
      setDone(`${entry.name}${version ? ` ${version}` : ''} is installed.`);
    } catch (e) {
      setError(e instanceof Error ? e.message : `Could not install ${entry.name}`);
    } finally {
      setInstalling('');
    }
  };

  const repoUrl = catalog ? `https://github.com/${catalog.repo}/tree/${catalog.ref}/${catalog.path}` : '';

  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle sx={{ display: 'flex', alignItems: 'center', gap: 1, pr: 2 }}>
        <Box sx={{ flex: 1, minWidth: 0 }}>
          <Typography variant="h6" component="span">Official plugins</Typography>
          {catalog && (
            <Typography variant="caption" color="text.secondary" sx={{ display: 'block' }}>
              From{' '}
              <Link href={repoUrl} target="_blank" rel="noopener noreferrer" underline="hover" sx={{ fontFamily: mono, fontSize: 12 }}>
                {catalog.repo}/{catalog.path}
              </Link>
            </Typography>
          )}
        </Box>
        <Tooltip title="Refresh from GitHub">
          <span>
            <IconButton size="small" aria-label="Refresh official plugins" disabled={loading} onClick={() => void load(true)}>
              <RefreshIcon fontSize="small" />
            </IconButton>
          </span>
        </Tooltip>
      </DialogTitle>
      <DialogContent>
        {error && (
          <Typography role="alert" variant="body2" color="error" sx={{ mb: 1.5 }}>
            {error}
          </Typography>
        )}
        <Typography role="status" variant="body2" color="text.secondary" sx={{ mb: done ? 1.5 : 0 }}>{done}</Typography>
        {loading && !catalog ? (
          <Stack direction="row" alignItems="center" spacing={1.5} sx={{ py: 3 }}>
            <Loader size={24} />
            <Typography variant="body2" color="text.secondary">Loading official plugins from GitHub…</Typography>
          </Stack>
        ) : catalog && catalog.plugins.length === 0 ? (
          <Typography variant="body2" color="text.secondary" sx={{ py: 1 }}>
            No official plugins are published in{' '}
            <Box component="span" sx={{ fontFamily: mono, fontSize: 12.5 }}>{catalog.path}/</Box> yet.
          </Typography>
        ) : catalog ? (
          <Box sx={segmented}>
            {catalog.plugins.map((entry) => {
              const isInstalled = installedIds.has(entry.id);
              return (
                <SettingRow
                  key={entry.id} title={entry.name} hint={entry.description} leading={<PluginBadge icon={entry.icon} tone={isInstalled ? 'secondary' : 'neutral'} />}
                  wide control={(
                    <Button
                      variant={!isInstalled || entry.update_available ? 'contained' : 'text'}
                      loading={installing === entry.id}
                      disabled={Boolean(installing) && installing !== entry.id}
                      onClick={() => void install(entry)}
                    >
                      {!isInstalled ? 'Install' : entry.update_available ? 'Update' : 'Reinstall'}
                    </Button>
                  )}
                >
                  <Stack direction="row" alignItems="center" flexWrap="wrap" gap={0.75}>
                    {entry.version && (
                      <Chip size="small" variant="outlined" label={isInstalled && entry.update_available ? `${entry.installed_version || 'no version'} → ${entry.version}` : isInstalled ? entry.installed_version : entry.version} />
                    )}
                    <Brings plugin={entry} />
                    {entry.env.length > 0 && <Chip size="small" variant="outlined" label={`env: ${entry.env.join(', ')}`} sx={WRAPPING} />}
                  </Stack>
                </SettingRow>
              );
            })}
          </Box>
        ) : null}
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2 }}>
        <Button onClick={onClose}>Close</Button>
      </DialogActions>
    </Dialog>
  );
}

export function PluginsSection({ plugins, onUpdated, onOpen, onError }: Props) {
  const [catalogOpen, setCatalogOpen] = useState(false);
  const [removing, setRemoving] = useState<PluginSummary | null>(null);
  const [busyRemove, setBusyRemove] = useState(false);
  const [asking, setAsking] = useState('');
  const [updates, setUpdates] = useState<Record<string, string>>({});
  const [updating, setUpdating] = useState('');
  const asked = plugins.find((p) => p.id === asking);

  /** Shows what a plugin asks for, if it waits for an answer. */
  const askAbout = (list: PluginSummary[], id: string) => {
    if (list.some((p) => p.id === id && p.enabled && p.access?.pending)) setAsking(id);
  };

  const toggle = async (p: PluginSummary) => {
    try {
      const list = (await api.updatePlugin(p.id, { enabled: !p.enabled })).plugins;
      onUpdated(list);
      askAbout(list, p.id);
    } catch (e) {
      onError(e);
    }
  };

  // Asked again when an installed version changes, and after the dialog, which may have fetched a newer list.
  const versions = plugins.map((p) => `${p.id}@${p.version ?? ''}`).join(' ');
  useEffect(() => {
    if (catalogOpen) return;
    let stale = false;
    // Nobody asked for this check, so being offline is not worth an error. The dialog shows one.
    api.pluginUpdates().then((r) => { if (!stale) setUpdates(r.updates); }, () => undefined);
    return () => { stale = true; };
  }, [versions, catalogOpen]);

  const update = async (p: PluginSummary) => {
    setUpdating(p.id);
    try {
      const list = (await api.installPlugin(p.id)).plugins;
      setUpdates(({ [p.id]: _, ...rest }) => rest);
      onUpdated(list);
      askAbout(list, p.id);
    } catch (e) {
      onError(e);
    } finally {
      setUpdating('');
    }
  };

  const reload = async () => {
    try {
      onUpdated((await api.plugins()).plugins);
    } catch (e) {
      onError(e);
    }
  };

  const confirmRemove = async () => {
    if (!removing) return;
    setBusyRemove(true);
    try {
      onUpdated((await api.removePlugin(removing.id)).plugins);
      setRemoving(null);
    } catch (e) {
      onError(e);
    } finally {
      setBusyRemove(false);
    }
  };

  const installedIds = new Set(plugins.map((p) => p.id));

  return (
    <Section title="Plugins" hint="Pages, skills, and tools that extend Chaski. They live in the plugins/ folder.">
      <SettingGroup>
        {plugins.length === 0 && (
          <SettingRow
            title="No plugins installed yet" leading={<PluginBadge tone="neutral" />}
            hint={<>Install one from Official plugins, or drop a folder with <Box component="span" sx={{ fontFamily: mono, fontSize: 12.5 }}>plugin.json</Box> into <Box component="span" sx={{ fontFamily: mono, fontSize: 12.5 }}>plugins/</Box> and rescan.</>}
          />
        )}
        {plugins.map((p) => {
          const mcp = p.enabled ? p.access?.mcp_state : undefined;
          const notes: [string, string][] = [
            ...(p.warning ? [['warning.main', p.warning] as [string, string]] : []),
            ...(p.error ? [['error', p.error] as [string, string]] : []),
            ...(mcp ? [[mcp === 'failed' ? 'error' : 'text.secondary', mcp === 'ready' ? 'MCP server connected' : mcp === 'failed' ? `MCP server: ${p.access?.mcp_problem ?? 'failed'}` : 'Connecting to its MCP server…'] as [string, string]] : []),
          ];
          return (
            <SettingRow
              key={p.id} heading="h3" title={p.name} hint={p.description} leading={<PluginBadge icon={p.icon} tone={p.error ? 'error' : p.enabled ? 'secondary' : 'neutral'} />}
              control={<Switch checked={p.enabled} disabled={Boolean(p.error)} slotProps={{ input: { 'aria-label': `Enable ${p.name}` } }} onChange={() => void toggle(p)} sx={{ my: 0, mr: 0 }} />}
            >
              {notes.map(([color, text]) => <Typography key={text} variant="body2" color={color} sx={{ pl: { sm: 7.5 }, mb: 1, overflowWrap: 'anywhere' }}>{text}</Typography>)}
              <Stack direction="row" alignItems="center" flexWrap="wrap" gap={1} sx={{ pl: { sm: 7.5 } }}>
                <Stack direction="row" alignItems="center" flexWrap="wrap" gap={0.75} sx={{ flex: { xs: '1 1 100%', sm: 1 } }}>
                  {p.version && <Chip size="small" label={p.version} variant="outlined" />}
                  <Brings plugin={p} />
                  {p.missing_env.length > 0 && <Chip size="small" color="warning" variant="outlined" label={`missing ${p.missing_env.join(', ')}`} sx={WRAPPING} />}
                  {p.access?.pending && <Chip size="small" color="warning" label="Needs approval" onClick={() => setAsking(p.id)} />}
                </Stack>
                {updates[p.id] && (
                  <Button variant="contained" loading={updating === p.id} disabled={Boolean(updating) && updating !== p.id} onClick={() => void update(p)}>
                    Update to {updates[p.id]}
                  </Button>
                )}
                {p.has_ui && p.enabled && <Button variant="tonal" endIcon={<OpenIcon />} onClick={() => onOpen(p.id)}>Open</Button>}
                {p.access && !p.error && <Button onClick={() => setAsking(p.id)}>Access</Button>}
                <Tooltip title={`Remove ${p.name}`}>
                  <IconButton aria-label={`Remove ${p.name}`} onClick={() => setRemoving(p)}><DeleteIcon sx={{ fontSize: 20 }} /></IconButton>
                </Tooltip>
              </Stack>
            </SettingRow>
          );
        })}
        <ActionRow>
          <Button variant="tonal" startIcon={<DownloadIcon />} onClick={() => setCatalogOpen(true)}>Official plugins</Button>
          <Button startIcon={<RefreshIcon />} onClick={() => void reload()}>Rescan folder</Button>
        </ActionRow>
      </SettingGroup>

      {catalogOpen && (
        <CatalogDialog
          installedIds={installedIds}
          onInstalled={(list, id) => { onUpdated(list); askAbout(list, id); }}
          onClose={() => setCatalogOpen(false)}
        />
      )}

      {asked?.access && <PluginAccessDialog plugin={asked} access={asked.access} onUpdated={onUpdated} onClose={() => setAsking('')} />}

      <Dialog open={Boolean(removing)} onClose={() => !busyRemove && setRemoving(null)} maxWidth="xs" fullWidth>
        <DialogTitle>Remove {removing?.name}?</DialogTitle>
        <DialogContent>
          <Typography variant="body2" color="text.secondary">
            This deletes <Box component="span" sx={{ fontFamily: mono, fontSize: 12.5 }}>plugins/{removing?.id}</Box> from disk, including its local state.
          </Typography>
        </DialogContent>
        <DialogActions sx={{ px: 3, pb: 2 }}>
          <Button disabled={busyRemove} onClick={() => setRemoving(null)}>Cancel</Button>
          <Button color="error" variant="contained" loading={busyRemove} onClick={() => void confirmRemove()}>Remove</Button>
        </DialogActions>
      </Dialog>
    </Section>
  );
}
