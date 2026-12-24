import { memo, useEffect, useRef } from 'react';
import { Box, ButtonBase, Tooltip } from '@mui/material';
import type { Turn } from '../lib/turns';
import { m3Tokens, motion } from '../theme/m3';

interface Props {
  /** The turns that a person's message started. */
  questions: Turn[];
  /** The key of the turn being read, which may be one that nobody typed. */
  current?: number;
  onJump: (key: number) => void;
}

function label({ user }: Turn): string {
  const text = (user?.payload.content || '').replace(/\s+/g, ' ').trim();
  return text.length > 140 ? `${text.slice(0, 140)}…` : text || 'Attachment';
}

/** A dot for each question, down the left edge of the chat, to jump between them. */
export const QuestionRail = memo(function QuestionRail({ questions, current = 0, onJump }: Props) {
  const rail = useRef<HTMLDivElement>(null);
  const active = questions.filter((q) => q.key <= current).at(-1)?.key;

  // In a long chat the rail itself scrolls, so keep the current dot in view.
  useEffect(() => {
    const el = rail.current;
    const dot = el?.querySelector<HTMLElement>('[aria-current]');
    if (el && dot) el.scrollTop = dot.offsetTop - (el.clientHeight - dot.offsetHeight) / 2;
  }, [active, questions.length]);

  if (questions.length < 2) return null;
  return (
    <Box
      ref={rail}
      component="nav"
      aria-label="Your questions"
      sx={{ display: { xs: 'none', sm: 'flex' }, flexDirection: 'column', position: 'absolute', left: 0, top: '50%', transform: 'translateY(-50%)', width: 24, maxHeight: 'calc(100% - 32px)', overflowY: 'auto', scrollbarWidth: 'none' }}
    >
      {questions.map((q) => (
        <Tooltip key={q.key} title={label(q)} placement="right" disableInteractive>
          <ButtonBase
            aria-label={label(q)}
            aria-current={q.key === active ? 'location' : undefined}
            onClick={() => onJump(q.key)}
            sx={{
              flex: '0 1 20px', minHeight: 12, width: 24,
              '&::before': { content: '""', width: 6, height: 6, borderRadius: '3px', bgcolor: m3Tokens.outline, opacity: 0.6, transition: `height ${motion.fast}, transform ${motion.fast}` },
              '&:hover::before, &.Mui-focusVisible::before': { opacity: 1, transform: 'scale(1.5)' },
              '&[aria-current]::before': { height: 12, bgcolor: m3Tokens.primary, opacity: 1 },
              '&[aria-current]:hover::before': { transform: 'none' },
            }}
          />
        </Tooltip>
      ))}
    </Box>
  );
});
