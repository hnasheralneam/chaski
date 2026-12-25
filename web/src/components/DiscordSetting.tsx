import { useEffect, useState } from 'react';
import {
  Alert,
  Box,
  Button,
  Chip,
  IconButton,
  InputAdornment,
  Link,
  Stack,
  Step,
  StepContent,
  StepLabel,
  Stepper,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material';
import VisibilityIcon from '@mui/icons-material/VisibilityOutlined';
import VisibilityOffIcon from '@mui/icons-material/VisibilityOffOutlined';
import EditIcon from '@mui/icons-material/EditOutlined';
import LinkOffIcon from '@mui/icons-material/LinkOffOutlined';
import CheckCircleIcon from '@mui/icons-material/CheckCircleOutline';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import { api } from '../api';
import type { DiscordStatus } from '../lib/settings';
import { m3Tokens, mono } from '../theme/m3';
import { ConfirmDialog } from './ConfirmDialog';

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
  const [savedNote, setSavedNote] = useState('');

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
    return <Typography variant="body2" color="text.secondary">Loading Discord status…</Typography>;
  }

  const save = async () => {
    setSaving(true);
    setError('');
    setSavedNote('');
    try {
      const next = await api.saveDiscord({
        bot_token: botToken.trim() || undefined,
        channel_id: channelId.trim(),
      });
      setStatus(next);
      setBotToken('');
      setShowToken(false);
      setEditing(false);
      setSavedNote(next.bot_username ? `Connected as @${next.bot_username}.` : 'Discord bridge connected.');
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
    setSavedNote('');
    try {
      const next = await api.removeDiscord();
      setStatus(next);
      setBotToken('');
      setChannelId('');
      setEditing(true);
      setActiveStep(0);
      setSavedNote('Discord disconnected.');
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
      <Stack spacing={1.5}>
        <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5} alignItems={{ sm: 'center' }} justifyContent="space-between">
          <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
            <Chip
              size="small"
              icon={status.connected ? <CheckCircleIcon fontSize="small" /> : undefined}
              color={status.connected ? 'success' : status.error ? 'error' : 'default'}
              label={status.connected ? (status.bot_username ? `Connected (@${status.bot_username})` : 'Connected') : status.error ? 'Connection error' : 'Configured'}
            />
            <Typography variant="body2" color="text.secondary">
              Channel <Box component="span" sx={{ fontFamily: mono, color: 'text.primary' }}>{status.channel_id}</Box>
            </Typography>
          </Stack>
          <Stack direction="row" spacing={1} sx={{ flexShrink: 0 }}>
            <Button
              size="small"
              variant="outlined"
              startIcon={<EditIcon fontSize="small" />}
              disabled={saving}
              onClick={() => { setEditing(true); setActiveStep(2); setError(''); setSavedNote(''); }}
            >
              Edit
            </Button>
            <Button
              size="small"
              variant="outlined"
              color="error"
              startIcon={<LinkOffIcon fontSize="small" />}
              disabled={saving}
              onClick={() => setConfirmRemove(true)}
            >
              Disconnect
            </Button>
          </Stack>
        </Stack>
        {status.error && <Alert severity="error" variant="outlined">{status.error}</Alert>}
        {savedNote && <Typography variant="caption" color="success.main">{savedNote}</Typography>}
        <Typography variant="caption" color="text.secondary">
          Send a message in that channel to start a new thread-backed Chaski session. Slash commands like <code>/mode</code>, <code>/btw</code>, <code>/goal</code>, <code>/stop</code>, and <code>/compact</code> are registered automatically.
        </Typography>
        <ConfirmDialog
          open={confirmRemove}
          title="Disconnect Discord?"
          body="This stops the Discord bridge and removes the saved bot token and channel ID from config.yaml. Existing session transcripts stay in Chaski."
          confirmLabel="Disconnect"
          onConfirm={() => void disconnect()}
          onClose={() => setConfirmRemove(false)}
        />
      </Stack>
    );
  }

  return (
    <Stack spacing={2}>
      <Stepper activeStep={activeStep} orientation="vertical" sx={{ '& .MuiStepContent-root': { borderColor: m3Tokens.outlineVariant } }}>
        <Step completed={activeStep > 0 || status.token_set}>
          <StepLabel
            onClick={() => setActiveStep(0)}
            sx={{ cursor: 'pointer' }}
          >
            Create a Discord bot
          </StepLabel>
          <StepContent>
            <Stack spacing={1.25} sx={{ pt: 0.5, pb: 1 }}>
              <Typography variant="body2" color="text.secondary">
                1. Open the{' '}
                <Link href="https://discord.com/developers/applications" target="_blank" rel="noreferrer" underline="hover">
                  Discord Developer Portal <OpenInNewIcon sx={{ fontSize: 13, verticalAlign: 'text-bottom' }} />
                </Link>{' '}
                and create a <strong>New Application</strong>.
              </Typography>
              <Typography variant="body2" color="text.secondary">
                2. Open the <strong>Bot</strong> tab, turn on <strong>Message Content Intent</strong>, and click <strong>Reset Token</strong> to copy your bot token.
              </Typography>
              <Box>
                <Button size="small" variant="contained" onClick={() => setActiveStep(1)}>Next</Button>
              </Box>
            </Stack>
          </StepContent>
        </Step>

        <Step completed={activeStep > 1 || status.enabled}>
          <StepLabel
            onClick={() => setActiveStep(1)}
            sx={{ cursor: 'pointer' }}
          >
            Invite the bot to your server
          </StepLabel>
          <StepContent>
            <Stack spacing={1.25} sx={{ pt: 0.5, pb: 1 }}>
              <Typography variant="body2" color="text.secondary">
                1. In your app’s <strong>OAuth2 → URL Generator</strong>, check scopes <strong>bot</strong> and <strong>applications.commands</strong>.
              </Typography>
              <Typography variant="body2" color="text.secondary">
                2. Under <strong>Bot Permissions</strong>, check: <strong>Send Messages</strong>, <strong>Send Messages in Threads</strong>, <strong>Create Public Threads</strong>, <strong>Manage Threads</strong>, <strong>Read Message History</strong>, and <strong>Add Reactions</strong>.
              </Typography>
              <Typography variant="body2" color="text.secondary">
                3. Open the generated URL and add the bot to your Discord server.
              </Typography>
              <Stack direction="row" spacing={1}>
                <Button size="small" variant="contained" onClick={() => setActiveStep(2)}>Next</Button>
                <Button size="small" onClick={() => setActiveStep(0)}>Back</Button>
              </Stack>
            </Stack>
          </StepContent>
        </Step>

        <Step completed={status.enabled && !editing}>
          <StepLabel
            onClick={() => setActiveStep(2)}
            sx={{ cursor: 'pointer' }}
          >
            Connect token and channel
          </StepLabel>
          <StepContent>
            <Stack spacing={1.5} sx={{ pt: 0.5, pb: 1 }}>
              <TextField
                fullWidth
                size="small"
                type={showToken ? 'text' : 'password'}
                label={status.token_set ? 'Bot token (leave blank to keep saved)' : 'Bot token'}
                value={botToken}
                disabled={saving}
                autoComplete="off"
                onChange={(e) => { setBotToken(e.target.value); setError(''); }}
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
                fullWidth
                size="small"
                label="Channel ID"
                placeholder="123456789012345678"
                value={channelId}
                disabled={saving}
                onChange={(e) => { setChannelId(e.target.value); setError(''); }}
                helperText="In Discord, enable Developer Mode (User Settings → Advanced), right-click the channel, and click Copy Channel ID."
              />
              {error && <Alert severity="error" variant="outlined">{error}</Alert>}
              <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                <Button size="small" variant="contained" disabled={!canSubmit || saving} onClick={() => void save()}>
                  {saving ? 'Connecting…' : status.enabled ? 'Save & reconnect' : 'Connect Discord'}
                </Button>
                <Button size="small" disabled={saving} onClick={() => setActiveStep(1)}>Back</Button>
                {status.enabled && (
                  <Button size="small" color="inherit" disabled={saving} onClick={() => { setEditing(false); setBotToken(''); setChannelId(status.channel_id); setError(''); }}>
                    Cancel
                  </Button>
                )}
              </Stack>
            </Stack>
          </StepContent>
        </Step>
      </Stepper>
      {savedNote && <Typography variant="caption" color="text.secondary">{savedNote}</Typography>}
    </Stack>
  );
}
