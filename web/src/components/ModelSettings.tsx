import { useEffect, useState } from 'react';
import { Box, Button, Chip, IconButton, Link, Stack, TextField, Tooltip, Typography } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import EditIcon from '@mui/icons-material/EditOutlined';
import EndpointIcon from '@mui/icons-material/DnsOutlined';
import LostIcon from '@mui/icons-material/PriorityHigh';
import { api } from '../api';
import { aliasFor, contextLabel, listedContext, type DiscoveredModel } from '../lib/models';
import type { Endpoint, Limits, ModelRow, SettingsResponse } from '../lib/settings';
import { ConfirmDialog } from './ConfirmDialog';
import { EndpointDialog } from './EndpointDialog';
import { FallbackChain } from './FallbackChain';
import { ModelBrowser } from './ModelBrowser';
import { ActionRow, Choice, ExpandRow, Pick, SettingGroup, SettingRow, SwitchRow } from './SettingRows';
import { ShapeIcon } from './Shapes';

interface Props {
  endpoints: Endpoint[];
  limits: Limits;
  rows: ModelRow[];
  defaultAlias: string;
  codingAlias: string;
  claudeGateway: boolean;
  codexGateway: boolean;
  fallbacks: string[];
  /** Changes when the saved models do, which may give the rows other keys. */
  revision: string;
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
  onGateways: (change: { claudeGateway?: boolean; codexGateway?: boolean }) => void;
}

