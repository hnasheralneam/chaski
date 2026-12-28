import { useState } from 'react';
import { Box, Button, Collapse, IconButton, Menu, MenuItem, Stack, Tooltip, Typography } from '@mui/material';
import ErrorIcon from '@mui/icons-material/ErrorOutline';
import MoreIcon from '@mui/icons-material/ExpandMore';
import PausedIcon from '@mui/icons-material/PauseCircleOutline';
import type { Ending } from '../lib/recovery';
import { m3Tokens } from '../theme/m3';

interface Props {
  ending: Ending;
  models: string[];
  modelLabels?: Record<string, string>;
  /** Continues from the last finished step, optionally with another model. Resolves once the server took it. */
  onContinue?: (model?: string) => Promise<unknown>;
  /** Continues, and lets later runs pass the step limit by themselves while their plan is unfinished. */
  onAlwaysContinue?: () => Promise<unknown>;
  /** Takes back the turn's work and sends its message again. */
  onStartOver?: () => Promise<unknown>;
}

/** Says why a run ended early and offers the ways on. */
export function RecoveryCard({ ending, models, modelLabels = {}, onContinue, onAlwaysContinue, onStartOver }: Props) {
  const [busy, setBusy] = useState(false);
  const [details, setDetails] = useState(false);
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const { failed, detail } = ending;
  const Icon = failed ? ErrorIcon : PausedIcon;

  const act = async (fn: () => Promise<unknown>) => {
    setAnchor(null);
    setBusy(true);
    await fn();
    setBusy(false);
  };

  return (
    <Box
      role={failed ? 'alert' : 'status'}
      sx={{ my: 1.5, px: 2, py: 1.5, borderRadius: 5, bgcolor: failed ? m3Tokens.errorContainer : m3Tokens.surfaceContainer, color: failed ? m3Tokens.onErrorContainer : 'text.primary' }}
    >
      <Stack direction="row" alignItems="center" flexWrap="wrap" useFlexGap spacing={1.5}>
        <Icon fontSize="small" />
        <Box sx={{ flex: '1 1 220px', minWidth: 0 }}>
          <Typography variant="body2" fontWeight={600} sx={{ overflowWrap: 'anywhere' }}>{ending.title}</Typography>
          {onContinue && <Typography variant="caption" component="p">{ending.hint}</Typography>}
        </Box>
        <Stack direction="row" alignItems="center" spacing={0.5} sx={{ ml: 'auto' }}>
          {detail && <Button size="small" color="inherit" aria-expanded={details} onClick={() => setDetails(!details)}>Details</Button>}
          {onStartOver && (
            <Button size="small" color="inherit" disabled={busy} onClick={() => act(onStartOver)}>
              {failed ? 'Repeat request' : 'Start over'}
            </Button>
          )}
          {onAlwaysContinue && ending.planLeft && (
            <Button size="small" color="inherit" disabled={busy} onClick={() => act(onAlwaysContinue)}>
              Always continue
            </Button>
          )}
          {onContinue && <Button size="small" variant="contained" disabled={busy} onClick={() => act(() => onContinue())}>Continue</Button>}
          {onContinue && models.length > 1 && (
            <Tooltip describeChild title="Continue with another model">
              <span><IconButton size="small" color="inherit" aria-label="Continue with another model" aria-haspopup="menu" disabled={busy} onClick={(e) => setAnchor(e.currentTarget)}><MoreIcon fontSize="small" /></IconButton></span>
            </Tooltip>
          )}
        </Stack>
      </Stack>
      {(onStartOver || (onAlwaysContinue && ending.planLeft)) && (
        <Typography variant="caption" component="p" sx={{ mt: 0.75, opacity: 0.85 }}>
          {[
            onStartOver && `“${failed ? 'Repeat request' : 'Start over'}” discards this run’s steps (file changes stay).`,
            onAlwaysContinue && ending.planLeft && '“Always continue” turns on automatic continuing in Settings.',
          ].filter(Boolean).join(' ')}
        </Typography>
      )}
      {detail && (
        <Collapse in={details} unmountOnExit>
          <Typography component="pre" variant="caption" sx={{ m: 0, mt: 1.5, maxHeight: 200, overflow: 'auto', whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', fontFamily: 'monospace' }}>{detail}</Typography>
        </Collapse>
      )}
      {onContinue && (
        <Menu anchorEl={anchor} open={Boolean(anchor)} onClose={() => setAnchor(null)}>
          {models.map((m) => <MenuItem key={m} onClick={() => act(() => onContinue(m))}>Continue with {modelLabels[m] ?? m}</MenuItem>)}
        </Menu>
      )}
    </Box>
  );
}
