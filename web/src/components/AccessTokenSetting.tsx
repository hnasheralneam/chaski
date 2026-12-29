import { useState } from 'react';
import { Box, Button, IconButton, InputAdornment, Stack, TextField, Tooltip } from '@mui/material';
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
  /** Outlined field for onboarding, where the other fields are too. */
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
      {authRequired && (
        <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} alignItems={{ xs: 'stretch', sm: 'center' }}>
          <Stack
            direction="row"
            alignItems="center"
            spacing={0.5}
            sx={{
              flex: 1,
              minWidth: 0,
              pl: 1.5,
              pr: 1,
              py: 0.75,
              minHeight: 48,
              borderRadius: '14px',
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
            startIcon={showCurrent ? <VisibilityOffIcon fontSize="small" /> : <VisibilityIcon fontSize="small" />}
            disabled={loadingCurrent || saving}
            onClick={() => void toggleCurrent()}
            sx={{ alignSelf: { xs: 'flex-start', sm: 'center' }, whiteSpace: 'nowrap', flexShrink: 0 }}
          >
            {showCurrent ? 'Hide token' : 'View token'}
          </Button>
        </Stack>
      )}
      <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} alignItems={{ sm: 'flex-start' }}>
        <TextField
          fullWidth
          variant={compact ? 'outlined' : 'filled'}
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
        <Stack direction="row" spacing={1} sx={{ flexShrink: 0, minHeight: compact ? 40 : 48, alignItems: 'center' }}>
          <Button variant="contained" disabled={!token || saving} onClick={() => save(token)} sx={{ whiteSpace: 'nowrap' }}>
            {authRequired ? 'Update token' : 'Set token'}
          </Button>
          {authRequired && (
            <Button color="error" disabled={saving} onClick={() => setConfirmRemove(true)}>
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
