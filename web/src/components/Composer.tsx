import { useState } from 'react';
import { Box, Button, IconButton, InputBase, MenuItem, Paper, Select, Stack, Tooltip } from '@mui/material';
import SendIcon from '@mui/icons-material/ArrowUpward';
import StopIcon from '@mui/icons-material/Stop';
import { m3Tokens } from '../theme/m3';
import type { QueuedMessage } from '../types';
import { QueueTray } from './QueueTray';

export type SendMode = 'queue' | 'interrupt';

interface Props {
  busy: boolean;
  queue: QueuedMessage[];
  models: string[];
  model: string;
  onSelectModel: (alias: string) => void;
  onSend: (text: string, mode: SendMode) => Promise<boolean>;
  onStop: () => void;
  onEditQueue: (id: string, text: string) => void;
  onDeleteQueue: (id: string) => void;
}

export function Composer({ busy, queue, models, model, onSelectModel, onSend, onStop, onEditQueue, onDeleteQueue }: Props) {
  const [text, setText] = useState('');
  const [sending, setSending] = useState(false);
  const canSend = Boolean(text.trim()) && !sending;

  const submit = async (mode: SendMode) => {
    if (!canSend) return;
    setSending(true);
    // The draft stays in the box when sending fails.
    if (await onSend(text.trim(), mode)) setText('');
    setSending(false);
  };

  return (
    <Box sx={{ width: '100%', maxWidth: 848, mx: 'auto', px: { xs: 1.5, md: 3 }, pb: { xs: 1.5, md: 2.5 }, flexShrink: 0 }}>
      <QueueTray queue={queue} onEdit={onEditQueue} onDelete={onDeleteQueue} />
      <Paper sx={{ px: 1.25, pt: 1, pb: 1, borderRadius: 6, bgcolor: m3Tokens.surfaceContainerHigh, border: '1px solid transparent', '&:focus-within': { borderColor: m3Tokens.outline } }}>
        <InputBase
          autoFocus={window.matchMedia('(hover: hover)').matches}
          fullWidth
          multiline
          maxRows={10}
          placeholder={busy ? 'Queue a follow-up' : 'Message Chaski'}
          value={text}
          onChange={(e) => setText(e.target.value)}
          inputProps={{ 'aria-label': 'Message' }}
          onKeyDown={(e) => {
            if (e.key !== 'Enter' || e.nativeEvent.isComposing) return;
            if (e.shiftKey && e.altKey) {
              e.preventDefault();
              submit(busy ? 'interrupt' : 'queue');
            } else if (!e.shiftKey) {
              e.preventDefault();
              submit('queue');
            }
          }}
          sx={{ px: 1, py: 0.5, fontSize: { xs: 16, md: 15 } }}
        />
        <Stack direction="row" alignItems="center" spacing={1} sx={{ mt: 0.5 }}>
          <Select
            size="small"
            variant="standard"
            disableUnderline
            value={models.includes(model) ? model : ''}
            onChange={(e) => onSelectModel(e.target.value)}
            inputProps={{ 'aria-label': 'Model' }}
            sx={{ pl: 1, fontSize: 13, color: 'text.secondary', '& .MuiSelect-select': { py: 0.5, borderRadius: 2 } }}
          >
            {models.map((m) => <MenuItem key={m} value={m}>{m}</MenuItem>)}
          </Select>
          <Box sx={{ flex: 1 }} />
          {busy && canSend && (
            <Tooltip title="Stop the current run and send this now (Shift+Alt+Enter)">
              <Button size="small" color="error" onClick={() => submit('interrupt')}>Interrupt</Button>
            </Tooltip>
          )}
          {busy && (
            <Tooltip title="Stop">
              <IconButton aria-label="Stop" onClick={onStop} sx={{ width: 36, height: 36, bgcolor: m3Tokens.surfaceContainerHighest }}><StopIcon fontSize="small" /></IconButton>
            </Tooltip>
          )}
          {(!busy || canSend) && (
            <Tooltip title={busy ? 'Queue (Enter)' : 'Send (Enter)'}>
              <span>
                <IconButton
                  aria-label={busy ? 'Queue message' : 'Send message'}
                  disabled={!canSend}
                  onClick={() => submit('queue')}
                  sx={{ width: 36, height: 36, bgcolor: 'primary.main', color: 'primary.contrastText', '&:hover': { bgcolor: m3Tokens.onPrimaryContainer }, '&.Mui-disabled': { bgcolor: m3Tokens.surfaceContainerHighest, color: m3Tokens.outline } }}
                >
                  <SendIcon fontSize="small" />
                </IconButton>
              </span>
            </Tooltip>
          )}
        </Stack>
      </Paper>
    </Box>
  );
}
