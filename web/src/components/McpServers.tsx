import { useEffect, useRef, useState } from 'react';
import { Box, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, IconButton, Stack, Switch, TextField, ToggleButton, ToggleButtonGroup, Tooltip, Typography } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import EditIcon from '@mui/icons-material/EditOutlined';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import ProblemIcon from '@mui/icons-material/PriorityHigh';
import RefreshIcon from '@mui/icons-material/Refresh';
import ServerIcon from '@mui/icons-material/HubOutlined';
import { api } from '../api';
import { useViewActive } from '../hooks/useViewActive';
import { plural } from '../lib/format';
import { mono } from '../theme/m3';
import type { McpServer, McpStatus } from '../types';
import { ActionRow, CodeLine, ExpandRow, Section, SettingGroup, SettingRow } from './SettingRows';
import { Loader, ShapeIcon } from './Shapes';

const toLines = (values?: Record<string, string>) => Object.entries(values ?? {}).map(([k, v]) => `${k}=${v}`).join('\n');

function fromLines(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split('\n').filter((l) => l.trim())) {
    const at = line.indexOf('=');
    if (at < 1) throw new Error(`Write “${line.trim()}” as NAME=value`);
    out[line.slice(0, at).trim()] = line.slice(at + 1).trim();
  }
  return out;
}

function ServerDialog({ status, onSaved, onClose }: { status: McpStatus | null; onSaved: (servers: McpStatus[]) => void; onClose: () => void }) {
  const old = status?.server;
  const [name, setName] = useState(status?.name ?? '');
  const [kind, setKind] = useState<'command' | 'url'>(old?.url ? 'url' : 'command');
  const [command, setCommand] = useState(old?.command ?? '');
  const [args, setArgs] = useState((old?.args ?? []).join('\n'));
  const [url, setUrl] = useState(old?.url ?? '');
  const [values, setValues] = useState(toLines(old?.url ? old.headers : old?.env));
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);

  const save = async () => {
    setSaving(true);
    try {
      const pairs = fromLines(values);
      const server: McpServer = kind === 'url' ? { url: url.trim(), headers: pairs } : { command: command.trim(), args: args.split('\n').map((a) => a.trim()).filter(Boolean), env: pairs };
      onSaved((await api.saveMcp(name.trim(), { ...server, disabled: old?.disabled })).servers);
      onClose();
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not save the server');
      setSaving(false);
    }
  };

  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle>{status ? `Edit ${status.name}` : 'Add MCP server'}</DialogTitle>
      <DialogContent>
        <Stack spacing={2.5} sx={{ pt: 1 }}>
          {!status && <TextField autoFocus fullWidth size="small" label="Name" value={name} onChange={(e) => setName(e.target.value)} />}
          <ToggleButtonGroup exclusive size="small" value={kind} onChange={(_, v) => { if (v) { setKind(v); setValues(''); } }} aria-label="Kind of server">
            <ToggleButton value="command">Program on this machine</ToggleButton>
            <ToggleButton value="url">Web address</ToggleButton>
          </ToggleButtonGroup>
          {kind === 'command' ? (
            <>
              <TextField fullWidth size="small" label="Program" placeholder="npx" value={command} onChange={(e) => setCommand(e.target.value)} helperText="Runs with the same rights as Chaski. Only add servers you trust." />
              <TextField fullWidth multiline minRows={2} size="small" label="Arguments, one per line" value={args} onChange={(e) => setArgs(e.target.value)} />
            </>
          ) : <TextField fullWidth size="small" type="url" label="Address" placeholder="https://example.com/mcp" value={url} onChange={(e) => setUrl(e.target.value)} />}
          <TextField fullWidth multiline minRows={2} size="small" label={kind === 'url' ? 'Headers, one NAME=value per line' : 'Environment, one NAME=value per line'} value={values} onChange={(e) => setValues(e.target.value)} helperText="Use ${NAME} to take a value from .env. Saved values stay hidden." />
          {error && <Typography role="alert" variant="body2" color="error">{error}</Typography>}
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" loading={saving} disabled={!name.trim() || !(kind === 'url' ? url : command).trim()} onClick={save}>Save and connect</Button>
      </DialogActions>
    </Dialog>
  );
}

