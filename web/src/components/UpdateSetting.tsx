import { useState, type ReactNode } from 'react';
import { Box, Button, Link, Stack, Typography } from '@mui/material';
import CheckIcon from '@mui/icons-material/Check';
import ErrorIcon from '@mui/icons-material/PriorityHigh';
import PausedIcon from '@mui/icons-material/PauseOutlined';
import UpdateIcon from '@mui/icons-material/ArrowUpward';
import { api, type UpdateStatus } from '../api';
import { plural } from '../lib/format';
import { m3Tokens } from '../theme/m3';
import { Markdown } from './Markdown';
import { CodeLine, ExpandRow, SettingGroup, SettingRow } from './SettingRows';
import { Loader, ShapeIcon } from './Shapes';

interface Props {
  updates: UpdateStatus;
  onUpdates?: (status: UpdateStatus) => void;
  onError: (e: unknown) => void;
}

const STATES = { current: 'Up to date', unknown: 'Unable to compare this build', disabled: 'Update checks are off', checking: 'Checking for updates…', available: '' };

const Value = ({ children }: { children: ReactNode }) => <Typography variant="body2" fontWeight={600}>{children}</Typography>;

/** What is installed, what is available, and the upgrade between them. */
export function UpdateSetting({ updates, onUpdates, onError }: Props) {
  const [checking, setChecking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [notes, setNotes] = useState(false);

  const run = async (setFlag: (on: boolean) => void, request: () => Promise<UpdateStatus>) => {
    setFlag(true);
    try {
      onUpdates?.(await request());
    } catch (e) {
      onError(e);
    } finally {
      setFlag(false);
    }
  };

  const { upgrade, available } = updates;
  const git = updates.channel === 'git';
  const running = upgrade?.state === 'downloading' || upgrade?.state === 'waiting' || upgrade?.state === 'restarting';
  const canUpgrade = Boolean(available && updates.channel === 'release' && (!upgrade || upgrade.state === 'idle' || upgrade.state === 'failed'));
  const canCheck = updates.state !== 'disabled' && updates.state !== 'unknown';
  const target = upgrade?.target || available;
  const failed = upgrade?.state === 'failed';
  const link = available && `https://github.com/${updates.repo || 'hnasheralneam/chaski'}/${git ? 'commit/' : 'releases/tag/'}${available}`;

  const title = upgrade?.state === 'downloading' ? `Downloading ${target}…`
    : upgrade?.state === 'waiting' ? `Ready to restart into ${target}`
      : upgrade?.state === 'restarting' ? upgrade.message || `Restarting into ${target}…`
        : available ? `${available} is available`
          : updates.state === 'checking' && updates.failed ? 'Waiting to retry' : STATES[updates.state];

  const icon = running ? <Loader size={64} /> : (
    <ShapeIcon size={64} tone={failed ? 'error' : available ? 'accent' : 'secondary'}>
      {failed ? <ErrorIcon /> : available ? <UpdateIcon /> : updates.state === 'current' ? <CheckIcon /> : updates.state === 'checking' ? <UpdateIcon /> : <PausedIcon />}
    </ShapeIcon>
  );

  return (
    <SettingGroup>
      <Box sx={{ p: { xs: 2, sm: 2.5 }, ...((available || running) && { '&&': { bgcolor: m3Tokens.secondaryContainer, color: m3Tokens.onSecondaryContainer } }) }}>
        <Stack direction="row" alignItems="center" spacing={2.5} {...(running && { role: 'status' })}>
          {icon}
          <Box sx={{ flex: 1, minWidth: 0 }}>
            <Typography component="h3" variant="h5" sx={{ lineHeight: 1.25, overflowWrap: 'anywhere' }}>{title}</Typography>
            <Typography variant="body2" sx={{ mt: 0.5, overflowWrap: 'anywhere' }}>
              {upgrade?.state === 'waiting'
                ? `Waiting for ${upgrade.active_sessions ? plural(upgrade.active_sessions, 'session') : 'active sessions'} to finish.`
                : <>Installed: {updates.installed}{link && <> · <Link href={link} target="_blank" rel="noopener noreferrer" color="inherit">{git ? 'View the commit' : 'View the release'}</Link></>}</>}
            </Typography>
            {updates.checked && !running && <Typography variant="body2">Last checked {new Date(updates.checked).toLocaleString()}</Typography>}
          </Box>
        </Stack>
        {failed && <Typography variant="body2" color="error" role="alert" sx={{ mt: 1.5 }}>{upgrade.error || 'Upgrade failed.'}</Typography>}
        {updates.failed && <Typography variant="body2" sx={{ mt: 1.5 }}>The latest check failed. Chaski will retry automatically.</Typography>}
        {(canUpgrade || canCheck || upgrade?.state === 'waiting') && (
          <Stack direction="row" flexWrap="wrap" gap={1} sx={{ mt: 2.5 }}>
            {upgrade?.state === 'waiting' && (
              <>
                <Button variant="contained" color="warning" disabled={busy} onClick={() => void run(setBusy, () => api.startUpgrade({ interrupt: true, version: upgrade.target }))}>Interrupt &amp; restart now</Button>
                <Button color="inherit" disabled={busy} onClick={() => void run(setBusy, () => api.cancelUpgrade())}>Cancel upgrade</Button>
              </>
            )}
            {canUpgrade && (
              <Button variant="contained" disabled={busy || checking} onClick={() => void run(setBusy, () => api.startUpgrade({ version: available }))}>Upgrade to {available}</Button>
            )}
            {canCheck && !running && (
              <Button variant={available ? 'text' : 'tonal'} color="inherit" disabled={checking || busy} onClick={() => void run(setChecking, () => api.checkUpdates())}>{checking ? 'Checking…' : 'Check for updates'}</Button>
            )}
          </Stack>
        )}
      </Box>
      {updates.notes && <ExpandRow title="Release notes" open={notes} onToggle={() => setNotes(!notes)}><Markdown text={updates.notes} /></ExpandRow>}
      {available && (updates.upgrade_command ? (
        <SettingRow title="Upgrade from a terminal"><CodeLine label="Copy upgrade command" text={updates.upgrade_command} /></SettingRow>
      ) : (
        <SettingRow title="Upgrade by hand" hint={git
          ? 'Pull the main image and recreate the Chaski service, or rebuild the binary from main and restart.'
          : 'Run install.sh with the same CHASKI_DIR to upgrade. Restart Chaski if you run it directly.'} />
      ))}
      <SettingRow title="Automatic patches" hint={available && updates.automatic && updates.patch ? `Next automatic patch is ${updates.patch}.` : undefined} control={<Value>{updates.automatic ? 'On' : 'Off'}</Value>} />
      <SettingRow title="Channel" hint={updates.pin && `Pinned to ${updates.pin}. Set CHASKI_VERSION=latest when running the installer to unpin.`} control={<Value>{git ? 'Git main' : 'Versioned releases'}</Value>} />
      {updates.outcome && <SettingRow title="Last upgrade" hint={updates.outcome} />}
    </SettingGroup>
  );
}
