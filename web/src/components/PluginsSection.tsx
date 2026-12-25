import { useCallback, useEffect, useState } from 'react';
import {
  Box,
  Button,
  Chip,
  CircularProgress,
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
import { pluginIcon } from '../lib/pluginIcons';
import { mono, segmented } from '../theme/m3';
import type { PluginCatalog, PluginCatalogEntry, PluginSummary } from '../types';
import { PluginAccessDialog } from './PluginAccessDialog';
import { sectionProps } from './SectionedPage';

interface Props {
  plugins: PluginSummary[];
  onUpdated: (plugins: PluginSummary[]) => void;
  onOpen: (id: string) => void;
  onError: (e: unknown) => void;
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

  const load = useCallback(async (refresh = false) => {
    setLoading(true);
    setError('');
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
    try {
      const res = await api.installPlugin(entry.id);
      onInstalled(res.plugins, entry.id);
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
        {loading && !catalog ? (
          <Stack direction="row" alignItems="center" spacing={1.5} sx={{ py: 3 }}>
            <CircularProgress size={18} />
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
              const Icon = pluginIcon(entry.icon);
              const isInstalled = installedIds.has(entry.id);
              const toolCount = entry.tools.length + entry.actions.length;
              return (
                <Stack key={entry.id} direction="row" alignItems="center" spacing={1.5} sx={{ px: 2, py: 1.5 }}>
                  <Icon sx={{ fontSize: 20, color: isInstalled ? 'primary.main' : 'text.secondary', flexShrink: 0 }} />
                  <Box sx={{ flex: 1, minWidth: 0 }}>
                    <Stack direction="row" alignItems="center" spacing={1} flexWrap="wrap" useFlexGap>
                      <Typography variant="body2" fontWeight={600}>{entry.name}</Typography>
                      <Typography variant="caption" color="text.secondary" sx={{ fontFamily: mono }}>{entry.id}</Typography>
                      {entry.has_ui && <Chip size="small" label="UI" variant="outlined" />}
                      {entry.has_skill && <Chip size="small" label="skill" variant="outlined" />}
                      {toolCount > 0 && <Chip size="small" label={`${toolCount} ${toolCount === 1 ? 'tool' : 'tools'}`} variant="outlined" />}
                      {entry.env.length > 0 && (
                        <Chip size="small" variant="outlined" label={`env: ${entry.env.join(', ')}`} />
                      )}
                    </Stack>
                    {entry.description && (
                      <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.25, overflowWrap: 'anywhere' }}>
                        {entry.description}
                      </Typography>
                    )}
                  </Box>
                  <Button
                    size="small"
                    variant={isInstalled ? 'outlined' : 'contained'}
                    loading={installing === entry.id}
                    disabled={Boolean(installing) && installing !== entry.id}
                    onClick={() => void install(entry)}
                  >
                    {isInstalled ? 'Update' : 'Install'}
                  </Button>
                </Stack>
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
    <Box {...sectionProps('Plugins')} sx={{ mt: 4 }}>
      <Stack direction="row" alignItems="center" spacing={1} sx={{ mb: 1 }}>
        <Typography component="h2" variant="subtitle2">Plugins</Typography>
        <Typography variant="caption" color="text.secondary" sx={{ flex: 1 }}>
          {plugins.length} installed in plugins/
        </Typography>
        <Button size="small" startIcon={<DownloadIcon fontSize="small" />} onClick={() => setCatalogOpen(true)}>
          Official plugins
        </Button>
        <Tooltip title="Rescan plugins directory">
          <IconButton size="small" aria-label="Rescan plugins" onClick={() => void reload()}>
            <RefreshIcon fontSize="small" />
          </IconButton>
        </Tooltip>
      </Stack>

      {plugins.length === 0 ? (
        <Typography variant="body2" color="text.secondary">
          No plugins installed yet. Install one from Official plugins, or drop a folder with{' '}
          <Box component="span" sx={{ fontFamily: mono, fontSize: 12.5 }}>plugin.json</Box> into{' '}
          <Box component="span" sx={{ fontFamily: mono, fontSize: 12.5 }}>plugins/</Box> and rescan.
        </Typography>
      ) : (
        <Box sx={segmented}>
          {plugins.map((p) => {
            const Icon = pluginIcon(p.icon);
            const toolCount = p.tools.length + p.actions.length;
            return (
              <Stack key={p.id} direction="row" alignItems="center" spacing={1.5} sx={{ flexWrap: { xs: 'wrap', sm: 'nowrap' }, justifyContent: 'flex-end', px: 2, py: 1.5 }}>
                <Icon sx={{ fontSize: 20, color: p.enabled ? 'primary.main' : 'text.secondary', flexShrink: 0 }} />
                <Box sx={{ flex: { xs: '1 1 calc(100% - 48px)', sm: 1 }, minWidth: 0 }}>
                  <Stack direction="row" alignItems="center" spacing={1} flexWrap="wrap" useFlexGap>
                    <Typography variant="body2" fontWeight={600}>{p.name}</Typography>
                    <Typography variant="caption" color="text.secondary" sx={{ fontFamily: mono }}>{p.id}</Typography>
                    {p.has_ui && <Chip size="small" label="UI" variant="outlined" />}
                    {p.has_skill && <Chip size="small" label="skill" variant="outlined" />}
                    {toolCount > 0 && <Chip size="small" label={`${toolCount} ${toolCount === 1 ? 'tool' : 'tools'}`} variant="outlined" />}
                    {p.missing_env.length > 0 && (
                      <Chip size="small" color="warning" variant="outlined" label={`missing ${p.missing_env.join(', ')}`} />
                    )}
                    {p.access?.pending && <Chip size="small" color="warning" label="Needs approval" onClick={() => setAsking(p.id)} />}
                  </Stack>
                  {p.description && <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.25, overflowWrap: 'anywhere' }}>{p.description}</Typography>}
                  {p.warning && <Typography variant="caption" color="warning.main" sx={{ display: 'block', mt: 0.25, overflowWrap: 'anywhere' }}>{p.warning}</Typography>}
                  {p.error && <Typography variant="caption" color="error" sx={{ display: 'block', mt: 0.25, overflowWrap: 'anywhere' }}>{p.error}</Typography>}
                  {p.enabled && p.access?.mcp_state && <Typography variant="caption" color={p.access.mcp_state === 'failed' ? 'error' : 'text.secondary'} sx={{ display: 'block', mt: 0.25, overflowWrap: 'anywhere' }}>{p.access.mcp_state === 'ready' ? 'MCP server connected' : p.access.mcp_state === 'failed' ? `MCP server: ${p.access.mcp_problem ?? 'failed'}` : 'Connecting to its MCP server…'}</Typography>}
                </Box>
                {p.access && !p.error && <Button size="small" onClick={() => setAsking(p.id)}>Access</Button>}
                {p.has_ui && p.enabled && (
                  <Button size="small" endIcon={<OpenIcon sx={{ fontSize: 14 }} />} onClick={() => onOpen(p.id)}>Open</Button>
                )}
                <Tooltip title={`Remove ${p.name}`}>
                  <IconButton size="small" aria-label={`Remove ${p.name}`} onClick={() => setRemoving(p)}>
                    <DeleteIcon fontSize="small" />
                  </IconButton>
                </Tooltip>
                <Switch size="small" checked={p.enabled} disabled={Boolean(p.error)} slotProps={{ input: { 'aria-label': `Enable ${p.name}` } }} onChange={() => void toggle(p)} />
              </Stack>
            );
          })}
        </Box>
      )}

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
    </Box>
  );
}
