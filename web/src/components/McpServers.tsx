import { useEffect, useRef, useState } from 'react';
import { Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, IconButton, Stack, Switch, TextField, ToggleButton, ToggleButtonGroup, Tooltip, Typography } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import EditIcon from '@mui/icons-material/EditOutlined';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import RefreshIcon from '@mui/icons-material/Refresh';
import { api } from '../api';
import { useViewActive } from '../hooks/useViewActive';
import { mono, segmented } from '../theme/m3';
import type { McpServer, McpStatus } from '../types';
import { sectionProps } from './SectionedPage';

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

  const describe = (s: McpStatus) => (s.state === 'ready' ? `${s.tools.length} ${s.tools.length === 1 ? 'tool' : 'tools'}: ${s.tools.join(', ')}` : s.state === 'failed' ? s.error : s.state === 'disabled' ? 'Off' : 'Connecting…');

  return (
    <Box {...sectionProps('MCP servers')} sx={{ mt: 4 }}>
      <Stack direction="row" alignItems="center" spacing={1.5} sx={{ mb: 1 }}>
        <Typography component="h2" variant="subtitle2">MCP servers</Typography>
        <Typography variant="caption" color="text.secondary" sx={{ flex: 1 }}>Tools from other programs and services</Typography>
        <Button size="small" startIcon={<AddIcon />} onClick={() => setEditing('new')}>Add server</Button>
      </Stack>
      <Box sx={segmented}>
        {servers?.length === 0 && <Typography variant="body2" color="text.secondary" sx={{ p: 2 }}>No servers connected.</Typography>}
        {servers?.map((s) => (
          <Stack key={s.name} direction="row" alignItems="center" sx={{ pl: 2, pr: 1, py: 1.25 }}>
            <Box sx={{ flex: 1, minWidth: 0 }}>
              <Typography sx={{ fontFamily: mono, fontSize: 13, fontWeight: 600 }}>{s.name}</Typography>
              <Typography variant="caption" color={s.state === 'failed' ? 'error' : 'text.secondary'} sx={{ display: 'block', overflowWrap: 'anywhere' }}>{describe(s)}</Typography>
            </Box>
            {!s.server.disabled && <Tooltip title="Reconnect"><IconButton size="small" aria-label={`Reconnect ${s.name}`} loading={busy === s.name} onClick={() => act(s.name, () => api.saveMcp(s.name, s.server))}><RefreshIcon fontSize="small" /></IconButton></Tooltip>}
            {s.managed ? <Typography variant="caption" color="text.secondary" sx={{ px: 1, whiteSpace: 'nowrap' }}>Shared by your organization</Typography> : <>
            <Tooltip title="Edit"><IconButton size="small" aria-label={`Edit ${s.name}`} onClick={() => setEditing(s)}><EditIcon fontSize="small" /></IconButton></Tooltip>
            <Tooltip title="Remove"><IconButton size="small" aria-label={`Remove ${s.name}`} onClick={() => act(s.name, () => api.removeMcp(s.name))}><DeleteIcon fontSize="small" /></IconButton></Tooltip>
            <Switch checked={!s.server.disabled} disabled={busy === s.name} slotProps={{ input: { 'aria-label': `${s.name} is on` } }} onChange={(e) => act(s.name, () => api.saveMcp(s.name, { ...s.server, disabled: !e.target.checked }))} />
            </>}
          </Stack>
        ))}
      </Box>
      {editing && <ServerDialog status={editing === 'new' ? null : editing} onSaved={accept} onClose={() => setEditing(null)} />}
    </Box>
  );
}
