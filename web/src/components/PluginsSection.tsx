import { Box, Button, Chip, IconButton, Stack, Switch, Tooltip, Typography } from '@mui/material';
import OpenIcon from '@mui/icons-material/OpenInNew';
import RefreshIcon from '@mui/icons-material/Refresh';
import { api } from '../api';
import { pluginIcon } from '../lib/pluginIcons';
import { mono, segmented } from '../theme/m3';
import type { PluginSummary } from '../types';
import { sectionProps } from './SectionedPage';

interface Props {
  plugins: PluginSummary[];
  onUpdated: (plugins: PluginSummary[]) => void;
  onOpen: (id: string) => void;
  onError: (e: unknown) => void;
}

export function PluginsSection({ plugins, onUpdated, onOpen, onError }: Props) {
  const toggle = async (p: PluginSummary) => {
    try {
      onUpdated((await api.setPluginEnabled(p.id, !p.enabled)).plugins);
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

  return (
    <Box {...sectionProps('Plugins')} sx={{ mt: 4 }}>
      <Stack direction="row" alignItems="center" spacing={1} sx={{ mb: 1 }}>
        <Typography component="h2" variant="subtitle2">Plugins</Typography>
        <Typography variant="caption" color="text.secondary" sx={{ flex: 1 }}>
          {plugins.length} installed in plugins/
        </Typography>
        <Tooltip title="Rescan plugins directory">
          <IconButton size="small" aria-label="Rescan plugins" onClick={() => void reload()}>
            <RefreshIcon fontSize="small" />
          </IconButton>
        </Tooltip>
      </Stack>

      {plugins.length === 0 ? (
        <Typography variant="body2" color="text.secondary">
          No plugins installed yet. Drop a folder with <Box component="span" sx={{ fontFamily: mono, fontSize: 12.5 }}>plugin.json</Box> into <Box component="span" sx={{ fontFamily: mono, fontSize: 12.5 }}>plugins/</Box> and rescan.
        </Typography>
      ) : (
        <Box sx={segmented}>
          {plugins.map((p) => {
            const Icon = pluginIcon(p.icon);
            const toolCount = p.tools.length + p.actions.length;
            return (
              <Stack key={p.id} direction="row" alignItems="center" spacing={1.5} sx={{ px: 2, py: 1.5 }}>
                <Icon sx={{ fontSize: 20, color: p.enabled ? 'primary.main' : 'text.secondary', flexShrink: 0 }} />
                <Box sx={{ flex: 1, minWidth: 0 }}>
                  <Stack direction="row" alignItems="center" spacing={1} flexWrap="wrap" useFlexGap>
                    <Typography variant="body2" fontWeight={600}>{p.name}</Typography>
                    <Typography variant="caption" color="text.secondary" sx={{ fontFamily: mono }}>{p.id}</Typography>
                    {p.has_ui && <Chip size="small" label="UI" variant="outlined" />}
                    {p.has_skill && <Chip size="small" label="skill" variant="outlined" />}
                    {toolCount > 0 && <Chip size="small" label={`${toolCount} ${toolCount === 1 ? 'tool' : 'tools'}`} variant="outlined" />}
                    {p.missing_env.length > 0 && (
                      <Chip size="small" color="warning" variant="outlined" label={`missing ${p.missing_env.join(', ')}`} />
                    )}
                  </Stack>
                  {p.description && <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.25, overflowWrap: 'anywhere' }}>{p.description}</Typography>}
                  {p.warning && <Typography variant="caption" color="warning.main" sx={{ display: 'block', mt: 0.25, overflowWrap: 'anywhere' }}>{p.warning}</Typography>}
                  {p.error && <Typography variant="caption" color="error" sx={{ display: 'block', mt: 0.25, overflowWrap: 'anywhere' }}>{p.error}</Typography>}
                </Box>
                {p.has_ui && p.enabled && (
                  <Button size="small" endIcon={<OpenIcon sx={{ fontSize: 14 }} />} onClick={() => onOpen(p.id)}>Open</Button>
                )}
                <Switch size="small" checked={p.enabled} disabled={Boolean(p.error)} slotProps={{ input: { 'aria-label': `Enable ${p.name}` } }} onChange={() => void toggle(p)} />
              </Stack>
            );
          })}
        </Box>
      )}
    </Box>
  );
}
