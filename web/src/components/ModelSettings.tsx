import { useState } from 'react';
import { Box, Button, Checkbox, FormControlLabel, IconButton, Link, MenuItem, Stack, TextField, Tooltip, Typography } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import EditIcon from '@mui/icons-material/EditOutlined';
import { api } from '../api';
import { aliasFor, listedContext, type DiscoveredModel } from '../lib/models';
import type { Endpoint, Limits, ModelRow, SettingsResponse } from '../lib/settings';
import { m3Tokens } from '../theme/m3';
import { ConfirmDialog } from './ConfirmDialog';
import { EndpointDialog } from './EndpointDialog';
import { FallbackChain } from './FallbackChain';
import { ModelBrowser } from './ModelBrowser';

interface Props {
  endpoints: Endpoint[];
  limits: Limits;
  rows: ModelRow[];
  defaultAlias: string;
  gateways: React.ReactNode;
  codingAlias: string;
  fallbacks: string[];
  /** Set when Chaski Enterprise provides the models; its dashboard is where keys are added. */
  managed?: { dashboard?: string };
  onEndpoints: (endpoints: Endpoint[]) => void;
  /** An endpoint and its models are gone from the server. */
  onRemoved: (id: string, response: SettingsResponse) => void;
  onLimits: (endpoint: string, limits: Record<string, number>) => void;
  onRows: (rows: ModelRow[]) => void;
  onDefault: (alias: string) => void;
  onCoding: (alias: string) => void;
  onFallbacks: (chain: string[]) => void;
}

