import { useState } from 'react';
import { Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, Link, Stack, Typography } from '@mui/material';
import DownloadIcon from '@mui/icons-material/DownloadOutlined';
import { APP_DOWNLOADS, OPENING_HINT, appSystem, reachableByApp } from '../lib/desktopApp';
import { m3Tokens, mono } from '../theme/m3';
import { CopyButton } from './CopyButton';

/** Whether this browser is on a computer that can run the app. */
export const thisSystem = () => appSystem(navigator.userAgent, navigator.maxTouchPoints);

/** Where to get the app that lets Chaski use a computer, and how to connect it. */
export function ConnectComputerDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const [system] = useState(thisSystem);
  const mine = APP_DOWNLOADS.filter((d) => d.system === system).slice(0, 2);
  const others = APP_DOWNLOADS.filter((d) => !mine.includes(d));
  const step = { fontWeight: 600, mb: 0.75 } as const;
  return (
    <Dialog open={open} onClose={onClose} maxWidth="xs" fullWidth aria-labelledby="connect-computer-title">
      <DialogTitle id="connect-computer-title">Connect a computer</DialogTitle>
      <DialogContent>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 2.5 }}>
          With the Chaski app, Chaski can run commands on your computer. You approve each chat on the computer first.
        </Typography>
        <Stack spacing={2.5}>
          <Box>
            <Typography component="h3" variant="body2" sx={step}>1. Install the app</Typography>
            <Stack spacing={1} alignItems="flex-start">
              {mine.map((d) => (
                <Button key={d.href} variant="contained" size="small" startIcon={<DownloadIcon />} component="a" href={d.href}>
                  Download for {d.label}
                </Button>
              ))}
            </Stack>
            {system && <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 1 }}>{OPENING_HINT[system]}</Typography>}
            <Typography variant="caption" color="text.secondary" component="div" sx={{ mt: 1 }}>
              Also for{' '}
              {others.map((d, i) => <span key={d.href}>{i > 0 && ', '}<Link href={d.href}>{d.label}</Link></span>)}
            </Typography>
          </Box>
          <Box>
            <Typography component="h3" variant="body2" sx={step}>2. Open it and connect to this address</Typography>
            {reachableByApp(location.protocol, location.hostname) ? (
              <Stack direction="row" alignItems="center" spacing={1} sx={{ px: 1.5, py: 0.75, borderRadius: 2, bgcolor: m3Tokens.surfaceContainerHigh }}>
                <Typography component="code" sx={{ flex: 1, minWidth: 0, fontFamily: mono, fontSize: 12.5, overflowWrap: 'anywhere' }}>{location.origin}</Typography>
                <CopyButton label="Copy address" text={() => location.origin} />
              </Stack>
            ) : (
              <Typography variant="body2" color="text.secondary">The app needs an https:// address, and this one is not. Set up HTTPS for Chaski first.</Typography>
            )}
            <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 1 }}>
              Use the same sign-in token as here. It is also in <Link href="#/settings" onClick={onClose}>Settings</Link>, under System.
            </Typography>
          </Box>
          <Box>
            <Typography component="h3" variant="body2" sx={step}>3. Choose the computer in a chat</Typography>
            <Typography variant="body2" color="text.secondary">Pick it from Computer access, below the message box.</Typography>
          </Box>
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose}>Close</Button>
      </DialogActions>
    </Dialog>
  );
}
