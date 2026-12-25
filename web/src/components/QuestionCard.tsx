import { useEffect, useRef, useState } from 'react';
import { Box, Button, Chip, InputBase, Paper, Stack, Typography } from '@mui/material';
import CheckIcon from '@mui/icons-material/Check';
import QuestionIcon from '@mui/icons-material/HelpOutlineOutlined';
import { m3Tokens, tint } from '../theme/m3';
import type { Approval, QuestionAnswer } from '../types';

interface Props {
  approval: Approval;
  /** How many more requests wait behind this one. */
  more: number;
  /** The subagent that asks, when it is not the session itself. */
  asker?: string;
  onAnswer: (answers: QuestionAnswer[]) => Promise<boolean>;
  onDismiss: () => Promise<boolean>;
}

/** Takes the composer's place while the agent waits for answers to structured questions. */
export function QuestionCard({ approval, more, asker, onAnswer, onDismiss }: Props) {
  const prompts = approval.questions ?? [];
  const [selected, setSelected] = useState<string[][]>(() => prompts.map(() => []));
  const [texts, setTexts] = useState<string[]>(() => prompts.map(() => ''));
  const [busy, setBusy] = useState(false);
  const card = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const el = document.activeElement;
    if (!(el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement)) card.current?.focus();
  }, []);

  const toggle = (qi: number, choice: string, multi: boolean) => {
    setSelected((prev) => prev.map((list, idx) => {
      if (idx !== qi) return list;
      const has = list.includes(choice);
      if (multi) return has ? list.filter((c) => c !== choice) : [...list, choice];
      return has ? [] : [choice];
    }));
  };

  const hasAnyAnswer = prompts.some((_, i) => (selected[i]?.length ?? 0) > 0 || (texts[i] ?? '').trim().length > 0);

  const submit = async () => {
    if (busy || !hasAnyAnswer) return;
    setBusy(true);
    const answers: QuestionAnswer[] = prompts.map((p, i) => ({
      question: p.question,
      ...(selected[i]?.length ? { selected: selected[i] } : {}),
      ...(texts[i]?.trim() ? { text: texts[i].trim() } : {}),
    }));
    if (!(await onAnswer(answers))) setBusy(false);
  };

  const dismiss = async () => {
    if (busy) return;
    setBusy(true);
    if (!(await onDismiss())) setBusy(false);
  };

  return (
    <Paper
      ref={card}
      tabIndex={-1}
      role="group"
      aria-label="Question from Chaski"
      onKeyDown={(e) => {
        if (busy || e.nativeEvent.isComposing) return;
        if (e.key === 'Escape') dismiss();
        if (e.key === 'Enter' && (e.metaKey || e.ctrlKey) && hasAnyAnswer) {
          e.preventDefault();
          submit();
        }
      }}
      sx={{ mb: 1, overflow: 'hidden', borderRadius: '28px', bgcolor: m3Tokens.surfaceContainer, border: `2px solid ${m3Tokens.accent}`, '&:focus': { outline: `3px solid ${tint(m3Tokens.accent, 40)}` } }}
    >
      <Stack role="alert" direction="row" alignItems="center" spacing={1} sx={{ px: 2.25, height: 40, bgcolor: m3Tokens.accent, color: m3Tokens.onAccent }}>
        <QuestionIcon sx={{ fontSize: 18 }} />
        <Typography variant="body2" fontWeight={600} sx={{ flex: 1 }}>
          {asker ? `Subagent “${asker}” has a question` : 'Question from Chaski'}
        </Typography>
        {more > 0 && <Typography variant="caption">{more} more after this</Typography>}
      </Stack>
      <Stack spacing={2} sx={{ px: 2.25, pt: 1.75, pb: 1.25, maxHeight: 340, overflowY: 'auto' }}>
        {prompts.map((p, qi) => (
          <Box key={`${qi}-${p.question}`}>
            <Stack direction="row" alignItems="baseline" spacing={1} sx={{ mb: 0.75 }}>
              <Typography variant="subtitle1" fontWeight={600} sx={{ overflowWrap: 'anywhere' }}>
                {prompts.length > 1 ? `${qi + 1}. ` : ''}{p.question}
              </Typography>
              {p.multi_select && Boolean(p.choices?.length) && (
                <Typography variant="caption" color="text.secondary" sx={{ flexShrink: 0 }}>
                  Select one or more
                </Typography>
              )}
            </Stack>
            {Boolean(p.choices?.length) && (
              <Stack direction="row" flexWrap="wrap" gap={0.75} sx={{ mb: 1 }}>
                {p.choices!.map((choice) => {
                  const picked = selected[qi]?.includes(choice) ?? false;
                  return (
                    <Chip
                      key={choice}
                      label={choice}
                      clickable
                      disabled={busy}
                      icon={picked ? <CheckIcon sx={{ fontSize: 16 }} /> : undefined}
                      color={picked ? 'primary' : 'default'}
                      variant={picked ? 'filled' : 'outlined'}
                      onClick={() => toggle(qi, choice, Boolean(p.multi_select))}
                      sx={{ height: 'auto', py: 0.5, '& .MuiChip-label': { whiteSpace: 'normal' } }}
                    />
                  );
                })}
              </Stack>
            )}
            <InputBase
              fullWidth
              multiline
              maxRows={4}
              disabled={busy}
              value={texts[qi] ?? ''}
              onChange={(e) => setTexts((prev) => prev.map((v, idx) => (idx === qi ? e.target.value : v)))}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing && prompts.length === 1 && hasAnyAnswer) {
                  e.preventDefault();
                  submit();
                }
              }}
              placeholder={p.choices?.length ? 'Or write your own answer…' : 'Type your answer…'}
              inputProps={{ 'aria-label': `Answer for ${p.question}` }}
              sx={{
                px: 1.5,
                py: 0.75,
                borderRadius: 3,
                bgcolor: m3Tokens.surface,
                fontSize: { xs: 16, md: 14 },
              }}
            />
          </Box>
        ))}
      </Stack>
      <Stack direction="row" justifyContent="flex-end" flexWrap="wrap" alignItems="center" gap={1} sx={{ px: 1.75, pt: 0.5, pb: 1.5 }}>
        <Button variant="outlined" color="inherit" disabled={busy} onClick={dismiss}>Dismiss</Button>
        <Button variant="contained" disabled={busy || !hasAnyAnswer} onClick={submit}>Send answer</Button>
      </Stack>
    </Paper>
  );
}
