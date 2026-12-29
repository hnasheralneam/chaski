import { useState } from 'react';
import { Button, IconButton, InputBase, Stack, Tooltip, Typography } from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import EditIcon from '@mui/icons-material/EditOutlined';
import type { QueuedMessage } from '../types';

interface Props {
  queue: QueuedMessage[];
  running: boolean;
  /** A message that is about to join the queue. */
  sending?: string;
  /** Sends messages that are on hold. */
  onSend: () => void;
  /** Stops the current run and immediately answers a queued message. */
  onInterrupt: (id: string) => Promise<unknown> | void;
  onEdit: (id: string, text: string) => void;
  onDelete: (id: string) => void;
}

export function QueueTray({ queue, running, sending, onSend, onInterrupt, onEdit, onDelete }: Props) {
  const [editing, setEditing] = useState<{ id: string; text: string } | null>(null);
  const [interrupting, setInterrupting] = useState<string | null>(null);
  if (queue.length === 0 && sending === undefined) return null;

  const commit = () => {
    const original = queue.find((q) => q.id === editing?.id);
    const text = editing?.text.trim();
    if (editing && original && text && text !== original.text) onEdit(editing.id, text);
    setEditing(null);
  };

  const interrupt = async (id: string) => {
    setInterrupting(id);
    try {
      await onInterrupt(id);
    } finally {
      setInterrupting((cur) => (cur === id ? null : cur));
    }
  };

  return (
    <Stack component="ul" aria-label="Queued messages" sx={{ m: 0, p: 0.5, listStyle: 'none' }}>
      {queue.map((q, i) => (
        <Stack component="li" key={q.id} direction="row" alignItems="center" spacing={0.5} sx={{ pl: 1.5, minHeight: 36 }}>
          <Typography variant="caption" color="text.secondary" sx={{ mr: 1, flexShrink: 0 }}>{!running ? 'On hold' : q.steer ? 'With the next tool call' : 'When finished'}</Typography>
          {editing?.id === q.id ? (
            <InputBase
              autoFocus
              fullWidth
              multiline
              maxRows={4}
              value={editing.text}
              onChange={(e) => setEditing({ id: q.id, text: e.target.value })}
              onBlur={commit}
              onKeyDown={(e) => {
                if (e.key === 'Escape') setEditing(null);
                if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); commit(); }
              }}
              inputProps={{ 'aria-label': 'Edit queued message' }}
              sx={{ fontSize: 14 }}
            />
          ) : (
            <Typography variant="body2" noWrap sx={{ flex: 1, minWidth: 0 }}>{q.text || q.attachments?.map((a) => a.name).join(', ')}</Typography>
          )}
          {running && (
            <Tooltip title="Stop the current run and answer this now">
              <span>
                <Button size="small" color="error" disabled={interrupting === q.id} onClick={() => void interrupt(q.id)} sx={{ flexShrink: 0 }}>
                  Interrupt
                </Button>
              </span>
            </Tooltip>
          )}
          {!running && i === 0 && <Button size="small" onClick={onSend} sx={{ flexShrink: 0 }}>{queue.length > 1 ? 'Send all' : 'Send now'}</Button>}
          <IconButton size="small" aria-label="Edit queued message" onClick={() => setEditing({ id: q.id, text: q.text })}><EditIcon sx={{ fontSize: 16 }} /></IconButton>
          <IconButton size="small" aria-label="Remove queued message" onClick={() => onDelete(q.id)}><CloseIcon sx={{ fontSize: 16 }} /></IconButton>
        </Stack>
      ))}
      {sending !== undefined && (
        <Stack component="li" direction="row" alignItems="center" spacing={0.5} sx={{ pl: 1.5, minHeight: 36, opacity: 0.7 }}>
          <Typography variant="caption" color="text.secondary" sx={{ mr: 1, flexShrink: 0 }}>Sending</Typography>
          <Typography variant="body2" noWrap sx={{ flex: 1, minWidth: 0 }}>{sending || 'Attached files'}</Typography>
        </Stack>
      )}
    </Stack>
  );
}
