import { useEffect, useState, type ReactNode } from 'react';
import { Box, Button, IconButton, InputAdornment, Link, Stack, TextField, Tooltip, Typography } from '@mui/material';
import CheckIcon from '@mui/icons-material/Check';
import EditIcon from '@mui/icons-material/EditOutlined';
import ErrorIcon from '@mui/icons-material/PriorityHigh';
import LinkOffIcon from '@mui/icons-material/LinkOffOutlined';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import VisibilityIcon from '@mui/icons-material/VisibilityOutlined';
import VisibilityOffIcon from '@mui/icons-material/VisibilityOffOutlined';
import { api } from '../api';
import type { DiscordStatus } from '../lib/settings';
import { mono } from '../theme/m3';
import { ConfirmDialog } from './ConfirmDialog';
import { ExpandRow, SettingGroup, SettingRow } from './SettingRows';
import { Loader, ShapeIcon } from './Shapes';

const Steps = ({ children }: { children: ReactNode }) => (
  <Typography component="ol" variant="body2" color="text.secondary" sx={{ m: 0, pl: 2.5, '& li': { pl: 0.5 }, '& li + li': { mt: 1 }, '& strong': { color: 'text.primary', fontWeight: 600 } }}>{children}</Typography>
);

interface Props {
  onError: (e: unknown) => void;
  onChanged?: () => void;
}

