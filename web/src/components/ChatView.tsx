import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Box, Fab, Stack, Typography } from '@mui/material';
import DownIcon from '@mui/icons-material/ArrowDownward';
import type { Streaming } from '../hooks/useSessions';
import { duration } from '../lib/format';
import { buildTurns } from '../lib/turns';
import { m3Tokens } from '../theme/m3';
import type { SessionDetail, SessionEvent } from '../types';
import { MarkdownSession } from './MarkdownImage';
import { QuestionRail } from './QuestionRail';
import { Loader } from './Shapes';
import { shimmer } from './ThinkingRow';
import { TurnView, type ChatActions } from './TurnView';

interface Props {
  detail: SessionDetail;
  /** The session's events without those a rewind took back. */
  events: SessionEvent[];
  streaming: Streaming;
  liveOutput: Record<string, string>;
  focusSeq?: number;
  showThinking: boolean;
  models: string[];
  modelLabels?: Record<string, string>;
  actions: ChatActions;
}

const NO_OUTPUT: Record<string, string> = {};

/** Shows that the model is busy, with a clock once it takes a while. */
function Working({ label, since }: { label: string; since: string }) {
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, []);
  const ms = now - Date.parse(since);
  return (
    <Stack direction="row" alignItems="center" spacing={1.25} role="status">
      <Loader size={24} />
      <Typography variant="body2" sx={shimmer}>{label}</Typography>
      {ms >= 10_000 && <Typography aria-hidden variant="body2" color="text.secondary" sx={{ fontVariantNumeric: 'tabular-nums' }}>{duration(Math.floor(ms / 1000) * 1000)}</Typography>}
    </Stack>
  );
}

export function ChatView({ detail, events, streaming, liveOutput, focusSeq, showThinking, models, modelLabels, actions }: Props) {
  const scroller = useRef<HTMLDivElement>(null);
  const content = useRef<HTMLDivElement>(null);
  const pinned = useRef(!focusSeq);
  const [showJump, setShowJump] = useState(false);
  const [current, setCurrent] = useState<number>();

  const turns = useMemo(() => buildTurns(events), [events]);
  const questions = useMemo(() => turns.filter((t) => t.user?.source === 'web' || t.user?.source === 'discord'), [turns]);
  const running = detail.session.status === 'running' || detail.session.status === 'waiting';
  const lastTurn = turns[turns.length - 1];
  const hasOpenStep = lastTurn?.work.some((w) => w.type === 'tool' && !w.result);
  const thinking = running && !streaming.text && !(showThinking && streaming.thinking) && !hasOpenStep;

  const toBottom = () => {
    const el = scroller.current;
    if (el) el.scrollTop = el.scrollHeight;
  };

  const onScroll = useCallback(() => {
    const el = scroller.current;
    if (!el) return;
    const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 60;
    pinned.current = atBottom;
    setShowJump(!atBottom);
    // The turn being read is the last one to start in the upper third, or the last of all at the bottom.
    const line = el.getBoundingClientRect().top + el.clientHeight / 3;
    const shown = [...el.querySelectorAll<HTMLElement>('[data-turn]')];
    const turn = shown.filter((t) => atBottom || t.getBoundingClientRect().top <= line).at(-1) ?? shown[0];
    setCurrent(turn && Number(turn.dataset.turn));
  }, []);

  const jumpTo = useCallback((key: number) => {
    scroller.current?.querySelector(`[data-turn="${key}"]`)?.scrollIntoView({ block: 'start' });
    onScroll();
  }, [onScroll]);

  // Follow new output only while the reader is already at the bottom.
  useLayoutEffect(() => {
    if (!content.current) return;
    const ro = new ResizeObserver(() => {
      if (pinned.current) toBottom();
      onScroll();
    });
    ro.observe(content.current);
    return () => ro.disconnect();
  }, [onScroll]);

  useEffect(() => {
    if (!focusSeq) return;
    const turn = turns.find((t) => t.key <= focusSeq && focusSeq <= t.endSeq);
    if (!turn) return;
    pinned.current = false;
    scroller.current?.querySelector(`[data-turn="${turn.key}"]`)?.scrollIntoView({ block: 'start' });
    // Jump once per search selection, not on every later event.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focusSeq]);

  return (
    <Box sx={{ flex: 1, minHeight: 0, position: 'relative' }}>
      <Box ref={scroller} onScroll={onScroll} sx={{ height: '100%', overflow: 'auto', scrollbarColor: `${m3Tokens.outline} transparent` }}>
        <Stack ref={content} spacing={4} sx={{ maxWidth: 800, mx: 'auto', px: { xs: 2, sm: 3 }, pt: 2, pb: 4 }}>
          <MarkdownSession value={detail.session.id}>{turns.map((t) => {
            const isLast = t === lastTurn;
            return (
              <TurnView
                key={t.key}
                turn={t}
                last={isLast}
                running={isLast && running}
                streaming={isLast ? streaming : undefined}
                liveOutput={isLast ? liveOutput : NO_OUTPUT}
                workspace={detail.session.workspace_path}
                focusSeq={focusSeq}
                showThinking={showThinking}
                models={models}
                modelLabels={modelLabels}
                actions={actions}
              />
            );
          })}</MarkdownSession>
          {(thinking || detail.session.status === 'compacting') && (
            <Working label={detail.session.status === 'compacting' ? 'Summarizing earlier messages…' : streaming.retry ? `${streaming.retry} Trying again…` : 'Thinking…'} since={events[events.length - 1]?.created_at ?? detail.session.updated_at} />
          )}
        </Stack>
      </Box>
      <QuestionRail questions={questions} current={current} onJump={jumpTo} />
      {showJump && (
        <Fab
          size="small"
          aria-label="Jump to latest"
          onClick={() => { pinned.current = true; toBottom(); }}
          sx={{ position: 'absolute', bottom: 12, left: '50%', transform: 'translateX(-50%)', width: 56, borderRadius: '20px', bgcolor: m3Tokens.secondaryContainer, color: m3Tokens.onSecondaryContainer, '&:hover': { bgcolor: m3Tokens.secondaryContainer }, '&:active': { borderRadius: '10px' } }}
        >
          <DownIcon fontSize="small" />
        </Fab>
      )}
    </Box>
  );
}
