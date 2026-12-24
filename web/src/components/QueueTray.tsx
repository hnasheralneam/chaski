import { useState } from 'react';
import { IconButton, InputBase, Stack, Typography } from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import EditIcon from '@mui/icons-material/EditOutlined';
import { m3Tokens } from '../theme/m3';
import type { QueuedMessage } from '../types';

interface Props {
  queue: QueuedMessage[];
  onEdit: (id: string, text: string) => void;
  onDelete: (id: string) => void;
}

export function QueueTray({ queue, onEdit, onDelete }: Props) {
  const [editing, setEditing] = useState<{ id: string; text: string } | null>(null);
  if (queue.length === 0) return null;

  const commit = () => {
    const original = queue.find((q) => q.id === editing?.id);
    const text = editing?.text.trim();
    if (editing && original && text && text !== original.text) onEdit(editing.id, text);
    setEditing(null);
  };

  return (
    <Stack component="ul" aria-label="Queued messages" sx={{ m: 0, mx: 2, p: 0.75, listStyle: 'none', borderRadius: '16px 16px 0 0', bgcolor: m3Tokens.surfaceContainer }}>
      {queue.map((q) => (
        <Stack component="li" key={q.id} direction="row" alignItems="center" spacing={0.5} sx={{ pl: 1.25, minHeight: 34 }}>
          <Typography variant="caption" color="text.secondary" sx={{ mr: 1 }}>Queued</Typography>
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
                if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); commit(); }
              }}
              inputProps={{ 'aria-label': 'Edit queued message' }}
              sx={{ fontSize: 14 }}
            />
          ) : (
            <Typography variant="body2" noWrap sx={{ flex: 1, minWidth: 0 }}>{q.text}</Typography>
          )}
          <IconButton size="small" aria-label="Edit queued message" onClick={() => setEditing({ id: q.id, text: q.text })}><EditIcon sx={{ fontSize: 16 }} /></IconButton>
          <IconButton size="small" aria-label="Remove queued message" onClick={() => onDelete(q.id)}><CloseIcon sx={{ fontSize: 16 }} /></IconButton>
        </Stack>
      ))}
    </Stack>
  );
}
