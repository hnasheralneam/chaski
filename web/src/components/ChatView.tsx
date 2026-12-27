import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Box, CircularProgress, Fab, Stack, Typography } from '@mui/material';
import DownIcon from '@mui/icons-material/ArrowDownward';
import type { Live } from '../hooks/useSessions';
import { useFeed, type Feed } from '../lib/feed';
import { duration } from '../lib/format';
import { buildTurns, type Turn } from '../lib/turns';
import { waitingLabel } from '../lib/waiting';
import { m3Tokens } from '../theme/m3';
import type { SessionDetail, SessionEvent } from '../types';
import { MarkdownSession } from './MarkdownImage';
import { QuestionRail } from './QuestionRail';
import { Loader } from './Shapes';
import { shimmer } from './ThinkingRow';
import { TurnView, type ChatActions } from './TurnView';
import { UserMessage } from './UserMessage';

interface Props {
  detail: SessionDetail;
  /** The session's events without those a rewind took back. */
  events: SessionEvent[];
  live: Feed<Live>;
  focusSeq?: number;
  showThinking: boolean;
  models: string[];
  modelLabels?: Record<string, string>;
  actions: ChatActions;
  /** A message on its way to the server. */
  pending?: SessionEvent;
  loadingOlder?: boolean;
  onLoadOlder?: () => Promise<void> | void;
}

/** How many turns are drawn at a time. */
const PAGE = 30;

const NO_OUTPUT: Record<string, string> = {};

/** Shows that the model is busy, with a clock once it takes a while. */
function Working({ label, since }: { label: (waitedMs: number) => string; since: string }) {
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, []);
  const ms = now - Date.parse(since);
  return (
    <Stack direction="row" alignItems="center" spacing={1.25} role="status">
      <Loader size={24} />
      <Typography variant="body2" sx={shimmer}>{label(ms)}</Typography>
      {ms >= 10_000 && <Typography aria-hidden variant="body2" color="text.secondary" sx={{ fontVariantNumeric: 'tabular-nums' }}>{duration(Math.floor(ms / 1000) * 1000)}</Typography>}
    </Stack>
  );
}

