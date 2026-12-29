import { useState } from 'react';
import { Button, Collapse, IconButton, InputBase, Stack, Tooltip, Typography } from '@mui/material';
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

interface Row {
  key: string;
  /** Absent while the message is on its way to the server. */
  message?: QueuedMessage;
  /** It appeared after the tray did, so it opens up. */
  enter: boolean;
  /** It left the queue and is closing. */
  gone?: boolean;
}

let sends = 0;

/** The rows for a changed queue. Rows that left stay until they have closed, and a sent message keeps its row once it is queued. */
function nextRows(rows: Row[], queue: QueuedMessage[], sending: boolean): Row[] {
  const onItsWay = rows.find((r) => !r.message);
  let handover = sending ? undefined : onItsWay;
  const next = queue.map((message): Row => {
    const old = rows.find((r) => r.message?.id === message.id && !r.gone);
    if (old) return { ...old, message };
    const key = handover?.key ?? message.id;
    handover = undefined;
    return { key, message, enter: true };
  });
  if (sending) next.push(onItsWay ?? { key: `sending ${++sends}`, enter: true });
  rows.forEach((r, i) => {
    if (r.message && !next.some((n) => n.key === r.key)) next.splice(i, 0, { ...r, gone: true });
  });
  return next;
}

export function QueueTray({ queue, running, sending, onSend, onInterrupt, onEdit, onDelete }: Props) {
  const [editing, setEditing] = useState<{ id: string; text: string } | null>(null);
  const [interrupting, setInterrupting] = useState<string | null>(null);
  const isSending = sending !== undefined;
  const [shown, setShown] = useState(() => ({ queue, isSending, rows: nextRows([], queue, isSending).map((r) => ({ ...r, enter: !r.message })) }));
  if (shown.queue !== queue || shown.isSending !== isSending) setShown({ queue, isSending, rows: nextRows(shown.rows, queue, isSending) });
  if (shown.rows.length === 0) return null;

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

  const contents = (q: QueuedMessage) => (
    <>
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
      {!running && q.id === queue[0]?.id && <Button size="small" onClick={onSend} sx={{ flexShrink: 0 }}>{queue.length > 1 ? 'Send all' : 'Send now'}</Button>}
      <IconButton size="small" aria-label="Edit queued message" onClick={() => setEditing({ id: q.id, text: q.text })}><EditIcon sx={{ fontSize: 16 }} /></IconButton>
      <IconButton size="small" aria-label="Remove queued message" onClick={() => onDelete(q.id)}><CloseIcon sx={{ fontSize: 16 }} /></IconButton>
    </>
  );

  return (
    <Stack component="ul" aria-label="Queued messages" sx={{ m: 0, p: 0, listStyle: 'none' }}>
      {shown.rows.map(({ key, message, enter, gone }) => (
        <Collapse
          key={key} component="li" in={!gone} appear={enter} inert={gone}
          onExited={() => setShown((now) => ({ ...now, rows: now.rows.filter((r) => r.key !== key) }))}
        >
          <Stack direction="row" alignItems="center" spacing={0.5} sx={{ pl: 2, pr: 0.5, minHeight: 40, opacity: message ? 1 : 0.7 }}>
            {message ? contents(message) : (
              <>
                <Typography variant="caption" color="text.secondary" sx={{ mr: 1, flexShrink: 0 }}>Sending</Typography>
                <Typography variant="body2" noWrap sx={{ flex: 1, minWidth: 0 }}>{sending || 'Attached files'}</Typography>
              </>
            )}
          </Stack>
        </Collapse>
      ))}
    </Stack>
  );
}
