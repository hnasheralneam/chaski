import { useState } from 'react';
import { Box, Button, Checkbox, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, Stack, Typography } from '@mui/material';
import { api } from '../api';
import { DESKTOP_PLUGIN_ID } from '../lib/desktop';
import { mono } from '../theme/m3';
import type { ApprovalRule } from '../lib/settings';
import type { PluginAccess, PluginSummary } from '../types';

interface Props {
  plugin: PluginSummary;
  access: PluginAccess;
  onUpdated: (plugins: PluginSummary[]) => void;
  onClose: () => void;
}

/** Adds or removes the rule that lets the agent use a plugin's MCP tools without asking each time. */
async function setTrusted(id: string, on: boolean) {
  const { settings } = await api.getSettings();
  const tool = `mcp__${id}__*`;
  const mine = (r: ApprovalRule) => r.tool === tool && r.action === 'allow' && !r.pattern;
  if (settings.approvals.some(mine) === on) return;
  // Last, so that stricter rules of the user still come first.
  const approvals = on ? [...settings.approvals, { action: 'allow' as const, tool, pattern: '', reason: '' }] : settings.approvals.filter((r) => !mine(r));
  await api.putSettings({ ...settings, approvals });
}

/** Asks whether a plugin may reach the addresses it names, and takes that back later. */
export function PluginAccessDialog({ plugin, access, onUpdated, onClose }: Props) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  // On from the start for the desktop, which works in a container of its own.
  const [trust, setTrust] = useState(plugin.id === DESKTOP_PLUGIN_ID);
  const { mcp, network, sends, approved } = access;
  const granted = Boolean(approved.mcp || approved.network?.length);

  const answer = async (allow: boolean) => {
    setBusy(true);
    setError('');
    try {
      // The addresses shown here go along, so that a change in the meantime is refused and shown first.
      onUpdated((await api.updatePlugin(plugin.id, { approve: allow ? { mcp, network } : {} })).plugins);
      if (allow ? trust : approved.mcp) await setTrusted(plugin.id, allow);
      onClose();
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not save your answer');
      setBusy(false);
      api.plugins().then((r) => onUpdated(r.plugins), () => undefined);
    }
  };

  const address = (text: string, ok: boolean) => (
    <Stack key={text} direction="row" spacing={1} alignItems="baseline">
      <Typography sx={{ fontFamily: mono, fontSize: 13, overflowWrap: 'anywhere', minWidth: 0 }}>{text}</Typography>
      <Typography variant="caption" color={ok ? 'text.secondary' : 'warning.main'} sx={{ flexShrink: 0 }}>{ok ? 'approved' : 'new'}</Typography>
    </Stack>
  );

  return (
    <Dialog open onClose={() => !busy && onClose()} fullWidth maxWidth="sm">
      <DialogTitle>{access.pending ? `Let ${plugin.name} reach these addresses?` : `What ${plugin.name} may reach`}</DialogTitle>
      <DialogContent>
        <Stack spacing={2.5}>
          {mcp && (
            <Box>
              <Typography variant="body2" fontWeight={600}>Tools from an MCP server</Typography>
              {address(mcp, approved.mcp === mcp)}
              <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5 }}>
                The agent can use its tools and sends it what they need.{sends.length > 0 && ` Your ${sends.join(', ')} is sent there too.`}
              </Typography>
              {approved.mcp !== mcp && !access.problem && (
                <FormControlLabel
                  sx={{ mt: 0.5 }}
                  control={<Checkbox checked={trust} disabled={busy} onChange={(e) => setTrust(e.target.checked)} />}
                  label={<Typography variant="body2">Let the agent use them without asking you each time</Typography>}
                />
              )}
            </Box>
          )}
          {network.length > 0 && (
            <Box>
              <Typography variant="body2" fontWeight={600}>Connections from its page</Typography>
              {network.map((n) => address(n, approved.network?.includes(n) ?? false))}
              <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5 }}>The page can send anything it can read to {network.length > 1 ? 'these addresses' : 'this address'}, including what its own actions return.</Typography>
            </Box>
          )}
          {access.problem && <Typography variant="body2" color="warning.main" sx={{ overflowWrap: 'anywhere' }}>{access.problem}</Typography>}
          {error && <Typography role="alert" variant="body2" color="error" sx={{ overflowWrap: 'anywhere' }}>{error}</Typography>}
          {access.pending && <Typography variant="body2" color="text.secondary">The rest of the plugin works without this. You are asked again if an address changes.</Typography>}
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        {granted && <Button color="error" disabled={busy} onClick={() => void answer(false)} sx={{ mr: 'auto' }}>Take back approval</Button>}
        <Button disabled={busy} onClick={onClose}>{access.pending ? 'Not now' : 'Close'}</Button>
        {access.pending && <Button variant="contained" loading={busy} onClick={() => void answer(true)}>Approve</Button>}
      </DialogActions>
    </Dialog>
  );
}
