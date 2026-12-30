import { useCallback, useEffect, useState } from 'react';
import { Alert, Box, Button, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Divider, Link, Stack, Typography } from '@mui/material';
import CheckCircleIcon from '@mui/icons-material/CheckCircleOutline';
import DownloadIcon from '@mui/icons-material/DownloadOutlined';
import LaunchIcon from '@mui/icons-material/LaunchOutlined';
import RefreshIcon from '@mui/icons-material/Refresh';
import { APP_DOWNLOADS, OPENING_HINT, appSystem, chaskiPairUrl, reachableByApp } from '../lib/desktopApp';
import { m3Tokens, mono } from '../theme/m3';
import { CopyButton } from './CopyButton';

/** Whether this browser is on a computer that can run the app. */
export const thisSystem = () => appSystem(navigator.userAgent, navigator.maxTouchPoints);

interface ConnectedDevice {
  id: string;
  name: string;
  trusted?: boolean;
}

interface PairResponse {
  code: string;
  expires_in: number;
}

/** Where to get the app that lets Chaski use a computer, and one-click pairing without copying tokens. */
export function ConnectComputerDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const [system] = useState(thisSystem);
  const [devices, setDevices] = useState<ConnectedDevice[]>([]);
  const [pair, setPair] = useState<PairResponse | null>(null);
  const [pairLoading, setPairLoading] = useState(false);
  const [pairError, setPairError] = useState('');

  const reachable = reachableByApp(location.protocol, location.hostname);
  const mine = APP_DOWNLOADS.filter((d) => d.system === system).slice(0, 2);
  const others = APP_DOWNLOADS.filter((d) => !mine.includes(d));
  const step = { fontWeight: 600, mb: 0.75 } as const;

  const generatePair = useCallback(async () => {
    setPairError('');
    setPairLoading(true);
    try {
      const resp = await fetch('/api/devices/pair', { method: 'POST' });
      if (!resp.ok) {
        throw new Error((await resp.text()).trim() || 'Could not create a pairing code.');
      }
      setPair(await resp.json());
    } catch (e) {
      setPairError(e instanceof Error ? e.message : 'Could not create a pairing code.');
    } finally {
      setPairLoading(false);
    }
  }, []);

  // Poll connected computers while the dialog is open so connection shows up immediately.
  useEffect(() => {
    if (!open) return;
    let disposed = false;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    async function poll() {
      try {
        const resp = await fetch('/api/devices', { signal: controller.signal });
        if (resp.ok && !disposed) setDevices(await resp.json());
      } catch {
        // Ignore transient polling failures.
      } finally {
        if (!disposed && !controller.signal.aborted) {
          timer = setTimeout(() => void poll(), 2000);
        }
      }
    }
    void poll();
    return () => {
      disposed = true;
      controller.abort();
      if (timer !== undefined) clearTimeout(timer);
    };
  }, [open]);

  // Create a fresh one-time pairing code when opened on a reachable address.
  useEffect(() => {
    if (!open || !reachable) {
      setPair(null);
      setPairError('');
      return;
    }
    void generatePair();
  }, [open, reachable, generatePair]);

  const pairLink = pair ? chaskiPairUrl(location.origin, pair.code) : '';

  return (
    <Dialog open={open} onClose={onClose} maxWidth="xs" fullWidth aria-labelledby="connect-computer-title">
      <DialogTitle id="connect-computer-title">Connect a computer</DialogTitle>
      <DialogContent>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
          Approve once on your computer — after that, Chaski automatically has access in your chats whenever the app is open.
        </Typography>

        {devices.length > 0 && (
          <Stack spacing={1} sx={{ mb: 2.5 }}>
            {devices.map((d) => (
              <Stack
                key={d.id}
                direction="row"
                alignItems="center"
                spacing={1}
                sx={{ px: 1.5, py: 1, borderRadius: 2, bgcolor: m3Tokens.surfaceContainerHigh }}
              >
                <CheckCircleIcon fontSize="small" color="success" />
                <Typography variant="body2" sx={{ flex: 1, fontWeight: 500, minWidth: 0, overflowWrap: 'anywhere' }}>
                  {d.name}
                </Typography>
                <Chip
                  size="small"
                  color={d.trusted ? 'success' : 'default'}
                  variant={d.trusted ? 'filled' : 'outlined'}
                  label={d.trusted ? 'Auto-approved' : 'Connected'}
                />
              </Stack>
            ))}
          </Stack>
        )}

        <Stack spacing={2.5}>
          <Box>
            <Typography component="h3" variant="body2" sx={step}>
              {devices.length > 0 ? 'Connect another computer' : '1. Pair the desktop app'}
            </Typography>
            {!reachable ? (
              <Alert severity="warning" variant="outlined">
                The desktop app needs an <strong>https://</strong> address (or localhost). Set up HTTPS for Chaski first.
              </Alert>
            ) : pairError ? (
              <Alert
                severity="error"
                variant="outlined"
                action={<Button color="inherit" size="small" onClick={() => void generatePair()}>Retry</Button>}
              >
                {pairError}
              </Alert>
            ) : (
              <Stack spacing={1.25}>
                <Button
                  variant="contained"
                  startIcon={pairLoading ? <CircularProgress size={16} color="inherit" /> : <LaunchIcon />}
                  component="a"
                  href={pairLink || undefined}
                  disabled={!pair || pairLoading}
                >
                  Open Chaski app
                </Button>
                {pair && (
                  <Stack spacing={0.75}>
                    <Typography variant="caption" color="text.secondary">
                      Or enter this one-time pairing code in the app (expires in 5 min):
                    </Typography>
                    <Stack direction="row" alignItems="center" spacing={1} sx={{ px: 1.5, py: 0.75, borderRadius: 2, bgcolor: m3Tokens.surfaceContainerHigh }}>
                      <Typography component="code" sx={{ flex: 1, fontFamily: mono, fontSize: 15, fontWeight: 600, letterSpacing: 1.5 }}>
                        {pair.code}
                      </Typography>
                      <CopyButton label="Copy pairing code" text={() => pair.code} />
                      <Button size="small" startIcon={<RefreshIcon />} onClick={() => void generatePair()} disabled={pairLoading} sx={{ minWidth: 'auto', px: 1 }}>
                        New
                      </Button>
                    </Stack>
                    <Stack direction="row" alignItems="center" spacing={1} sx={{ px: 1.5, py: 0.5, borderRadius: 2, bgcolor: m3Tokens.surfaceContainerHigh }}>
                      <Typography component="code" sx={{ flex: 1, minWidth: 0, fontFamily: mono, fontSize: 12, overflowWrap: 'anywhere', color: 'text.secondary' }}>
                        {location.origin}
                      </Typography>
                      <CopyButton label="Copy address" text={() => location.origin} />
                    </Stack>
                  </Stack>
                )}
              </Stack>
            )}
          </Box>

          <Divider />

          <Box>
            <Typography component="h3" variant="body2" sx={step}>
              {devices.length > 0 ? 'Need the app on another computer?' : '2. Don’t have the app yet?'}
            </Typography>
            <Stack spacing={1} alignItems="flex-start">
              {mine.map((d) => (
                <Button key={d.href} variant="outlined" size="small" startIcon={<DownloadIcon />} component="a" href={d.href}>
                  Download for {d.label}
                </Button>
              ))}
            </Stack>
            {system && (
              <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 1 }}>
                {OPENING_HINT[system]}
              </Typography>
            )}
            <Typography variant="caption" color="text.secondary" component="div" sx={{ mt: 1 }}>
              Also for{' '}
              {others.map((d, i) => (
                <span key={d.href}>
                  {i > 0 && ', '}
                  <Link href={d.href}>{d.label}</Link>
                </span>
              ))}
            </Typography>
          </Box>
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose}>Close</Button>
      </DialogActions>
    </Dialog>
  );
}
