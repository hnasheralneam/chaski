import { useState } from 'react';
import { Box, Button, IconButton, InputAdornment, Stack, TextField, Tooltip, Typography } from '@mui/material';
import VisibilityIcon from '@mui/icons-material/VisibilityOutlined';
import VisibilityOffIcon from '@mui/icons-material/VisibilityOffOutlined';
import CasinoIcon from '@mui/icons-material/CasinoOutlined';
import { api } from '../api';
import type { SettingsResponse } from '../lib/settings';
import { m3Tokens, mono } from '../theme/m3';
import { ConfirmDialog } from './ConfirmDialog';
import { CopyButton } from './CopyButton';

interface Props {
  authRequired: boolean;
  onChange: (response: SettingsResponse) => void;
  onError?: (e: unknown) => void;
  /** Compact layout for onboarding. */
  compact?: boolean;
}

function generateToken(): string {
  const bytes = new Uint8Array(24);
  crypto.getRandomValues(bytes);
  return btoa(String.fromCharCode(...bytes)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

export function AccessTokenSetting({ authRequired, onChange, onError, compact }: Props) {
  const [token, setToken] = useState('');
  const [show, setShow] = useState(false);
  const [currentToken, setCurrentToken] = useState<string | null>(null);
  const [showCurrent, setShowCurrent] = useState(false);
  const [loadingCurrent, setLoadingCurrent] = useState(false);
  const [saving, setSaving] = useState(false);
  const [confirmRemove, setConfirmRemove] = useState(false);
  const [error, setError] = useState('');
  const [savedNote, setSavedNote] = useState('');

  const toggleCurrent = async () => {
    if (showCurrent) {
      setShowCurrent(false);
      return;
    }
    if (currentToken !== null) {
      setShowCurrent(true);
      return;
    }
    setLoadingCurrent(true);
    setError('');
    try {
      const res = await api.getAuthToken();
      setCurrentToken(res.token);
      setShowCurrent(true);
    } catch (e) {
      const msg = e instanceof Error ? e.message : 'Could not load access token';
      setError(msg);
      onError?.(e);
    } finally {
      setLoadingCurrent(false);
    }
  };

  const save = async (next: string) => {
    setSaving(true);
    setError('');
    setSavedNote('');
    try {
      const res = await api.setAuthToken(next);
      setToken('');
      setShow(false);
      setCurrentToken(null);
      setShowCurrent(false);
      setSavedNote(next ? 'Access token saved. Keep it somewhere safe.' : 'Access token removed.');
      onChange(res);
    } catch (e) {
      const msg = e instanceof Error ? e.message : 'Could not update access token';
      setError(msg);
      onError?.(e);
    } finally {
      setSaving(false);
    }
  };

  const generate = () => {
    setToken(generateToken());
    setShow(true);
    setError('');
    setSavedNote('');
  };

  return (
    <Stack spacing={1.25}>
      {!compact && (
        <Typography variant="body2" color="text.secondary">
          {authRequired
            ? 'An access token is required to open Chaski. Changing it signs out other browsers and keeps this one signed in.'
            : 'No access token is set — anyone who can reach this address has access. Set one to protect your sessions and API.'}
        </Typography>
      )}
      {authRequired && (
        <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} alignItems={{ xs: 'stretch', sm: 'center' }}>
          <Stack
            direction="row"
            alignItems="center"
            spacing={0.5}
            sx={{
              flex: 1,
              minWidth: 0,
              px: 1.5,
              py: 0.75,
              minHeight: 36,
              borderRadius: 2,
              bgcolor: m3Tokens.surfaceContainerHigh,
            }}
          >
            <Box
              component="span"
              sx={{
                flex: 1,
                minWidth: 0,
                fontFamily: mono,
                fontSize: 13,
                color: showCurrent && currentToken ? 'text.primary' : 'text.secondary',
                overflowWrap: 'anywhere',
                userSelect: showCurrent && currentToken ? 'all' : 'none',
              }}
            >
              {showCurrent && currentToken ? currentToken : '••••••••••••••••'}
            </Box>
            {showCurrent && currentToken && <CopyButton text={() => currentToken} label="Copy current access token" />}
          </Stack>
          <Button
            variant="outlined"
            size="small"
            startIcon={showCurrent ? <VisibilityOffIcon fontSize="small" /> : <VisibilityIcon fontSize="small" />}
            disabled={loadingCurrent || saving}
            onClick={() => void toggleCurrent()}
            sx={{ height: 36, whiteSpace: 'nowrap', flexShrink: 0 }}
          >
            {showCurrent ? 'Hide token' : 'View token'}
          </Button>
        </Stack>
      )}
      <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} alignItems={{ sm: 'flex-start' }}>
        <TextField
          fullWidth
          size="small"
          type={show ? 'text' : 'password'}
          label={authRequired ? 'New access token' : 'Access token'}
          value={token}
          disabled={saving}
          onChange={(e) => { setToken(e.target.value); setError(''); setSavedNote(''); }}
          onKeyDown={(e) => e.key === 'Enter' && token && save(token)}
          error={Boolean(error)}
          helperText={error || savedNote || undefined}
          slotProps={{
            input: {
              endAdornment: (
                <InputAdornment position="end">
                  {token && <CopyButton text={() => token} label="Copy access token" />}
                  <Tooltip title={show ? 'Hide token' : 'Show token'}>
                    <IconButton size="small" aria-label={show ? 'Hide token' : 'Show token'} onClick={() => setShow((v) => !v)}>
                      {show ? <VisibilityOffIcon fontSize="small" /> : <VisibilityIcon fontSize="small" />}
                    </IconButton>
                  </Tooltip>
                  <Tooltip title="Generate a strong token">
                    <IconButton size="small" aria-label="Generate a strong token" onClick={generate} disabled={saving}>
                      <CasinoIcon fontSize="small" />
                    </IconButton>
                  </Tooltip>
                </InputAdornment>
              ),
            },
          }}
        />
        <Stack direction="row" spacing={1} sx={{ flexShrink: 0, pt: { sm: 0.25 } }}>
          <Button variant="contained" size="small" disabled={!token || saving} onClick={() => save(token)} sx={{ height: 36, whiteSpace: 'nowrap' }}>
            {authRequired ? 'Update token' : 'Set token'}
          </Button>
          {authRequired && (
            <Button variant="outlined" color="error" size="small" disabled={saving} onClick={() => setConfirmRemove(true)} sx={{ height: 36, whiteSpace: 'nowrap' }}>
              Remove
            </Button>
          )}
        </Stack>
      </Stack>
      <ConfirmDialog
        open={confirmRemove}
        title="Remove the access token?"
        body="Anyone who can reach this address will be able to use Chaski without signing in."
        confirmLabel="Remove token"
        onConfirm={() => { setConfirmRemove(false); void save(''); }}
        onClose={() => setConfirmRemove(false)}
      />
    </Stack>
  );
}