export function ModelSettings({ endpoints, limits, rows, defaultAlias, codingAlias, gateways, fallbacks, managed, onEndpoints, onRemoved, onLimits, onRows, onDefault, onCoding, onFallbacks }: Props) {
  const [editing, setEditing] = useState<Endpoint | 'new' | null>(null);
  const [browsing, setBrowsing] = useState<{ endpoint: Endpoint; models?: DiscoveredModel[] } | null>(null);
  const [removing, setRemoving] = useState<Endpoint | null>(null);
  const [error, setError] = useState('');

  const nextKey = Math.max(0, ...rows.map((r) => r.key)) + 1;
  const patch = (key: number, change: Partial<ModelRow>) => onRows(rows.map((r) => (r.key === key ? { ...r, ...change } : r)));

  // Renaming an alias carries along the pickers that point at it.
  const relink = (from: string, to: string) => {
    if (!from) return;
    if (from === defaultAlias) onDefault(to);
    if (from === codingAlias) onCoding(to);
    if (fallbacks.includes(from)) onFallbacks(fallbacks.map((a) => (a === from ? to : a)));
  };

  const rename = (row: ModelRow, alias: string) => {
    patch(row.key, { alias });
    relink(row.alias, alias);
  };

  const freeAlias = (model: string, endpoint: string, others: ModelRow[]) => aliasFor(model, endpoint, (a) => others.some((r) => r.alias === a));

  // Typing a model name fills in the alias while that is empty or still the one made from the old name.
  const setModelName = (row: ModelRow, model: string) => {
    const others = rows.filter((r) => r.key !== row.key);
    const made = !row.alias || row.alias === freeAlias(row.model.trim(), row.endpoint, others);
    const linked = [defaultAlias, codingAlias, ...fallbacks].includes(row.alias);
    const alias = !made ? row.alias : model.trim() ? freeAlias(model.trim(), row.endpoint, others) : linked ? row.alias : '';
    patch(row.key, { model, alias });
    if (alias) relink(row.alias, alias);
  };

  const addModels = (endpoint: Endpoint, picked: DiscoveredModel[], all: DiscoveredModel[]) => {
    onLimits(endpoint.id, Object.fromEntries(all.filter((m) => m.context_window).map((m) => [m.id, m.context_window])));
    const next = [...rows];
    picked.forEach((m, i) => {
      next.push({ key: nextKey + i, endpoint: endpoint.id, alias: freeAlias(m.id, endpoint.id, next), model: m.id, contextWindow: String(listedContext(m) || ''), textOnly: m.supports_vision === false });
    });
    onRows(next);
    setBrowsing(null);
  };

  const remove = async (endpoint: Endpoint) => {
    setRemoving(null);
    setError('');
    try {
      onRemoved(endpoint.id, await api.removeEndpoint(endpoint.id));
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not remove the endpoint');
    }
  };

  const lockReason = (alias: string) => {
    if (alias && alias === defaultAlias) return 'This is the default model';
    if (alias && alias === codingAlias) return 'The coding agent uses this model';
    return '';
  };

  // Models whose endpoint is gone still need a place, so that they can be removed.
  const lost = [...new Set(rows.map((r) => r.endpoint))].filter((id) => !endpoints.some((e) => e.id === id));
  const groups: (Endpoint & { lost?: boolean })[] = [...endpoints, ...lost.map((id) => ({ id, name: id || 'Main gateway', base_url: 'No longer set up', provider: '', key_set: false, lost: true }))];

  const nameOf = (r: ModelRow) => r.model.trim() || r.alias;
  const labelFor = (r: ModelRow) => {
    const elsewhere = rows.some((x) => x.endpoint !== r.endpoint && nameOf(x) === nameOf(r));
    return elsewhere ? `${nameOf(r)} · ${groups.find((g) => g.id === r.endpoint)?.name ?? r.endpoint}` : nameOf(r);
  };

  const picker = (label: string, value: string, onChange: (alias: string) => void) => (
    <TextField select fullWidth size="small" label={label} value={rows.some((r) => r.alias === value) ? value : ''} onChange={(e) => onChange(e.target.value)}>
      {rows.filter((r) => r.alias).map((r) => <MenuItem key={r.key} value={r.alias}>{labelFor(r)}</MenuItem>)}
    </TextField>
  );

  const modelRow = (r: ModelRow) => {
    const locked = lockReason(r.alias);
    const limit = limits[r.endpoint]?.[r.model.trim()];
    return (
      <Box key={r.key} sx={{ display: 'grid', gap: 1.5, alignItems: 'center', gridTemplateColumns: { xs: '1fr 40px', md: '1fr 160px 168px 104px 40px' }, pb: { xs: 2, md: 0 }, borderBottom: { xs: `1px solid ${m3Tokens.outlineVariant}`, md: 0 } }}>
        <TextField size="small" label="Model name" value={r.model} onChange={(e) => setModelName(r, e.target.value)} />
        <TextField size="small" label="Alias" value={r.alias} onChange={(e) => rename(r, e.target.value)} sx={{ gridColumn: { xs: '1 / -1', md: 'auto' }, gridRow: { xs: 2, md: 'auto' } }} />
        <TextField size="small" type="number" label="Context (tokens)" title="Leave empty to use the limit the endpoint reports" placeholder={limit ? `Auto: ${limit}` : 'Auto'} slotProps={{ inputLabel: { shrink: true } }} value={r.contextWindow} onChange={(e) => patch(r.key, { contextWindow: e.target.value })} sx={{ gridColumn: { xs: '1 / -1', md: 'auto' }, gridRow: { xs: 3, md: 'auto' } }} />
        <FormControlLabel title="Whether this model accepts images" control={<Checkbox size="small" checked={!r.textOnly} onChange={(e) => patch(r.key, { textOnly: !e.target.checked })} />} label="Images" slotProps={{ typography: { variant: 'body2' } }} sx={{ mr: 0, gridRow: { xs: 4, md: 'auto' } }} />
        <Tooltip title={locked || 'Remove model'}>
          <span>
            <IconButton size="small" aria-label={`Remove model ${labelFor(r)}`} disabled={Boolean(locked)} onClick={() => onRows(rows.filter((x) => x.key !== r.key))}><DeleteIcon fontSize="small" /></IconButton>
          </span>
        </Tooltip>
      </Box>
    );
  };

  return (
    <Stack spacing={2.5}>
      {groups.map((e) => {
        const own = rows.filter((r) => r.endpoint === e.id);
        return (
          <Box key={e.id} component="section" aria-label={e.name} sx={{ p: 2, borderRadius: 5, bgcolor: m3Tokens.surfaceContainer }}>
            <Stack direction="row" alignItems="center" spacing={0.5} sx={{ mb: own.length ? 2 : 1 }}>
              <Box sx={{ flex: 1, minWidth: 0 }}>
                <Typography component="h3" variant="body2" fontWeight={600}>{e.name}</Typography>
                <Typography variant="caption" color={e.lost ? 'error' : 'text.secondary'} sx={{ display: 'block', overflowWrap: 'anywhere' }}>{e.base_url}{!e.lost && (e.key_set ? ' · key set' : ' · no key')}</Typography>
              </Box>
              {e.id && !e.lost && (
                <>
                  <Tooltip title="Edit name, address, or key"><IconButton size="small" aria-label={`Edit ${e.name}`} onClick={() => setEditing(e)}><EditIcon fontSize="small" /></IconButton></Tooltip>
                  <Tooltip title="Remove endpoint"><IconButton size="small" aria-label={`Remove ${e.name}`} onClick={() => setRemoving(e)}><DeleteIcon fontSize="small" /></IconButton></Tooltip>
                </>
              )}
            </Stack>
            <Stack spacing={2}>{own.map(modelRow)}</Stack>
            {!e.lost && (
              <Stack direction="row" spacing={1} sx={{ mt: own.length ? 1.5 : 0 }}>
                <Button size="small" startIcon={<AddIcon />} onClick={() => setBrowsing({ endpoint: e })}>Add models</Button>
                <Button size="small" color="inherit" onClick={() => onRows([...rows, { key: nextKey, endpoint: e.id, alias: '', model: '', contextWindow: '', textOnly: false }])}>Add by name</Button>
              </Stack>
            )}
          </Box>
        );
      })}
      <Box>
        {managed ? (
          <Typography variant="body2" color="text.secondary">
            Your organization provides these models through Chaski Enterprise. Personal keys, if you may use them, are added in the {managed.dashboard ? <Link href={`${managed.dashboard}/?return_to=${encodeURIComponent(window.location.pathname + window.location.hash)}#my`}>Enterprise Console</Link> : 'Enterprise Console'}.
          </Typography>
        ) : <Button variant="outlined" startIcon={<AddIcon />} onClick={() => setEditing('new')}>Add endpoint</Button>}
        {error && <Typography role="alert" variant="body2" color="error" sx={{ mt: 1 }}>{error}</Typography>}
      </Box>
      <Stack direction={{ xs: 'column', md: 'row' }} spacing={2}>
        {picker('Default for new sessions', defaultAlias, onDefault)}
        {picker('Coding agent model', codingAlias, onCoding)}
      </Stack>
      <Typography variant="body2">Pi and gateway retries use the coding agent model. Other runs use each CLI’s default model.</Typography>
      {gateways}
      <FallbackChain chain={fallbacks} models={rows.filter((r) => r.alias).map((r) => ({ alias: r.alias, label: labelFor(r) }))} onChange={onFallbacks} />

      {editing && (
        <EndpointDialog
          endpoint={editing === 'new' ? null : editing} names={endpoints.map((e) => e.name)} onClose={() => setEditing(null)}
          onSaved={(id, list, models) => {
            onEndpoints(list);
            onLimits(id, Object.fromEntries(models.filter((m) => m.context_window).map((m) => [m.id, m.context_window])));
            setEditing(null);
            if (editing === 'new') setBrowsing({ endpoint: list.find((e) => e.id === id)!, models });
          }}
        />
      )}
      {browsing && (
        <ModelBrowser
          endpoint={browsing.endpoint} initial={browsing.models} used={rows.filter((r) => r.endpoint === browsing.endpoint.id).map((r) => r.model.trim())}
          onAdd={(picked, all) => addModels(browsing.endpoint, picked, all)} onClose={() => setBrowsing(null)}
        />
      )}
      <ConfirmDialog
        open={Boolean(removing)} title={`Remove ${removing?.name}?`} confirmLabel="Remove" body="Its key and models are removed right away. Sessions that use them switch to the default model."
        onConfirm={() => removing && remove(removing)} onClose={() => setRemoving(null)}
      />
    </Stack>
  );
}