export function ChatView({ detail, events, live, focusSeq, showThinking, models, modelLabels, actions, pending, loadingOlder, onLoadOlder }: Props) {
  const { streaming, output } = useFeed(live);
  const scroller = useRef<HTMLDivElement>(null);
  const content = useRef<HTMLDivElement>(null);
  const pinned = useRef(!focusSeq);
  const [showJump, setShowJump] = useState(false);
  const [current, setCurrent] = useState<number>();

  const built = useRef<Turn[]>([]);
  const turns = useMemo(() => (built.current = buildTurns(events, built.current)), [events]);
  // A long conversation opens at its end; earlier turns are drawn when the reader gets near them.
  const [from, setFrom] = useState(() => {
    const focused = focusSeq ? turns.findIndex((t) => t.key <= focusSeq && focusSeq <= t.endSeq) : -1;
    const start = Math.max(0, Math.min(turns.length - PAGE, focused < 0 ? Infinity : focused - 5));
    return turns[start]?.key ?? 0;
  });
  const found = turns.findIndex((t) => t.key >= from);
  const first = found < 0 ? Math.max(0, turns.length - PAGE) : found;
  const anchor = useRef<{ key: number; top: number } | undefined>(undefined);
  const goal = useRef<number | undefined>(undefined);
  const questions = useMemo(() => turns.filter((t) => t.user?.source === 'web' || t.user?.source === 'discord'), [turns]);
  const running = detail.session.status === 'running' || detail.session.status === 'waiting';
  const lastTurn = turns[turns.length - 1];
  const hasOpenStep = lastTurn?.work.some((w) => w.type === 'tool' && !w.result);
  const thinking = running && !hasOpenStep && (Boolean(streaming.writing) || (!streaming.text && !(showThinking && streaming.thinking)));

  const toBottom = () => {
    const el = scroller.current;
    if (el) el.scrollTop = el.scrollHeight;
  };

  // Sending a message brings the reader to it.
  useLayoutEffect(() => {
    if (!pending) return;
    pinned.current = true;
    toBottom();
  }, [pending]);

  const firstRef = useRef(first);
  firstRef.current = first;
  const hasMoreRef = useRef(Boolean(detail.has_more));
  hasMoreRef.current = Boolean(detail.has_more);
  const loadingOlderRef = useRef(Boolean(loadingOlder));
  loadingOlderRef.current = Boolean(loadingOlder);
  const onLoadOlderRef = useRef(onLoadOlder);
  onLoadOlderRef.current = onLoadOlder;

  const saveAnchor = () => {
    const top = scroller.current?.querySelector<HTMLElement>('[data-turn]');
    if (top) anchor.current = { key: Number(top.dataset.turn), top: top.getBoundingClientRect().top };
  };
  const reveal = (index: number) => {
    saveAnchor();
    setFrom(built.current[index].key);
  };

  // What the reader sees stays in place when turns appear above it (either revealed locally or loaded from the server).
  const firstTurnKey = turns[0]?.key ?? 0;
  useLayoutEffect(() => {
    const el = scroller.current;
    if (!el) return;
    if (goal.current !== undefined) {
      el.querySelector(`[data-turn="${goal.current}"]`)?.scrollIntoView({ block: 'start' });
    } else if (anchor.current) {
      const turn = el.querySelector(`[data-turn="${anchor.current.key}"]`);
      if (turn) el.scrollTop += turn.getBoundingClientRect().top - anchor.current.top;
    }
    goal.current = anchor.current = undefined;
  }, [from, firstTurnKey]);

  const onScroll = useCallback(() => {
    const el = scroller.current;
    if (!el) return;
    const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 60;
    pinned.current = atBottom;
    setShowJump(!atBottom);
    // The turn being read is the last one to start in the upper third, or the last of all at the bottom.
    if (el.scrollTop < 600 && !anchor.current) {
      if (firstRef.current > 0) {
        reveal(Math.max(0, firstRef.current - PAGE));
      } else if (hasMoreRef.current && !loadingOlderRef.current && onLoadOlderRef.current) {
        saveAnchor();
        setFrom(0);
        void onLoadOlderRef.current();
      }
    }
    const line = el.getBoundingClientRect().top + el.clientHeight / 3;
    const shown = [...el.querySelectorAll<HTMLElement>('[data-turn]')];
    const turn = shown.filter((t) => atBottom || t.getBoundingClientRect().top <= line).at(-1) ?? shown[0];
    setCurrent(turn && Number(turn.dataset.turn));
  }, []);

  const jumpTo = useCallback((key: number) => {
    const index = built.current.findIndex((t) => t.key === key);
    if (index >= 0 && index < firstRef.current) {
      pinned.current = false;
      goal.current = key;
      setFrom(built.current[Math.max(0, index - 5)].key);
      return;
    }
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

  // Keep the latest message visible when the mobile on-screen keyboard resizes the visual viewport.
  useEffect(() => {
    const vv = window.visualViewport;
    if (!vv) return;
    const onResize = () => {
      if (pinned.current) requestAnimationFrame(toBottom);
    };
    vv.addEventListener('resize', onResize);
    return () => vv.removeEventListener('resize', onResize);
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

  return (
    <Box sx={{ flex: 1, minHeight: 0, position: 'relative' }}>
      <Box ref={scroller} onScroll={onScroll} sx={{ height: '100%', overflow: 'auto', scrollbarColor: `${m3Tokens.outline} transparent` }}>
        <Stack ref={content} spacing={4} sx={{ maxWidth: 800, mx: 'auto', px: { xs: 2, sm: 3 }, pt: 2, pb: 4 }}>
          {loadingOlder && (
            <Box sx={{ display: 'flex', justifyContent: 'center', py: 1 }}>
              <CircularProgress size={20} aria-label="Loading earlier messages" />
            </Box>
          )}
          <MarkdownSession value={detail.session.id}>{turns.slice(first).map((t) => {
            const isLast = t === lastTurn;
            return (
              <TurnView
                key={t.key}
                turn={t}
                last={isLast}
                running={isLast && running}
                streaming={isLast ? streaming : undefined}
                liveOutput={isLast ? output : NO_OUTPUT}
                workspace={detail.session.workspace_path}
                focusSeq={focusSeq}
                showThinking={showThinking}
                models={models}
                modelLabels={modelLabels}
                actions={actions}
              />
            );
          })}</MarkdownSession>
          {pending && <UserMessage event={pending} sending />}
          {(thinking || detail.session.status === 'compacting') && (
            <Working label={(waited) => (detail.session.status === 'compacting' ? 'Summarizing earlier messages…' : waitingLabel(streaming, waited, detail.token_stats.total_tokens))} since={events[events.length - 1]?.created_at ?? detail.session.updated_at} />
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
