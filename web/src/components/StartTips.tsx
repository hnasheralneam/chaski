import { useState } from 'react';
import { ButtonBase, Stack, Typography } from '@mui/material';
import TipIcon from '@mui/icons-material/LightbulbOutlined';
import { pickTips, type Tip } from '../lib/tips';
import { m3Tokens } from '../theme/m3';

/** How many suggestions the start page offers at once. */
const SHOWN = 2;

/**
 * A couple of random "what to ask" suggestions below the start page's composer.
 * Picked once per mount, so returning to the start page offers fresh ones.
 * A click only puts the tip's prompt in the composer; nothing is sent.
 */
export function StartTips({ onPick }: { onPick: (tip: Tip) => void }) {
  const [tips] = useState(() => pickTips(SHOWN));
  return (
    <Stack alignItems="center" spacing={1} sx={{ width: '100%', maxWidth: 848, mx: 'auto', px: { xs: 1.5, md: 3 }, pb: 1.5 }}>
      <Typography variant="caption" sx={{ color: 'inherit', opacity: 0.85 }}>Not sure what to ask? Try one of these:</Typography>
      <Stack direction="row" spacing={1} useFlexGap flexWrap="wrap" justifyContent="center">
        {tips.map((tip) => (
          <ButtonBase
            key={tip.label}
            title={tip.prompt}
            onClick={() => onPick(tip)}
            sx={{
              gap: 0.75, px: 1.5, py: 0.75, borderRadius: '20px',
              bgcolor: m3Tokens.surfaceContainerLow,
              border: `1px solid ${m3Tokens.outlineVariant}`, color: m3Tokens.onSurfaceVariant,
              '&:hover, &.Mui-focusVisible': { bgcolor: m3Tokens.surfaceContainerHigh, color: m3Tokens.onSurface },
            }}
          >
            <TipIcon sx={{ fontSize: 18 }} />
            <Typography variant="body2">{tip.label}</Typography>
          </ButtonBase>
        ))}
      </Stack>
    </Stack>
  );
}