export function ModelSettings({ endpoints, limits, rows, defaultAlias, codingAlias, claudeGateway, codexGateway, fallbacks, revision, managed, onEndpoints, onRemoved, onLimits, onRows, onDefault, onCoding, onFallbacks, onGateways }: Props) {
  const [editing, setEditing] = useState<Endpoint | 'new' | null>(null);
  const [browsing, setBrowsing] = useState<{ endpoint: Endpoint; models?: DiscoveredModel[] } | null>(null);
  const [removing, setRemoving] = useState<Endpoint | null>(null);
  const [error, setError] = useState('');
  const [open, setOpen] = useState<number[]>([]);
  useEffect(() => setOpen([]), [revision]);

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

  const choices = rows.filter((r) => r.alias).map((r) => ({ value: r.alias, label: labelFor(r) }));

  const problemOf = (r: ModelRow) => {
    if (!r.model.trim()) return 'Needs a model name';
    if (!r.alias.trim()) return 'Needs an alias';
    return rows.some((x) => x.key !== r.key && x.alias.trim() === r.alias.trim()) ? `The alias “${r.alias.trim()}” is used twice` : undefined;
  };

  const modelRow = (r: ModelRow) => {
    const locked = lockReason(r.alias);
    const limit = limits[r.endpoint]?.[r.model.trim()];
    const context = Number(r.contextWindow) || limit;
    const summary = [r.alias !== r.model.trim() && `“${r.alias}”`, context ? `${contextLabel(context)} context` : 'Automatic context', r.textOnly ? 'Text only' : 'Text and images'];
    return (
      <ExpandRow
        key={r.key} open={open.includes(r.key)} onToggle={() => setOpen(open.includes(r.key) ? open.filter((k) => k !== r.key) : [...open, r.key])}
        title={nameOf(r) || 'New model'} hint={summary.filter(Boolean).join(' · ')} problem={problemOf(r)}
        badges={(
          <>
            {r.alias && r.alias === defaultAlias && <Chip size="small" variant="outlined" color="primary" label="Default" />}
            {r.alias && r.alias === codingAlias && <Chip size="small" variant="outlined" color="secondary" label="Coding agent" />}
          </>
        )}
      >
        <Stack spacing={2}>
          <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: { xs: '1fr', sm: '2fr 1fr' } }}>
            <TextField variant="filled" size="small" label="Model name" value={r.model} onChange={(e) => setModelName(r, e.target.value)} sx={{ gridColumn: '1 / -1' }} />
            <TextField variant="filled" size="small" label="Alias" value={r.alias} helperText="The name used in Chaski for this model." onChange={(e) => rename(r, e.target.value)} />
            <TextField variant="filled" size="small" type="number" label="Context (tokens)" helperText="Empty uses the endpoint’s limit." placeholder={limit ? `Auto: ${limit}` : 'Auto'} slotProps={{ inputLabel: { shrink: true } }} value={r.contextWindow} onChange={(e) => patch(r.key, { contextWindow: e.target.value })} />
          </Box>
          <Stack direction="row" flexWrap="wrap" alignItems="center" justifyContent="space-between" gap={1.5}>
            <Choice aria-label="What the model accepts" value={r.textOnly ? 'text' : 'images'} options={[{ value: 'images', label: 'Text and images' }, { value: 'text', label: 'Text only' }]} onChange={(v) => patch(r.key, { textOnly: v === 'text' })} />
            <Stack direction="row" flexWrap="wrap" alignItems="center" gap={1}>
              {locked && <Typography variant="body2" color="text.secondary">{locked}.</Typography>}
              <Button color="error" startIcon={<DeleteIcon />} aria-label={`Remove model ${labelFor(r)}`} disabled={Boolean(locked)} onClick={() => onRows(rows.filter((x) => x.key !== r.key))}>Remove model</Button>
            </Stack>
          </Stack>
        </Stack>
      </ExpandRow>
    );
  };

  const addByName = (endpoint: string) => {
    onRows([...rows, { key: nextKey, endpoint, alias: '', model: '', contextWindow: '', textOnly: false }]);
    setOpen([...open, nextKey]);
  };

  return (
    <Stack spacing={3}>
      <SettingGroup>
        <SettingRow wide title="Default model" hint="For new sessions." control={(ids) => <Pick {...ids} value={defaultAlias} placeholder="Choose a model" options={choices} onChange={onDefault} />} />
        <SettingRow wide title="Coding agent model" hint="For Pi and gateway retries. Other runs use each CLI’s default model." control={(ids) => <Pick {...ids} value={codingAlias} placeholder="Choose a model" options={choices} onChange={onCoding} />} />
        <SwitchRow title="Retry Claude Code through the gateway" hint="After a login failure." checked={claudeGateway} onChange={(on) => onGateways({ claudeGateway: on })} />
        <SwitchRow title="Retry Codex through the gateway" hint="After a login failure." checked={codexGateway} onChange={(on) => onGateways({ codexGateway: on })} />
      </SettingGroup>

      {groups.map((e) => (
        <SettingGroup key={e.id}>
          <SettingRow
            heading="h3" title={e.name} leading={<ShapeIcon size={40} tone={e.lost ? 'error' : 'secondary'}>{e.lost ? <LostIcon /> : <EndpointIcon />}</ShapeIcon>}
            hint={`${e.base_url}${e.lost ? '' : e.key_set ? ' · key set' : ' · no key'}`}
            control={e.id && !e.lost && (
              <>
                <Tooltip title="Edit name, address, or key"><IconButton aria-label={`Edit ${e.name}`} onClick={() => setEditing(e)}><EditIcon sx={{ fontSize: 20 }} /></IconButton></Tooltip>
                <Tooltip title="Remove endpoint"><IconButton aria-label={`Remove ${e.name}`} onClick={() => setRemoving(e)}><DeleteIcon sx={{ fontSize: 20 }} /></IconButton></Tooltip>
              </>
            )}
          />
          {rows.filter((r) => r.endpoint === e.id).map(modelRow)}
          {!e.lost && (
            <ActionRow>
              <Button variant="tonal" startIcon={<AddIcon />} onClick={() => setBrowsing({ endpoint: e })}>Add models</Button>
              <Button onClick={() => addByName(e.id)}>Add by name</Button>
            </ActionRow>
          )}
        </SettingGroup>
      ))}
      <Box>
        {managed ? (
          <Typography variant="body2" color="text.secondary">
            Your organization provides these models through Chaski Enterprise. Personal keys, if you may use them, are added in the {managed.dashboard ? <Link href={`${managed.dashboard}/?return_to=${encodeURIComponent(window.location.pathname + window.location.hash)}#my`}>Enterprise Console</Link> : 'Enterprise Console'}.
          </Typography>
        ) : <Button variant="contained" startIcon={<AddIcon />} onClick={() => setEditing('new')}>Add endpoint</Button>}
        {error && <Typography role="alert" variant="body2" color="error" sx={{ mt: 1 }}>{error}</Typography>}
      </Box>
      <FallbackChain chain={fallbacks} models={choices.map((c) => ({ alias: c.value, label: c.label }))} onChange={onFallbacks} />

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
