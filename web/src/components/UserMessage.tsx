import { memo, useState } from 'react';
import { Box, Button, ButtonBase, Collapse, InputBase, Paper, Stack, Typography } from '@mui/material';
import ScheduleIcon from '@mui/icons-material/ScheduleOutlined';
import JobIcon from '@mui/icons-material/TerminalOutlined';
import AgentIcon from '@mui/icons-material/SmartToyOutlined';
import GoalIcon from '@mui/icons-material/FlagOutlined';
import ChevronIcon from '@mui/icons-material/ChevronRight';
import { clock } from '../lib/format';
import { m3Tokens, motion } from '../theme/m3';
import type { SessionEvent } from '../types';
import { Attachments } from './Attachments';
import { Markdown } from './Markdown';
import { MessageActions } from './MessageActions';

const AUTOMATIC = { schedule: ScheduleIcon, job: JobIcon, subagent: AgentIcon, agent: AgentIcon, goal: GoalIcon };

/** A message nobody typed: a scheduled task, a finished job, a round of the goal, or a subagent's task or report. */
function AutomaticMessage({ event, Icon }: { event: SessionEvent; Icon: typeof JobIcon }) {
  const [open, setOpen] = useState(false);
  const text: string = event.payload.content || '';
  const labelled = /^\[([^\]\n]+)\]\n?/.exec(text);
  return (
    <Box sx={{ mb: 2, borderRadius: 5, bgcolor: m3Tokens.surfaceContainerLow }}>
      <ButtonBase onClick={() => setOpen(!open)} aria-expanded={open} sx={{ width: '100%', gap: 1, px: 2, minHeight: 44, borderRadius: 5, justifyContent: 'flex-start', color: 'text.secondary' }}>
        <Icon sx={{ fontSize: 18 }} />
        <Typography variant="body2" noWrap sx={{ flex: 1, textAlign: 'left' }}>{labelled?.[1] ?? 'Task from the main session'}{event.source === 'goal' && labelled && `: ${text.slice(labelled[0].length)}`}</Typography>
        <Typography variant="caption">{clock(event.created_at)}</Typography>
        <ChevronIcon sx={{ fontSize: 18, transform: open ? 'rotate(90deg)' : 'none', transition: `transform ${motion.fast}` }} />
      </ButtonBase>
      <Collapse in={open} unmountOnExit><Box sx={{ px: 2, pb: 1.5 }}><Markdown text={labelled ? text.slice(labelled[0].length) : text} /></Box></Collapse>
    </Box>
  );
}

interface Props {
  event: SessionEvent;
  /** Sends this text in place of the message; absent where the conversation cannot be changed. */
  onReplace?: (text: string) => Promise<unknown>;
  /** The message is still on its way to the server. */
  sending?: boolean;
}

export const UserMessage = memo(function UserMessage({ event, onReplace, sending: onItsWay }: Props) {
  const [draft, setDraft] = useState<string | null>(null);
  const [sending, setSending] = useState(false);
  const Icon = AUTOMATIC[event.source as keyof typeof AUTOMATIC];
  if (Icon) return <AutomaticMessage event={event} Icon={Icon} />;

  const text: string = event.payload.content || '';
  const submit = async () => {
    if (!draft?.trim() || sending) return;
    setSending(true);
    // The edit stays open when sending fails.
    if (await onReplace?.(draft.trim())) setDraft(null);
    setSending(false);
  };

  if (draft !== null) {
    return (
      <Paper sx={{ mb: 2, p: 1.5, borderRadius: 6, bgcolor: m3Tokens.surfaceContainer, border: `2px solid ${m3Tokens.accent}` }}>
        <InputBase
          autoFocus fullWidth multiline maxRows={12} value={draft} inputProps={{ 'aria-label': 'Edit message' }} sx={{ px: 0.75 }}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Escape') setDraft(null);
            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); submit(); }
          }}
        />
        <Stack direction="row" alignItems="center" spacing={1} sx={{ mt: 1 }}>
          <Typography variant="caption" color="text.secondary" sx={{ flex: 1, px: 0.75 }}>Replaces everything after this message. File changes stay.</Typography>
          <Button size="small" onClick={() => setDraft(null)}>Cancel</Button>
          <Button size="small" variant="contained" disabled={!draft.trim() || sending} onClick={submit}>Send</Button>
        </Stack>
      </Paper>
    );
  }

  return (
    <Stack alignItems="flex-end" sx={{ mb: 1, opacity: onItsWay ? 0.7 : 1, '&:hover .message-actions': { opacity: 1 } }}>
      {event.payload.attachments?.length > 0 && <Box sx={{ mb: 1, maxWidth: '82%' }}><Attachments items={event.payload.attachments} /></Box>}
      {text && (
        <Paper sx={{ px: 2.25, py: 1.25, maxWidth: '82%', borderRadius: '24px 24px 6px 24px', bgcolor: m3Tokens.primaryContainer, color: m3Tokens.onPrimaryContainer }}>
          <Typography sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{text}</Typography>
        </Paper>
      )}
      {onItsWay ? <Typography role="status" variant="caption" color="text.secondary" sx={{ minHeight: 28, lineHeight: '28px' }}>Sending…</Typography> : <MessageActions quiet text={text} onEdit={onReplace && (() => setDraft(text))}>
        <Typography variant="caption" color="text.secondary" sx={{ ml: 0.5 }}>{clock(event.created_at)}</Typography>
      </MessageActions>}
    </Stack>
  );
});
