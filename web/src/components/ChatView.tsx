import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Box, Fab, Stack, Typography } from '@mui/material';
import DownIcon from '@mui/icons-material/ArrowDownward';
import { buildTurns } from '../lib/turns';
import { m3Tokens } from '../theme/m3';
import type { SessionDetail, SessionEvent } from '../types';
import { TurnView } from './TurnView';

interface Props {
  detail: SessionDetail;
  streamingText: string;
  liveOutput: Record<string, string>;
  focusSeq?: number;
  onInspect: (ev: SessionEvent) => void;
  onResend: (text: string) => void;
}

const NO_OUTPUT: Record<string, string> = {};

export function ChatView({ detail, streamingText, liveOutput, focusSeq, onInspect, onResend }: Props) {
  const scroller = useRef<HTMLDivElement>(null);
  const content = useRef<HTMLDivElement>(null);
  const pinned = useRef(!focusSeq);
  const [showJump, setShowJump] = useState(false);

  const turns = useMemo(() => buildTurns(detail.events), [detail.events]);
  const running = detail.session.status === 'running';
  const lastTurn = turns[turns.length - 1];
  const hasOpenStep = lastTurn?.work.some((w) => w.type === 'tool' && !w.result);
  const thinking = running && !streamingText && !hasOpenStep;

  const toBottom = () => {
    const el = scroller.current;
    if (el) el.scrollTop = el.scrollHeight;
  };

  // Follow new output only while the reader is already at the bottom.
  useLayoutEffect(() => {
    if (!content.current) return;
    const ro = new ResizeObserver(() => {
      if (pinned.current) toBottom();
    });
    ro.observe(content.current);
    return () => ro.disconnect();
  }, []);

  useEffect(() => {
    if (!focusSeq) return;
    const turn = turns.find((t) => t.key <= focusSeq && focusSeq <= t.endSeq);
    if (!turn) return;
    pinned.current = false;
    scroller.current?.querySelector(`[data-turn="${turn.key}"]`)?.scrollIntoView({ block: 'start' });
    // Jump once per search selection, not on every later event.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focusSeq]);

  const onScroll = () => {
    const el = scroller.current;
    if (!el) return;
    const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 60;
    pinned.current = atBottom;
    setShowJump(!atBottom);
  };

  return (
    <Box sx={{ flex: 1, minHeight: 0, position: 'relative' }}>
      <Box ref={scroller} onScroll={onScroll} sx={{ height: '100%', overflow: 'auto' }}>
        <Stack ref={content} spacing={4} sx={{ maxWidth: 800, mx: 'auto', px: { xs: 2, md: 3 }, pt: 2, pb: 4 }}>
          {turns.map((t) => {
            const isLast = t === lastTurn;
            return (
              <TurnView
                key={t.key}
                turn={t}
                running={isLast && running}
                streamingText={isLast ? streamingText : ''}
                liveOutput={isLast ? liveOutput : NO_OUTPUT}
                workspace={detail.session.workspace_path}
                focusSeq={focusSeq}
                onInspect={onInspect}
                onResend={onResend}
              />
            );
          })}
          {(thinking || detail.session.status === 'compacting') && (
            <Typography role="status" variant="body2" sx={{ color: m3Tokens.tertiary, animation: 'pulse 1.6s ease-in-out infinite', '@keyframes pulse': { '50%': { opacity: 0.45 } } }}>
              {detail.session.status === 'compacting' ? 'Compacting context…' : 'Thinking…'}
            </Typography>
          )}
        </Stack>
      </Box>
      {showJump && (
        <Fab
          size="small"
          aria-label="Jump to latest"
          onClick={() => { pinned.current = true; toBottom(); }}
          sx={{ position: 'absolute', bottom: 12, left: '50%', transform: 'translateX(-50%)', bgcolor: m3Tokens.surfaceContainerHighest, color: 'text.primary', '&:hover': { bgcolor: m3Tokens.surfaceContainerHigh } }}
        >
          <DownIcon fontSize="small" />
        </Fab>
      )}
    </Box>
  );
}
