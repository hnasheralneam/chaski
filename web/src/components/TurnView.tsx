import { Fragment, memo, useEffect, useState } from 'react';
import { Box, Button, ButtonBase, Collapse, Paper, Stack, Typography } from '@mui/material';
import ChevronIcon from '@mui/icons-material/ChevronRight';
import ErrorIcon from '@mui/icons-material/ErrorOutline';
import { duration, telemetryParts } from '../lib/format';
import type { Turn, TurnItem } from '../lib/turns';
import { m3Tokens } from '../theme/m3';
import type { SessionEvent } from '../types';
import { Markdown } from './Markdown';
import { ToolStepRow } from './ToolStepRow';

interface Props {
  turn: Turn;
  running: boolean;
  streamingText: string;
  liveOutput: Record<string, string>;
  workspace: string;
  focusSeq?: number;
  onInspect: (ev: SessionEvent) => void;
  onResend: (text: string) => void;
}

function Compaction({ event }: { event: SessionEvent }) {
  const [open, setOpen] = useState(false);
  const op = event.payload?.surfaceOp;
  return (
    <Box sx={{ my: 2 }}>
      <Stack direction="row" alignItems="center" spacing={1.5}>
        <Box sx={{ flex: 1, height: '1px', bgcolor: m3Tokens.outlineVariant }} />
        <Button size="small" color="inherit" onClick={() => setOpen(!open)} aria-expanded={open} sx={{ color: 'text.secondary' }}>
          Earlier messages summarized (#{op?.startSeq}–#{op?.endSeq})
        </Button>
        <Box sx={{ flex: 1, height: '1px', bgcolor: m3Tokens.outlineVariant }} />
      </Stack>
      <Collapse in={open} unmountOnExit>
        <Paper sx={{ mt: 1, p: 2, bgcolor: m3Tokens.surfaceContainer }}><Markdown text={event.payload?.content || ''} /></Paper>
      </Collapse>
    </Box>
  );
}

function Notice({ event, onResend }: { event: SessionEvent; onResend?: () => void }) {
  const msg: string = event.payload?.message || '';
  if (!/error/i.test(msg)) {
    return <Typography variant="caption" color="text.secondary" sx={{ display: 'block', textAlign: 'center', my: 1 }}>{msg}</Typography>;
  }
  return (
    <Stack direction="row" alignItems="center" spacing={1.5} role="alert" sx={{ my: 1, px: 2, py: 1.25, borderRadius: 3, bgcolor: m3Tokens.surfaceContainer }}>
      <ErrorIcon color="error" fontSize="small" />
      <Typography variant="body2" sx={{ flex: 1, minWidth: 0, overflowWrap: 'anywhere' }}>{msg}</Typography>
      {onResend && <Button size="small" onClick={onResend}>Send again</Button>}
    </Stack>
  );
}

type ItemsProps = Omit<Props, 'turn' | 'streamingText' | 'focusSeq'> & { items: TurnItem[]; userText?: string };

function Items({ items, running, liveOutput, workspace, userText, onInspect, onResend }: ItemsProps) {
  return (
    <Box>
      {items.map((it, i) => {
        if (it.type === 'tool') {
          const first = items[i - 1]?.type !== 'tool';
          const last = items[i + 1]?.type !== 'tool';
          return (
            <Box key={it.call.seq} sx={{ position: 'relative', mt: first ? 0.5 : 0, mb: last ? 1 : 0 }}>
              {!(first && last) && (
                <Box aria-hidden sx={{ position: 'absolute', left: 7, width: '1px', top: first ? 18 : 0, bottom: last ? 'auto' : 0, height: last ? 18 : 'auto', bgcolor: m3Tokens.outlineVariant }} />
              )}
              <ToolStepRow step={it} running={running} live={liveOutput[it.callId]} workspace={workspace} onInspect={onInspect} />
            </Box>
          );
        }
        const ev = it.event;
        if (it.type === 'text') return <Box key={ev.seq} sx={{ my: 1.5 }}><Markdown text={ev.payload.content} /></Box>;
        if (it.type === 'compaction') return <Compaction key={ev.seq} event={ev} />;
        if (it.type === 'interrupted') {
          return (
            <Fragment key={ev.seq}>
              {ev.payload?.partial_content && <Box sx={{ my: 1.5, opacity: 0.75 }}><Markdown text={ev.payload.partial_content} /></Box>}
              <Typography variant="caption" color="text.secondary" sx={{ display: 'block', my: 1 }}>Stopped before finishing</Typography>
            </Fragment>
          );
        }
        return <Notice key={ev.seq} event={ev} onResend={userText && !running ? () => onResend(userText) : undefined} />;
      })}
    </Box>
  );
}

export const TurnView = memo(function TurnView({ turn, running, streamingText, liveOutput, workspace, focusSeq, onInspect, onResend }: Props) {
  const foldable = Boolean(turn.answer) && turn.toolCount > 0;
  const [open, setOpen] = useState(false);
  const { answer } = turn;

  useEffect(() => {
    if (focusSeq && turn.work.some((w) => (w.type === 'tool' ? w.call.seq === focusSeq || w.result?.seq === focusSeq : w.event.seq === focusSeq))) setOpen(true);
  }, [focusSeq, turn]);

  const userText: string | undefined = turn.user?.payload?.content;
  const shared = { running, liveOutput, workspace, userText, onInspect, onResend };
  const stats = telemetryParts(answer?.telemetry);

  return (
    <Box component="article" data-turn={turn.key} sx={{ scrollMarginTop: 16 }}>
      {userText !== undefined && (
        <Box sx={{ display: 'flex', justifyContent: 'flex-end', mb: 2 }}>
          <Paper sx={{ px: 2.25, py: 1.25, maxWidth: '82%', borderRadius: '20px 20px 6px 20px', bgcolor: m3Tokens.surfaceContainerHigh }}>
            <Typography sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{userText}</Typography>
          </Paper>
        </Box>
      )}

      {foldable ? (
        <>
          <ButtonBase
            onClick={() => setOpen(!open)}
            aria-expanded={open}
            sx={{ gap: 0.5, pr: 1.5, pl: 0.5, height: 32, ml: -0.5, mb: 1, borderRadius: 2, color: 'text.secondary', '&:hover, &.Mui-focusVisible': { bgcolor: m3Tokens.surfaceContainer } }}
          >
            <ChevronIcon sx={{ fontSize: 18, transform: open ? 'rotate(90deg)' : 'none', transition: 'transform .15s' }} />
            <Typography variant="body2">
              Worked for {duration(turn.elapsedMs)}, {turn.toolCount} {turn.toolCount === 1 ? 'step' : 'steps'}
            </Typography>
          </ButtonBase>
          <Collapse in={open} unmountOnExit><Items items={turn.work} {...shared} /></Collapse>
        </>
      ) : (
        <Items items={turn.work} {...shared} />
      )}

      {answer && (
        <>
          <Markdown text={answer.payload.content} />
          {stats.length > 0 && (
            <ButtonBase
              onClick={() => onInspect(answer)}
              aria-label="Inspect this response"
              sx={{ mt: 1, ml: -1, px: 1, py: 0.5, borderRadius: 2, color: 'text.secondary', '&:hover, &.Mui-focusVisible': { bgcolor: m3Tokens.surfaceContainer, color: 'text.primary' } }}
            >
              <Typography variant="caption" sx={{ fontVariantNumeric: 'tabular-nums', textAlign: 'left' }}>{stats.join('  ·  ')}</Typography>
            </ButtonBase>
          )}
        </>
      )}
      {turn.after.length > 0 && <Items items={turn.after} {...shared} />}
      {streamingText && <Box sx={{ my: 1.5 }}><Markdown text={streamingText} /></Box>}
    </Box>
  );
});
