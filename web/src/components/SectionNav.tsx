import { useEffect, useRef } from 'react';
import { Box, ButtonBase } from '@mui/material';
import { m3Tokens, motion, rounded } from '../theme/m3';

interface Props {
  label: string;
  sections: readonly string[];
  current: string;
  /** A row that scrolls sideways, for screens without room for the side panel. */
  row: boolean;
  onJump: (section: string) => void;
}

/** Jumps between the sections of a long page and marks the one being read. */
export function SectionNav({ label, sections, current, row, onJump }: Props) {
  const nav = useRef<HTMLDivElement>(null);

  // The row is wider than a phone, so keep the current section in view.
  useEffect(() => {
    const el = nav.current;
    const item = el?.querySelector<HTMLElement>('[aria-current]');
    if (row && el && item) el.scrollLeft = item.offsetLeft - (el.clientWidth - item.offsetWidth) / 2;
  }, [current, row]);

  return (
    <Box
      ref={nav}
      component="nav"
      aria-label={label}
      sx={{
        position: 'relative', display: 'flex', gap: 0.5, scrollbarWidth: 'none',
        ...(row ? { overflowX: 'auto', pb: 1.5 } : { flexDirection: 'column', maxHeight: 'calc(100dvh - 140px)', overflowY: 'auto' }),
      }}
    >
      {sections.map((s) => {
        const selected = s === current;
        return (
          <ButtonBase
            key={s}
            aria-current={selected ? 'location' : undefined}
            onClick={() => onJump(s)}
            sx={{
              flexShrink: 0, justifyContent: 'flex-start', px: 2, height: row ? 36 : 40, borderRadius: '20px', whiteSpace: 'nowrap',
              fontFamily: 'inherit', fontSize: 14, fontWeight: 600, ...rounded,
              color: selected ? m3Tokens.onSecondaryContainer : m3Tokens.onSurfaceVariant,
              bgcolor: selected ? m3Tokens.secondaryContainer : 'transparent',
              transition: `background-color ${motion.effects}, border-radius ${motion.fast}`,
              '&:hover, &.Mui-focusVisible': { bgcolor: selected ? m3Tokens.secondaryContainer : m3Tokens.surfaceContainerHigh },
              '&.Mui-focusVisible': { outline: `2px solid ${m3Tokens.primary}`, outlineOffset: '-2px' },
              '&:active': { borderRadius: '10px' },
            }}
          >
            {s}
          </ButtonBase>
        );
      })}
    </Box>
  );
}
