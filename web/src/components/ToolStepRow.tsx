import { useState, type ReactNode } from 'react';
import { Box, ButtonBase, Collapse, IconButton, Stack, Tooltip, Typography } from '@mui/material';
import ChevronIcon from '@mui/icons-material/ChevronRight';
import InspectIcon from '@mui/icons-material/DataObject';
import { duration, summarizeArgs } from '../lib/format';
import type { ToolStep } from '../lib/turns';
import { m3Tokens, mono } from '../theme/m3';
import type { SessionEvent } from '../types';

interface Props {
  step: ToolStep;
  running: boolean;
  live?: string;
  workspace: string;
  onInspect: (ev: SessionEvent) => void;
}

const blockSx = {
  m: 0, px: 1.5, py: 1.25, fontFamily: mono, fontSize: 12.5, lineHeight: 1.55,
  whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', maxHeight: 320, overflow: 'auto', tabSize: 4,
} as const;

function StepInput({ step }: { step: ToolStep }) {
  const { args, name } = step;
  let body: ReactNode;
  if (name === 'execute' && args.command) {
    body = <><Box component="span" sx={{ color: m3Tokens.primary, userSelect: 'none' }}>$ </Box>{args.command}</>;
  } else if (typeof args.old_string === 'string' && typeof args.new_string === 'string') {
    body = (
      <>
        <Box component="span" sx={{ color: m3Tokens.onSurfaceVariant }}>{args.path || args.slug}{'\n'}</Box>
        <Box component="span" sx={{ color: m3Tokens.error }}>{args.old_string.split('\n').map((l: string) => `- ${l}\n`)}</Box>
        <Box component="span" sx={{ color: m3Tokens.tertiary }}>{args.new_string.split('\n').map((l: string) => `+ ${l}\n`)}</Box>
      </>
    );
  } else if (Object.keys(args).length > 0) {
    body = JSON.stringify(args, null, 2);
  } else {
    return null;
  }
  return <Box component="pre" sx={{ ...blockSx, maxHeight: 200, borderBottom: `1px solid ${m3Tokens.outlineVariant}` }}>{body}</Box>;
}

export function ToolStepRow({ step, running, live, workspace, onInspect }: Props) {
  const [toggled, setToggled] = useState<boolean | null>(null);
  const pending = !step.result && running;
  const lost = !step.result && !running;
  const open = toggled ?? (pending && Boolean(live || step.activity.length));
  const output: string = step.result ? step.result.payload?.content ?? '' : live || '';
  const elapsed = step.result ? Date.parse(step.result.created_at) - Date.parse(step.call.created_at) : 0;
  const knot = step.failed || lost ? m3Tokens.error : pending ? m3Tokens.tertiary : m3Tokens.outline;
  const state = pending ? 'running' : lost ? 'no result' : step.failed ? 'failed' : elapsed >= 100 ? duration(elapsed) : '';

  return (
    <Box sx={{ position: 'relative', pl: 3 }}>
      <Box
        aria-hidden
        sx={{
          position: 'absolute', left: 3, top: 13, width: 9, height: 9, borderRadius: 9,
          bgcolor: step.result ? knot : m3Tokens.surface, border: `2px solid ${knot}`,
          ...(pending && { animation: 'pulse 1.4s ease-in-out infinite', '@keyframes pulse': { '50%': { opacity: 0.35 } } }),
        }}
      />
      <Stack direction="row" alignItems="center">
        <ButtonBase
          onClick={() => setToggled(!open)}
          aria-expanded={open}
          sx={{ flex: 1, minWidth: 0, justifyContent: 'flex-start', gap: 1, px: 1, height: 34, borderRadius: 2, '&:hover, &.Mui-focusVisible': { bgcolor: m3Tokens.surfaceContainer } }}
        >
          <Typography variant="body2" fontWeight={600} sx={{ flexShrink: 0 }}>{step.name}</Typography>
          <Typography noWrap sx={{ flex: 1, minWidth: 0, textAlign: 'left', fontFamily: mono, fontSize: 12.5, color: 'text.secondary' }}>
            {summarizeArgs(step.args, workspace)}
          </Typography>
          <Typography variant="caption" sx={{ flexShrink: 0, fontVariantNumeric: 'tabular-nums', color: step.failed || lost ? 'error.main' : pending ? m3Tokens.tertiary : 'text.secondary' }}>
            {state}
          </Typography>
          <ChevronIcon sx={{ fontSize: 18, color: 'text.secondary', transform: open ? 'rotate(90deg)' : 'none', transition: 'transform .15s' }} />
        </ButtonBase>
        <Tooltip title="Inspect raw event">
          <IconButton size="small" aria-label={`Inspect ${step.name}`} onClick={() => onInspect(step.result ?? step.call)} sx={{ color: 'text.secondary' }}>
            <InspectIcon sx={{ fontSize: 16 }} />
          </IconButton>
        </Tooltip>
      </Stack>
      <Collapse in={open} unmountOnExit>
        <Box sx={{ my: 0.75, borderRadius: 3, bgcolor: m3Tokens.surfaceContainer, overflow: 'hidden' }}>
          <StepInput step={step} />
          {step.activity.length > 0 && (
            <Box component="pre" sx={{ ...blockSx, color: 'text.secondary', maxHeight: 180, borderBottom: `1px solid ${m3Tokens.outlineVariant}` }}>
              {step.activity.map((a) => [a.payload?.status || a.payload?.type, a.payload?.detail || a.payload?.tool || a.payload?.text].filter(Boolean).join('  ')).join('\n')}
            </Box>
          )}
          <Box component="pre" sx={{ ...blockSx, color: step.failed ? m3Tokens.error : m3Tokens.onSurface }}>
            {output || (pending ? 'Waiting for output…' : lost ? 'This call ended without a saved result.' : '(no output)')}
          </Box>
          {step.result?.payload?.spilled && (
            <Typography variant="caption" color="text.secondary" sx={{ display: 'block', px: 1.5, pb: 1.25 }}>
              Shortened. Full output ({(step.result.payload.orig_bytes / 1024).toFixed(0)} KB) is saved at {step.result.payload.spill_path}
            </Typography>
          )}
        </Box>
      </Collapse>
    </Box>
  );
}
