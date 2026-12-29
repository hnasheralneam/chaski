import { useEffect, useRef, useState } from 'react';
import { Box, Button, Chip, IconButton, InputBase, Paper, Stack, Typography } from '@mui/material';
import CheckIcon from '@mui/icons-material/Check';
import BackIcon from '@mui/icons-material/ChevronLeft';
import ForwardIcon from '@mui/icons-material/ChevronRight';
import QuestionIcon from '@mui/icons-material/HelpOutlineOutlined';
import { m3Tokens, riseIn, tint } from '../theme/m3';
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

/** Takes the composer's place while the agent waits for answers to structured questions, shown one at a time. */
export function QuestionCard({ approval, more, asker, onAnswer, onDismiss }: Props) {
  const prompts = approval.questions ?? [];
  const [selected, setSelected] = useState<string[][]>(() => prompts.map(() => []));
  const [texts, setTexts] = useState<string[]>(() => prompts.map(() => ''));
  const [step, setStep] = useState(0);
  const [busy, setBusy] = useState(false);
  const card = useRef<HTMLDivElement>(null);
  const body = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const el = document.activeElement;
    if (!(el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement)) card.current?.focus();
  }, []);

  const answered = (i: number) => Boolean(selected[i]?.length || texts[i]?.trim());
  const hasAnyAnswer = prompts.some((_, i) => answered(i));
  const p = prompts[step];
  const last = step === prompts.length - 1;

  const go = (to: number) => {
    if (busy || to < 0 || to >= prompts.length) return;
    setStep(to);
    body.current?.scrollTo(0, 0);
    // The button or choice just used may be gone; someone typing goes on in the next text field.
    if (!(document.activeElement instanceof HTMLTextAreaElement)) card.current?.focus();
  };

  const pick = (choice: string) => {
    const list = selected[step] ?? [];
    const has = list.includes(choice);
    const next = has ? list.filter((c) => c !== choice) : p.multi_select ? [...list, choice] : [choice];
    setSelected((prev) => prev.map((v, i) => (i === step ? next : v)));
    if (!has && !p.multi_select) go(step + 1);
  };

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

  const forward = () => (last ? submit() : go(step + 1));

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
        if (e.key === 'Escape' && !(e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement || e.target instanceof HTMLSelectElement)) dismiss();
        if (e.key === 'Enter' && (e.metaKey || e.ctrlKey) && answered(step)) {
          e.preventDefault();
          forward();
        }
        if (e.target instanceof HTMLTextAreaElement || e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
        if (e.key === 'ArrowLeft') go(step - 1);
        if (e.key === 'ArrowRight') go(step + 1);
      }}
      sx={{ ...riseIn, mb: 1, overflow: 'hidden', borderRadius: '28px', bgcolor: m3Tokens.surfaceContainer, border: `2px solid ${m3Tokens.accent}`, '&:focus': { outline: `3px solid ${tint(m3Tokens.accent, 40)}` } }}
    >
      <Stack role="alert" direction="row" alignItems="center" spacing={1} sx={{ px: 2.25, height: 40, bgcolor: m3Tokens.accent, color: m3Tokens.onAccent }}>
        <QuestionIcon sx={{ fontSize: 18 }} />
        <Typography variant="body2" fontWeight={600} sx={{ flex: 1 }}>
          {asker ? `Subagent “${asker}” has a question` : 'Question from Chaski'}
        </Typography>
        {more > 0 && <Typography variant="caption">{more} more after this</Typography>}
      </Stack>
      <Box ref={body} sx={{ px: 2.25, pt: 1.75, pb: 1.25, maxHeight: 340, overflowY: 'auto' }}>
        <Stack aria-live="polite" direction="row" alignItems="baseline" spacing={1} sx={{ mb: 0.75 }}>
          <Typography component="h2" variant="subtitle1" fontWeight={600} sx={{ overflowWrap: 'anywhere' }}>{p.question}</Typography>
          {p.multi_select && Boolean(p.choices?.length) && (
            <Typography variant="caption" color="text.secondary" sx={{ flexShrink: 0 }}>
              Select one or more
            </Typography>
          )}
        </Stack>
        {Boolean(p.choices?.length) && (
          <Stack direction="row" flexWrap="wrap" gap={0.75} sx={{ mb: 1 }}>
            {p.choices!.map((choice) => {
              const picked = selected[step]?.includes(choice) ?? false;
              return (
                <Chip
                  key={`${step}-${choice}`}
                  label={choice}
                  clickable
                  aria-pressed={picked}
                  disabled={busy}
                  icon={picked ? <CheckIcon sx={{ fontSize: 16 }} /> : undefined}
                  color={picked ? 'primary' : 'default'}
                  variant={picked ? 'filled' : 'outlined'}
                  onClick={() => pick(choice)}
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
          value={texts[step] ?? ''}
          onChange={(e) => setTexts((prev) => prev.map((v, i) => (i === step ? e.target.value : v)))}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey && !e.ctrlKey && !e.metaKey && !e.nativeEvent.isComposing && answered(step)) {
              e.preventDefault();
              forward();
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
      <Stack direction="row" justifyContent="flex-end" flexWrap="wrap" alignItems="center" gap={1} sx={{ px: 1.75, pt: 0.5, pb: 1.5 }}>
        {prompts.length > 1 && (
          <Stack direction="row" alignItems="center" sx={{ mr: 'auto' }}>
            <IconButton size="small" aria-label="Previous question" disabled={busy || step === 0} onClick={() => go(step - 1)}><BackIcon /></IconButton>
            <Typography variant="body2" color="text.secondary" sx={{ px: 0.5, fontVariantNumeric: 'tabular-nums' }}>{step + 1} of {prompts.length}</Typography>
            <IconButton size="small" aria-label="Next question" disabled={busy || last} onClick={() => go(step + 1)}><ForwardIcon /></IconButton>
          </Stack>
        )}
        <Button variant="outlined" color="inherit" disabled={busy} onClick={dismiss}>Dismiss</Button>
        <Button variant="contained" disabled={busy || (last && !hasAnyAnswer)} onClick={forward}>
          {!last ? (answered(step) ? 'Next' : 'Skip') : prompts.length > 1 ? 'Send answers' : 'Send answer'}
        </Button>
      </Stack>
    </Paper>
  );
}