export function DiscordSetting({ onError, onChanged }: Props) {
  const [status, setStatus] = useState<DiscordStatus | null>(null);
  const [editing, setEditing] = useState(false);
  const [activeStep, setActiveStep] = useState(0);
  const [botToken, setBotToken] = useState('');
  const [channelId, setChannelId] = useState('');
  const [showToken, setShowToken] = useState(false);
  const [saving, setSaving] = useState(false);
  const [confirmRemove, setConfirmRemove] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    let current = true;
    api.getDiscord().then((st) => {
      if (!current) return;
      setStatus(st);
      setChannelId(st.channel_id || '');
      if (!st.enabled) {
        setEditing(true);
      }
    }).catch(onError);
    return () => { current = false; };
  }, [onError]);

  if (!status) {
    return <Loader label="Loading Discord status" />;
  }

  const save = async () => {
    setSaving(true);
    setError('');
    try {
      const next = await api.saveDiscord({
        bot_token: botToken.trim() || undefined,
        channel_id: channelId.trim(),
      });
      setStatus(next);
      setBotToken('');
      setShowToken(false);
      setEditing(false);
      onChanged?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not connect Discord bot');
    } finally {
      setSaving(false);
    }
  };

  const disconnect = async () => {
    setConfirmRemove(false);
    setSaving(true);
    setError('');
    try {
      const next = await api.removeDiscord();
      setStatus(next);
      setBotToken('');
      setChannelId('');
      setEditing(true);
      setActiveStep(0);
      onChanged?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not disconnect Discord');
    } finally {
      setSaving(false);
    }
  };

  const canSubmit = Boolean(channelId.trim() && (botToken.trim() || status.token_set));

  if (status.enabled && !editing) {
    return (
      <>
        <SettingGroup>
          <SettingRow
            wide leading={<ShapeIcon size={56} tone={status.connected ? 'secondary' : status.error ? 'error' : 'neutral'}>{status.connected ? <CheckIcon /> : status.error ? <ErrorIcon /> : <LinkOffIcon />}</ShapeIcon>}
            title={status.connected ? (status.bot_username ? `Connected as @${status.bot_username}` : 'Connected') : status.error ? 'Connection error' : 'Configured'}
            hint={<>Channel <Box component="span" sx={{ fontFamily: mono }}>{status.channel_id}</Box></>}
            control={(
              <Stack direction="row" spacing={1}>
                <Button variant="tonal" startIcon={<EditIcon />} disabled={saving} onClick={() => { setEditing(true); setActiveStep(2); setError(''); }}>Edit</Button>
                <Button color="error" disabled={saving} onClick={() => setConfirmRemove(true)}>Disconnect</Button>
              </Stack>
            )}
          >
            {status.error || error ? <Typography role="alert" variant="body2" color="error">{error || status.error}</Typography> : null}
          </SettingRow>
          <SettingRow
            title="Start a session" hint={<>Send a message in that channel to start a new thread-backed Chaski session. Slash commands like <code>/mode</code>, <code>/btw</code>, <code>/goal</code>, <code>/stop</code>, and <code>/compact</code> are registered automatically.</>}
          />
        </SettingGroup>
        <ConfirmDialog
          open={confirmRemove}
          title="Disconnect Discord?"
          body="This stops the Discord bridge and removes the saved bot token and channel ID from config.yaml. Existing session transcripts stay in Chaski."
          confirmLabel="Disconnect"
          onConfirm={() => void disconnect()}
          onClose={() => setConfirmRemove(false)}
        />
      </>
    );
  }

  const step = (index: number, title: string, done: boolean, children: ReactNode) => (
    <ExpandRow
      title={title} open={activeStep === index} onToggle={() => setActiveStep(activeStep === index ? -1 : index)}
      leading={<ShapeIcon size={40} tone={activeStep === index ? 'accent' : done ? 'secondary' : 'neutral'}>{done && activeStep !== index ? <CheckIcon /> : index + 1}</ShapeIcon>}
    >
      <Box sx={{ pl: { sm: 6.5 } }}>{children}</Box>
    </ExpandRow>
  );
  const buttons = (index: number, back?: number) => (
    <Stack direction="row" spacing={1} sx={{ mt: 2 }}>
      <Button variant="contained" onClick={() => setActiveStep(index + 1)}>Next</Button>
      {back !== undefined && <Button onClick={() => setActiveStep(back)}>Back</Button>}
    </Stack>
  );

  return (
    <SettingGroup>
      {step(0, 'Create a Discord bot', activeStep > 0 || status.token_set, (
        <>
          <Steps>
            <li>
              Open the <Link href="https://discord.com/developers/applications" target="_blank" rel="noreferrer">Discord Developer Portal <OpenInNewIcon sx={{ fontSize: 13, verticalAlign: 'text-bottom' }} /></Link> and create a <strong>New Application</strong>.
            </li>
            <li>Open the <strong>Bot</strong> tab, turn on <strong>Message Content Intent</strong>, and click <strong>Reset Token</strong> to copy your bot token.</li>
          </Steps>
          {buttons(0)}
        </>
      ))}
      {step(1, 'Invite the bot to your server', activeStep > 1 || status.enabled, (
        <>
          <Steps>
            <li>In your app’s <strong>OAuth2 → URL Generator</strong>, check scopes <strong>bot</strong> and <strong>applications.commands</strong>.</li>
            <li>Under <strong>Bot Permissions</strong>, check: <strong>Send Messages</strong>, <strong>Send Messages in Threads</strong>, <strong>Create Public Threads</strong>, <strong>Manage Threads</strong>, <strong>Read Message History</strong>, and <strong>Add Reactions</strong>.</li>
            <li>Open the generated URL and add the bot to your Discord server.</li>
          </Steps>
          {buttons(1, 0)}
        </>
      ))}
      {step(2, 'Connect token and channel', false, (
        <Stack spacing={1.5}>
          <TextField
            fullWidth variant="filled" size="small" type={showToken ? 'text' : 'password'} label={status.token_set ? 'Bot token (leave blank to keep saved)' : 'Bot token'}
            value={botToken} disabled={saving} autoComplete="off" onChange={(e) => { setBotToken(e.target.value); setError(''); }}
            slotProps={{
              input: {
                endAdornment: (
                  <InputAdornment position="end">
                    <Tooltip title={showToken ? 'Hide token' : 'Show token'}>
                      <IconButton size="small" aria-label={showToken ? 'Hide token' : 'Show token'} onClick={() => setShowToken((v) => !v)}>
                        {showToken ? <VisibilityOffIcon fontSize="small" /> : <VisibilityIcon fontSize="small" />}
                      </IconButton>
                    </Tooltip>
                  </InputAdornment>
                ),
              },
            }}
          />
          <TextField
            fullWidth variant="filled" size="small" label="Channel ID" placeholder="123456789012345678" value={channelId} disabled={saving}
            onChange={(e) => { setChannelId(e.target.value); setError(''); }}
            helperText="In Discord, enable Developer Mode (User Settings → Advanced), right-click the channel, and click Copy Channel ID."
          />
          {error && <Typography role="alert" variant="body2" color="error">{error}</Typography>}
          <Stack direction="row" flexWrap="wrap" gap={1}>
            <Button variant="contained" disabled={!canSubmit || saving} onClick={() => void save()}>{saving ? 'Connecting…' : status.enabled ? 'Save & reconnect' : 'Connect Discord'}</Button>
            <Button disabled={saving} onClick={() => setActiveStep(1)}>Back</Button>
            {status.enabled && <Button color="inherit" disabled={saving} onClick={() => { setEditing(false); setBotToken(''); setChannelId(status.channel_id); setError(''); }}>Cancel</Button>}
          </Stack>
        </Stack>
      ))}
    </SettingGroup>
  );
}
