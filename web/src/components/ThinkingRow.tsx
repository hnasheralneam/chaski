import { memo, useState } from 'react';
import { Box, ButtonBase, Typography } from '@mui/material';
import ThinkIcon from '@mui/icons-material/PsychologyOutlined';
import { m3Tokens } from '../theme/m3';
import { Markdown } from './Markdown';

export const shimmer = {
  background: `linear-gradient(90deg, ${m3Tokens.onSurfaceVariant} 35%, ${m3Tokens.onSurface} 50%, ${m3Tokens.onSurfaceVariant} 65%)`,
  backgroundSize: '200% 100%',
  backgroundClip: 'text',
  color: 'transparent',
  animation: 'shimmer 2.2s linear infinite',
  '@keyframes shimmer': { from: { backgroundPosition: '200% 0' }, to: { backgroundPosition: '0 0' } },
} as const;

/** The first line of the newest finished paragraph, so the summary does not flicker with every token. */
function summary(text: string, live: boolean): string {
  const paragraphs = text.trim().split(/\n\s*\n/);
  const pick = live && paragraphs.length > 1 ? paragraphs[paragraphs.length - 2] : paragraphs[0];
  return pick.trim().split('\n')[0].replace(/[*_`#]+/g, '');
}

export const ThinkingRow = memo(function ThinkingRow({ text, live = false }: { text: string; live?: boolean }) {
  const [open, setOpen] = useState(false);
  return (
    <Box sx={{ my: 0.5 }}>
      <ButtonBase
        disableRipple
        onClick={() => setOpen((prev) => !prev)}
        aria-expanded={open}
        sx={{ maxWidth: '100%', height: 32, gap: 0.75, pr: 1, borderRadius: '16px', justifyContent: 'flex-start', color: 'text.secondary', '&:hover, &.Mui-focusVisible': { color: 'text.primary' } }}
      >
        <ThinkIcon sx={{ fontSize: 16, flexShrink: 0 }} />
        <Typography variant="body2" sx={{ flexShrink: 0 }}>{live ? 'Thinking' : 'Thought'}</Typography>
        {!open && <Typography variant="body2" noWrap sx={{ minWidth: 0, opacity: 0.8, ...(live && shimmer) }}>{summary(text, live)}</Typography>}
      </ButtonBase>
      {open && (
        <Box
          sx={{
            pl: 2.75,
            py: 0.5,
            color: 'text.secondary',
            '& > *': { fontSize: 13.5 },
            animation: 'thinkingFadeIn 150ms ease-out',
            '@keyframes thinkingFadeIn': { from: { opacity: 0 }, to: { opacity: 1 } },
          }}
        >
          <Markdown text={text} streaming={live} />
        </Box>
      )}
    </Box>
  );
});
