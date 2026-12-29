import { useEffect, useRef, useState } from 'react';
import { Button, IconButton, InputAdornment, Paper, Stack, TextField, Typography } from '@mui/material';
import KeyIcon from '@mui/icons-material/KeyOutlined';
import VisibilityIcon from '@mui/icons-material/VisibilityOutlined';
import VisibilityOffIcon from '@mui/icons-material/VisibilityOffOutlined';
import { m3Tokens, riseIn, tint } from '../theme/m3';
import type { Approval } from '../types';

interface Props {
  approval: Approval;
  /** How many more requests wait behind this one. */
  more: number;
  /** The subagent that asks, when it is not the session itself. */
  asker?: string;
  onSave: (values: Record<string, string>) => Promise<boolean>;
  onDecline: () => Promise<boolean>;
}

/** Shorter values are not redacted from command output, since they would match ordinary text. */
const MIN_REDACTED = 8;

/** Takes the composer's place while the agent waits for a credential. What is entered goes to storage, not to the agent. */
export function CredentialCard({ approval, more, asker, onSave, onDecline }: Props) {
  const { name, fields, exists } = approval.credential!;
  const [values, setValues] = useState<Record<string, string>>({});
  const [shown, setShown] = useState<Record<string, boolean>>({});
  const [busy, setBusy] = useState(false);
  const card = useRef<HTMLFormElement>(null);
  const complete = fields.every((f) => values[f.name]?.trim());

  useEffect(() => {
    const el = document.activeElement;
    if (!(el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement)) card.current?.focus();
  }, []);

  const run = async (action: () => Promise<boolean>) => {
    if (busy) return;
    setBusy(true);
    if (!(await action())) setBusy(false);
  };

  return (
    <Paper
      ref={card}
      component="form"
      autoComplete="off"
      tabIndex={-1}
      aria-label="Credential needed"
      onSubmit={(e) => {
        e.preventDefault();
        if (complete) run(() => onSave(values));
      }}
      onKeyDown={(e) => {
        if (e.key === 'Escape' && !e.nativeEvent.isComposing && !(e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement || e.target instanceof HTMLSelectElement)) run(onDecline);
      }}
      sx={{ ...riseIn, mb: 1, overflow: 'hidden', borderRadius: '28px', bgcolor: m3Tokens.surfaceContainer, border: `2px solid ${m3Tokens.accent}`, '&:focus': { outline: `3px solid ${tint(m3Tokens.accent, 40)}` } }}
    >
      <Stack role="alert" direction="row" alignItems="center" spacing={1} sx={{ px: 2.25, height: 40, bgcolor: m3Tokens.accent, color: m3Tokens.onAccent }}>
        <KeyIcon sx={{ fontSize: 18 }} />
        <Typography variant="body2" fontWeight={600} sx={{ flex: 1 }}>
          {asker ? `Subagent “${asker}” needs a credential` : 'Chaski needs a credential'}
        </Typography>
        {more > 0 && <Typography variant="caption">{more} more after this</Typography>}
      </Stack>
      <Stack spacing={1.5} sx={{ px: 2.25, pt: 1.75, pb: 1.25, maxHeight: 400, overflowY: 'auto' }}>
        <div>
          <Typography variant="subtitle1" fontWeight={600} sx={{ overflowWrap: 'anywhere' }}>{name}</Typography>
          <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>{approval.reason}</Typography>
          <Typography variant="caption" color="text.secondary">
            {exists && 'Changes the saved credential. '}
            Saved on the server and not shown to the model. Commands that use it ask you first, unless the session has full access.
          </Typography>
        </div>
        {fields.map((f) => {
          const value = values[f.name] ?? '';
          const short = f.secret && value.trim().length > 0 && value.trim().length < MIN_REDACTED;
          return (
            <TextField
              key={f.name}
              fullWidth
              size="small"
              label={f.label || f.name}
              type={f.secret && !shown[f.name] ? 'password' : 'text'}
              value={value}
              disabled={busy}
              onChange={(e) => setValues((prev) => ({ ...prev, [f.name]: e.target.value }))}
              helperText={short ? `Under ${MIN_REDACTED} characters, so it cannot be hidden if a command prints it.` : f.label ? f.name : undefined}
              slotProps={{
                htmlInput: { autoComplete: f.secret ? 'new-password' : 'off', spellCheck: false, autoCapitalize: 'none' },
                input: f.secret ? {
                  endAdornment: (
                    <InputAdornment position="end">
                      <IconButton size="small" aria-label={shown[f.name] ? 'Hide value' : 'Show value'} onClick={() => setShown((prev) => ({ ...prev, [f.name]: !prev[f.name] }))}>
                        {shown[f.name] ? <VisibilityOffIcon fontSize="small" /> : <VisibilityIcon fontSize="small" />}
                      </IconButton>
                    </InputAdornment>
                  ),
                } : undefined,
              }}
            />
          );
        })}
      </Stack>
      <Stack direction="row" justifyContent="flex-end" gap={1} sx={{ px: 1.75, pt: 0.5, pb: 1.5 }}>
        <Button variant="outlined" color="inherit" disabled={busy} onClick={() => run(onDecline)}>Decline</Button>
        <Button type="submit" variant="contained" disabled={busy || !complete}>Save credential</Button>
      </Stack>
    </Paper>
  );
}
