import { useState } from 'react';
import { Box, Button, Checkbox, FormControlLabel, IconButton, MenuItem, Stack, TextField, Tooltip, Typography } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import RefreshIcon from '@mui/icons-material/Refresh';
import { api } from '../api';
import type { ModelRow } from '../lib/settings';
import { m3Tokens } from '../theme/m3';
import { FallbackChain } from './FallbackChain';

interface Props {
  /** Context sizes the gateway reports, by model name. */
  limits: Record<string, number>;
  rows: ModelRow[];
  defaultAlias: string;
  piAlias: string;
  fallbacks: string[];
  onLimits: (limits: Record<string, number>) => void;
  onRows: (rows: ModelRow[]) => void;
  onDefault: (alias: string) => void;
  onPi: (alias: string) => void;
  onFallbacks: (chain: string[]) => void;
}

export function ModelSettings({ limits, rows, defaultAlias, piAlias, fallbacks, onLimits, onRows, onDefault, onPi, onFallbacks }: Props) {
  const [querying, setQuerying] = useState(false);
  const [queryStatus, setQueryStatus] = useState('');
  const [queryError, setQueryError] = useState('');

  const patch = (key: number, change: Partial<ModelRow>) => onRows(rows.map((r) => (r.key === key ? { ...r, ...change } : r)));

  // Renaming a model key carries along the pickers that point at it.
  const relink = (from: string, to: string) => {
    if (!from) return;
    if (from === defaultAlias) onDefault(to);
    if (from === piAlias) onPi(to);
    if (fallbacks.includes(from)) onFallbacks(fallbacks.map((a) => (a === from ? to : a)));
  };

  const rename = (row: ModelRow, alias: string) => {
    patch(row.key, { alias });
    relink(row.alias, alias);
  };

  // Typing a model name automatically populates the key if it is empty or still matches the old model name.
  const setModelName = (row: ModelRow, model: string) => {
    const syncKey = !row.alias || row.alias === row.model;
    const nextAlias = syncKey ? model.trim() : row.alias;
    patch(row.key, { model, alias: nextAlias });
    if (syncKey) relink(row.alias, nextAlias);
  };

  const queryEndpoint = async () => {
    setQuerying(true);
    setQueryStatus('');
    setQueryError('');
    try {
      const res = await api.discoverModels();
      onLimits(res.context_limits ?? {});
      const discovered = res.models ?? [];
      const byModel = new Set(rows.map((r) => r.model.trim()));
      const nextRows = rows.map((r) => {
        const hit = discovered.find((d) => d.id === r.model.trim());
        if (!hit) return r;
        return { ...r, ...(hit.supports_vision !== undefined && { textOnly: !hit.supports_vision }) };
      });
      let nextKey = Math.max(0, ...nextRows.map((r) => r.key)) + 1;
      let added = 0;
      for (const d of discovered) {
        if (!byModel.has(d.id)) {
          nextRows.push({
            key: nextKey++,
            alias: d.id,
            model: d.id,
            contextWindow: '',
            textOnly: d.supports_vision === false,
          });
          added++;
        }
      }
      onRows(nextRows);
      setQueryStatus(`Found ${discovered.length} model${discovered.length === 1 ? '' : 's'} on endpoint${added ? ` (${added} added)` : ' (limits refreshed)'}.`);
    } catch (e) {
      setQueryError(e instanceof Error ? e.message : 'Could not query endpoint');
    } finally {
      setQuerying(false);
    }
  };

  const lockReason = (alias: string) => {
    if (alias && alias === defaultAlias) return 'This is the default model';
    if (alias && alias === piAlias) return 'The coding agent uses this model';
    return '';
  };

  const labelFor = (r: ModelRow) => r.model.trim() || r.alias;

  const picker = (label: string, value: string, onChange: (alias: string) => void) => (
    <TextField select fullWidth size="small" label={label} value={rows.some((r) => r.alias === value) ? value : ''} onChange={(e) => onChange(e.target.value)}>
      {rows.filter((r) => r.alias).map((r) => <MenuItem key={r.key} value={r.alias}>{labelFor(r)}</MenuItem>)}
    </TextField>
  );

  return (
    <Stack spacing={2}>
      {rows.map((r) => {
        const locked = lockReason(r.alias);
        return (
          <Box key={r.key} sx={{ display: 'grid', gap: 1.5, alignItems: 'center', gridTemplateColumns: { xs: '1fr 40px', md: '1fr 160px 168px 104px 40px' }, pb: { xs: 2, md: 0 }, borderBottom: { xs: `1px solid ${m3Tokens.outlineVariant}`, md: 0 } }}>
            <TextField size="small" label="Model name" value={r.model} onChange={(e) => setModelName(r, e.target.value)} />
            <TextField size="small" label="Key (optional)" value={r.alias} onChange={(e) => rename(r, e.target.value)} sx={{ gridColumn: { xs: '1 / -1', md: 'auto' }, gridRow: { xs: 2, md: 'auto' } }} />
            <TextField size="small" type="number" label="Context (tokens)" title="Leave empty to use the limit your gateway reports" placeholder={limits[r.model.trim()] ? `Auto: ${limits[r.model.trim()]}` : 'Auto'} slotProps={{ inputLabel: { shrink: true } }} value={r.contextWindow} onChange={(e) => patch(r.key, { contextWindow: e.target.value })} sx={{ gridColumn: { xs: '1 / -1', md: 'auto' }, gridRow: { xs: 3, md: 'auto' } }} />
            <FormControlLabel title="Whether this model accepts images" control={<Checkbox size="small" checked={!r.textOnly} onChange={(e) => patch(r.key, { textOnly: !e.target.checked })} />} label="Images" slotProps={{ typography: { variant: 'body2' } }} sx={{ mr: 0, gridRow: { xs: 4, md: 'auto' } }} />
            <Tooltip title={locked || 'Remove model'}>
              <span>
                <IconButton size="small" aria-label={`Remove model ${labelFor(r)}`} disabled={Boolean(locked)} onClick={() => onRows(rows.filter((x) => x.key !== r.key))}><DeleteIcon fontSize="small" /></IconButton>
              </span>
            </Tooltip>
          </Box>
        );
      })}
      <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
        <Button size="small" startIcon={<AddIcon />} onClick={() => onRows([...rows, { key: Math.max(0, ...rows.map((r) => r.key)) + 1, alias: '', model: '', contextWindow: '', textOnly: false }])}>
          Add model
        </Button>
        <Button size="small" variant="outlined" startIcon={<RefreshIcon />} disabled={querying} onClick={queryEndpoint}>
          {querying ? 'Querying…' : 'Query endpoint'}
        </Button>
        {queryStatus && <Typography variant="caption" color="text.secondary">{queryStatus}</Typography>}
        {queryError && <Typography variant="caption" color="error" role="alert">{queryError}</Typography>}
      </Stack>
      <Stack direction={{ xs: 'column', md: 'row' }} spacing={2}>
        {picker('Default for new sessions', defaultAlias, onDefault)}
        {picker('Coding agent (Pi)', piAlias, onPi)}
      </Stack>
      <FallbackChain chain={fallbacks} models={rows.filter((r) => r.alias).map((r) => ({ alias: r.alias, label: labelFor(r) }))} onChange={onFallbacks} />
    </Stack>
  );
}