/** Lists MCP servers. onChanged runs when the set of available tools may have changed. */
export function McpServers({ onChanged, onError }: { onChanged: () => void; onError: (e: unknown) => void }) {
  const viewActive = useViewActive();
  const [servers, setServers] = useState<McpStatus[] | null>(null);
  const [editing, setEditing] = useState<McpStatus | 'new' | null>(null);
  const [busy, setBusy] = useState('');
  const [open, setOpen] = useState('');
  const connecting = servers?.some((s) => s.state === 'connecting');

  const revision = useRef(0);
  const toolSet = useRef<string>('');
  const lastPollErrorRef = useRef<string | null>(null);
  const accept = (list: McpStatus[]) => {
    revision.current++;
    lastPollErrorRef.current = null;
    setServers(list);
    const available = JSON.stringify(list.filter(s => s.state === 'ready')
      .map(s => [s.name, [...s.tools].sort()]).sort());
    if (available !== toolSet.current) {
      toolSet.current = available;
      onChanged();
    }
  };

  useEffect(() => {
    if (servers && (!connecting || !viewActive)) return;
    const version = revision.current;
    let cancelled = false;
    let failures = 0;
    let timer: ReturnType<typeof setTimeout>;
    const load = async () => {
      try {
        const result = await api.mcpServers();
        if (!cancelled && version === revision.current) {
          failures = 0;
          accept(result.servers);
        }
      } catch (error) {
        if (cancelled || version !== revision.current) return;
        const msg = error instanceof Error ? error.message : String(error);
        if (lastPollErrorRef.current !== msg) {
          lastPollErrorRef.current = msg;
          onError(error);
        }
        if (connecting) {
          failures++;
          timer = setTimeout(load, Math.min(30_000, 1500 * 2 ** (failures - 1)));
        }
      }
    };
    timer = setTimeout(load, servers ? 1500 : 0);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [servers, connecting, viewActive, onChanged, onError]);

  const act = async (name: string, fn: () => Promise<{ servers: McpStatus[] }>) => {
    setBusy(name);
    try {
      accept((await fn()).servers);
    } catch (e) {
      onError(e);
    }
    setBusy('');
  };

  const describe = (s: McpStatus) => (s.state === 'ready' ? plural(s.tools.length, 'tool') : s.state === 'disabled' ? 'Off' : 'Connecting…');

  return (
    <Section title="MCP servers" hint="Tools from other programs and services.">
      <SettingGroup>
        {servers?.length === 0 && <SettingRow title="No servers connected" hint="Add a program on this machine or a web address." leading={<ShapeIcon size={40} tone="neutral"><ServerIcon /></ShapeIcon>} />}
        {servers?.map((s) => (
          <ExpandRow
            key={s.name} open={open === s.name} onToggle={() => setOpen(open === s.name ? '' : s.name)}
            title={<Box component="span" sx={{ fontFamily: mono, fontSize: 13.5 }}>{s.name}</Box>}
            hint={`${describe(s)}${s.managed ? ' · Shared by your organization' : ''}`} problem={s.state === 'failed' ? s.error || 'Could not connect' : undefined}
            leading={s.state === 'connecting' ? <Loader size={40} /> : <ShapeIcon size={40} tone={s.state === 'ready' ? 'secondary' : s.state === 'failed' ? 'error' : 'neutral'}>{s.state === 'failed' ? <ProblemIcon /> : <ServerIcon />}</ShapeIcon>}
            actions={(
              <Stack direction="row" alignItems="center" spacing={1}>
                {!s.server.disabled && <Tooltip title="Reconnect"><IconButton aria-label={`Reconnect ${s.name}`} loading={busy === s.name} onClick={() => act(s.name, () => api.saveMcp(s.name, s.server))}><RefreshIcon sx={{ fontSize: 20 }} /></IconButton></Tooltip>}
                {!s.managed && <Switch checked={!s.server.disabled} disabled={busy === s.name} slotProps={{ input: { 'aria-label': `${s.name} is on` } }} onChange={(e) => act(s.name, () => api.saveMcp(s.name, { ...s.server, disabled: !e.target.checked }))} sx={{ m: 0 }} />}
              </Stack>
            )}
          >
            <Stack spacing={2}>
              {(s.server.url || s.server.command) && <CodeLine label={`Copy the ${s.server.url ? 'address' : 'command'} of ${s.name}`} text={s.server.url || [s.server.command, ...(s.server.args ?? [])].join(' ')} />}
              {s.tools.length > 0 && (
                <Stack component="ul" aria-label={`Tools of ${s.name}`} direction="row" flexWrap="wrap" gap={0.75} sx={{ listStyle: 'none', p: 0, m: 0 }}>
                  {s.tools.map((t) => <Chip key={t} component="li" size="small" variant="outlined" label={t} sx={{ fontFamily: mono, fontSize: 12 }} />)}
                </Stack>
              )}
              {!s.managed && (
                <Stack direction="row" flexWrap="wrap" gap={1}>
                  <Button variant="tonal" startIcon={<EditIcon />} aria-label={`Edit ${s.name}`} onClick={() => setEditing(s)}>Edit</Button>
                  <Button color="error" startIcon={<DeleteIcon />} aria-label={`Remove ${s.name}`} disabled={busy === s.name} onClick={() => act(s.name, () => api.removeMcp(s.name))}>Remove</Button>
                </Stack>
              )}
            </Stack>
          </ExpandRow>
        ))}
        <ActionRow><Button variant="tonal" startIcon={<AddIcon />} onClick={() => setEditing('new')}>Add server</Button></ActionRow>
      </SettingGroup>
      {editing && <ServerDialog status={editing === 'new' ? null : editing} onSaved={accept} onClose={() => setEditing(null)} />}
    </Section>
  );
}
