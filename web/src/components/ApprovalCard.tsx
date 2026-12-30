import { useEffect, useRef, useState } from 'react';
import { Box, Button, InputBase, Paper, Stack, Typography } from '@mui/material';
import AskIcon from '@mui/icons-material/FrontHandOutlined';
import type { Decision } from '../api';
import { m3Tokens, mono, riseIn, tint } from '../theme/m3';
import type { Approval } from '../types';

interface Props {
  approval: Approval;
  /** How many more requests wait behind this one. */
  more: number;
  /** The subagent that asks, when it is not the session itself. */
  asker?: string;
  onDecide: (decision: Decision, note: string) => Promise<boolean>;
}

/** Takes the composer's place while the agent waits for permission. */
export function ApprovalCard({ approval, more, asker, onDecide }: Props) {
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const card = useRef<HTMLDivElement>(null);

  // Take the keyboard, unless the user is typing somewhere.
  useEffect(() => {
    const el = document.activeElement;
    if (!(el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement)) card.current?.focus();
  }, []);

  const decide = async (decision: Decision) => {
    setBusy(true);
    if (!(await onDecide(decision, note.trim()))) setBusy(false);
  };

  return (
    <Paper
      ref={card}
      tabIndex={-1}
      role="group"
      aria-label="Approval needed"
      onKeyDown={(e) => {
        if (busy || e.nativeEvent.isComposing) return;
        if (e.key === 'Escape' && !(e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement || e.target instanceof HTMLSelectElement)) decide('deny');
        if (e.key === 'Enter' && e.target === card.current) decide('allow');
      }}
      sx={{ ...riseIn, mb: 1, overflow: 'hidden', borderRadius: '28px', bgcolor: m3Tokens.surfaceContainer, border: `2px solid ${m3Tokens.accent}`, '&:focus': { outline: `3px solid ${tint(m3Tokens.accent, 40)}` } }}
    >
      <Stack role="alert" direction="row" alignItems="center" spacing={1} sx={{ px: 2.25, height: 40, bgcolor: m3Tokens.accent, color: m3Tokens.onAccent }}>
        <AskIcon sx={{ fontSize: 18 }} />
        <Typography variant="body2" fontWeight={600} sx={{ flex: 1 }}>{asker ? `Subagent “${asker}” is waiting for you` : 'Waiting for you'}</Typography>
        {more > 0 && <Typography variant="caption">{more} more after this</Typography>}
      </Stack>
      <Box sx={{ px: 2.25, pt: 1.75 }}>
        <Typography component="h2" variant="h6">{approval.reason || `Allow ${approval.tool}?`}</Typography>
        {approval.explanation && <Typography variant="body1" sx={{ mt: 0.5, mb: 1, overflowWrap: 'anywhere' }}><Box component="span" sx={{ color: 'text.secondary' }}>{asker ? 'The subagent' : 'Chaski'} says: </Box>{approval.explanation}</Typography>}
        <Typography variant="body2" color="text.secondary">Chaski wants to use {approval.tool}{approval.subject ? ':' : ', without any arguments.'}</Typography>
        {approval.description && <Typography variant="body2" sx={{ mt: 1, mb: 1.25, overflowWrap: 'anywhere' }}>{approval.tool !== 'coding_agent' && 'Its server says: '}{approval.description}</Typography>}
        {approval.subject && <Box component="pre" tabIndex={0} aria-label="What will run" sx={{ my: 1.25, p: 1.75, maxHeight: 180, overflow: 'auto', borderRadius: 4, bgcolor: m3Tokens.surface, fontFamily: mono, fontSize: 12.5, lineHeight: 1.55, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>
          {approval.subject}
        </Box>}
      </Box>
      <Stack direction="row" flexWrap="wrap" alignItems="center" justifyContent="flex-end" gap={1} sx={{ px: 2.25, pt: approval.subject ? 0 : 1, pb: 1.5, '& .MuiButton-root': { flex: { xs: '1 1 auto', sm: 'none' } } }}>
        <InputBase
          value={note} onChange={(e) => setNote(e.target.value)} placeholder="Tell Chaski why, or what to do instead" inputProps={{ 'aria-label': 'Note with your answer' }}
          sx={{ flex: '1 1 100%', px: 1.25, py: 0.5, borderRadius: 2, bgcolor: m3Tokens.surface, fontSize: { xs: 16, md: 14 } }}
        />
        <Button variant="outlined" color="inherit" disabled={busy} onClick={() => decide('deny')}>Decline</Button>
        {approval.can_always && <Button variant="outlined" disabled={busy} onClick={() => decide('always')}>Always allow</Button>}
        <Button variant="outlined" disabled={busy} onClick={() => decide('session')}>Allow for this session</Button>
        <Button variant="contained" disabled={busy} onClick={() => decide('allow')}>Allow once</Button>
      </Stack>
      <Typography variant="caption" color="text.secondary" sx={{ display: 'block', px: 2.25, pb: 1.5, mt: -0.75 }}>
        “Allow for this session” skips future prompts for this action in this chat.
        {approval.can_always && ` “Always allow” saves a rule for ${approval.tool === 'execute' ? 'exactly this command' : 'every use of this tool'}, in all chats. You can remove it in Settings.`}
      </Typography>
    </Paper>
  );
}
