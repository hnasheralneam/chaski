import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Box, Fab, Stack, Typography, Zoom } from '@mui/material';
import DownIcon from '@mui/icons-material/ArrowDownward';
import type { Live } from '../hooks/useSessions';
import { useFeed, type Feed } from '../lib/feed';
import { duration } from '../lib/format';
import { useNow } from '../hooks/useNow';
import { useViewActive } from '../hooks/useViewActive';
import { buildTurns, type Turn } from '../lib/turns';
import { waitingLabel } from '../lib/waiting';
import { m3Tokens, tint } from '../theme/m3';
import type { Session, SessionDetail, SessionEvent } from '../types';
import { MarkdownSession } from './MarkdownImage';
import { QuestionRail } from './QuestionRail';
import { Loader } from './Shapes';
import { SubagentsContext } from './SubagentStep';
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
/** Maximum number of turns kept mounted at once to bound DOM size in long sessions. */
const MAX_TURNS = 60;
/** How long the scroll to a picked question takes. */
const GLIDE_MS = 500;

/** Where a jump goes: a turn, or the end of the conversation. */
interface Goal {
  key: number | 'end';
  /** Lands at once instead of scrolling there. */
  instant?: boolean;
  /** What lights up on arrival: only the message that started the turn, or all of it. */
  mark?: 'question' | 'turn';
}

/** Lights up what a jump landed on for a moment. */
function flash(el: Element, still: boolean) {
  const on = { backgroundColor: tint(m3Tokens.accent, 22), boxShadow: `0 0 0 8px ${tint(m3Tokens.accent, 22)}`, borderRadius: '16px' };
  const off = { backgroundColor: 'transparent', boxShadow: '0 0 0 8px transparent', borderRadius: '16px' };
  el.animate(still ? [on, on] : [on, { ...on, offset: 0.4 }, off], { duration: 1400, easing: 'ease-out' });
}

const NO_OUTPUT: Record<string, string> = {};
const NO_AGENTS: Session[] = [];

/** Shows that the model is busy, with a clock once it takes a while. */
function Working({ label, since }: { label: (waitedMs: number) => string; since: string }) {
  const ms = useNow() - Date.parse(since);
  return (
    <Stack direction="row" alignItems="center" spacing={1.25} role="status">
      <Loader size={24} />
      <Typography variant="body2" sx={shimmer}>{label(ms)}</Typography>
      {ms >= 10_000 && <Typography aria-hidden variant="body2" color="text.secondary" sx={{ fontVariantNumeric: 'tabular-nums' }}>{duration(Math.floor(ms / 1000) * 1000)}</Typography>}
    </Stack>
  );
}

export function ChatView({ detail, events, live, focusSeq, showThinking, models, modelLabels, actions, pending, loadingOlder, onLoadOlder }: Props) {
  const viewActive = useViewActive();
  const viewActiveRef = useRef(viewActive);
  viewActiveRef.current = viewActive;
  const lastScrollHeightRef = useRef(0);
  const { streaming, output } = useFeed(live, viewActive);
  const scroller = useRef<HTMLDivElement>(null);
  const content = useRef<HTMLDivElement>(null);
  const pinned = useRef(!focusSeq);
  const [showJump, setShowJump] = useState(false);
  const [current, setCurrent] = useState<number>();

  const built = useRef<Turn[]>([]);
  const turns = useMemo(() => (built.current = buildTurns(events, built.current)), [events]);
  // A long conversation opens at its end; earlier turns are drawn when the reader gets near them.
  const [windowState, setWindowState] = useState<{ from: number; end?: number }>(() => {
    const focused = focusSeq ? turns.findIndex((t) => t.key <= focusSeq && focusSeq <= t.endSeq) : -1;
    const start = Math.max(0, Math.min(turns.length - PAGE, focused < 0 ? Infinity : focused - 5));
    const end = focused >= 0 && turns.length - start > MAX_TURNS ? turns[start + MAX_TURNS - 1]?.key : undefined;
    return { from: turns[start]?.key ?? 0, end };
  });
  const { from, end } = windowState;
  const found = turns.findIndex((t) => t.key >= from);
  const rawFirst = found < 0 ? Math.max(0, turns.length - PAGE) : found;
  const endIndex = end === undefined ? turns.length : (() => {
    const i = turns.findIndex((t) => t.key > end);
    return i < 0 ? turns.length : i;
  })();
  const first = end === undefined ? Math.max(rawFirst, turns.length - MAX_TURNS) : rawFirst;
  const last = Math.min(endIndex, first + MAX_TURNS);
  const anchor = useRef<{ key: number; top: number } | undefined>(undefined);
  const goal = useRef<Goal | undefined>(undefined);
  const questions = useMemo(() => turns.filter((t) => t.user?.source === 'web' || t.user?.source === 'discord'), [turns]);
  const running = detail.session.status === 'running' || detail.session.status === 'waiting';
  const lastTurn = turns[turns.length - 1];
  const hasOpenStep = lastTurn?.work.some((w) => w.type === 'tool' && !w.result);
  const thinking = running && !hasOpenStep && (Boolean(streaming.writing) || (!streaming.text && !(showThinking && streaming.thinking)));

  const glideRaf = useRef(0);
  const stopGlide = () => {
    cancelAnimationFrame(glideRaf.current);
    glideRaf.current = 0;
  };

  const toBottom = () => {
    stopGlide();
    const el = scroller.current;
    if (el) el.scrollTop = el.scrollHeight;
  };

  // Sending a message brings the reader to it.
  useLayoutEffect(() => {
    if (!pending) return;
    pinned.current = true;
    setWindowState((prev) => (prev.end === undefined ? prev : { from: built.current[Math.max(0, built.current.length - MAX_TURNS)]?.key ?? 0, end: undefined }));
    toBottom();
  }, [pending]);

  const firstRef = useRef(first);
  firstRef.current = first;
  const lastRef = useRef(last);
  lastRef.current = last;
  const hasMoreRef = useRef(Boolean(detail.has_more));
  hasMoreRef.current = Boolean(detail.has_more);
  const loadingOlderRef = useRef(Boolean(loadingOlder));
  loadingOlderRef.current = Boolean(loadingOlder);
  const onLoadOlderRef = useRef(onLoadOlder);
  onLoadOlderRef.current = onLoadOlder;

  const saveAnchor = () => {
    const el = scroller.current;
    if (!el) return;
    const topEdge = el.getBoundingClientRect().top;
    const nodes = el.querySelectorAll<HTMLElement>('[data-turn]');
    let pick: HTMLElement | undefined;
    for (const node of nodes) {
      if (node.getBoundingClientRect().bottom > topEdge) {
        pick = node;
        break;
      }
    }
    pick ??= nodes[0];
    if (pick) anchor.current = { key: Number(pick.dataset.turn), top: pick.getBoundingClientRect().top };
  };
  const reveal = (index: number) => {
    saveAnchor();
    const list = built.current;
    const nextEnd = list.length - index > MAX_TURNS ? list[index + MAX_TURNS - 1]?.key : undefined;
    setWindowState({ from: list[index].key, end: nextEnd });
  };
  const revealDown = () => {
    saveAnchor();
    const list = built.current;
    const nextEnd = Math.min(list.length, lastRef.current + PAGE);
    if (nextEnd >= list.length) {
      setWindowState({ from: list[Math.max(0, list.length - MAX_TURNS)]?.key ?? 0, end: undefined });
    } else {
      setWindowState({ from: list[Math.max(0, nextEnd - MAX_TURNS)].key, end: list[nextEnd - 1].key });
    }
  };

  // What the reader sees stays in place when turns appear above it (either revealed locally or loaded from the server).
  const firstTurnKey = turns[0]?.key ?? 0;
  const prevFirstTurnKey = useRef(firstTurnKey);
  const prevFrom = useRef(from);
  const prevEnd = useRef(end);
  useLayoutEffect(() => {
    const el = scroller.current;
    const keyChanged = prevFirstTurnKey.current !== firstTurnKey;
    const fromChanged = prevFrom.current !== from;
    const endChanged = prevEnd.current !== end;
    prevFirstTurnKey.current = firstTurnKey;
    prevFrom.current = from;
    prevEnd.current = end;
    if (!el || el.clientHeight === 0) return;
    if (goal.current !== undefined) {
      const { key } = goal.current;
      const target = el.querySelector(`[data-turn="${key}"]`);
      const left = anchor.current && el.querySelector(`[data-turn="${anchor.current.key}"]`);
      if (left && anchor.current) {
        el.scrollTop += left.getBoundingClientRect().top - anchor.current.top;
      } else if (key === 'end') {
        el.scrollTop = el.scrollHeight - 2 * el.clientHeight;
      } else if (target) {
        // The turns being read are no longer drawn, so come in from a screen away on their side.
        const side = (anchor.current?.key ?? 0) > key ? -1 : 1;
        el.scrollTop += target.getBoundingClientRect().top - el.getBoundingClientRect().top - side * el.clientHeight;
      }
      anchor.current = undefined;
      glideTo(goal.current);
      goal.current = undefined;
    } else if (endChanged && end === undefined && pinned.current) {
      anchor.current = undefined;
      toBottom();
    } else if (anchor.current) {
      if (keyChanged || endChanged || (fromChanged && from > 0)) {
        const turn = el.querySelector(`[data-turn="${anchor.current.key}"]`);
        if (turn) el.scrollTop += turn.getBoundingClientRect().top - anchor.current.top;
        anchor.current = undefined;
      }
    }
  }, [from, end, firstTurnKey]);

  const scrollRaf = useRef(0);
  const measureScroll = useCallback(() => {
    scrollRaf.current = 0;
    const el = scroller.current;
    if (!el || el.clientHeight === 0) return;
    const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    const atBottom = distanceFromBottom < 60 && lastRef.current >= built.current.length;
    const gliding = glideRaf.current !== 0;
    if (!gliding) pinned.current = atBottom;
    setShowJump(!atBottom);
    // Turns are not swapped during a glide, which could drop the one it is heading for.
    if (gliding) {
      // The glide measures again when it lands.
    } else if (el.scrollTop < 600 && !anchor.current) {
      if (firstRef.current > 0) {
        reveal(Math.max(0, firstRef.current - PAGE));
      } else if (hasMoreRef.current && !loadingOlderRef.current && onLoadOlderRef.current) {
        saveAnchor();
        const list = built.current;
        const nextEnd = list.length > MAX_TURNS ? list[MAX_TURNS - 1]?.key : undefined;
        setWindowState({ from: 0, end: nextEnd });
        const saved = anchor.current;
        const settle = () => {
          // Once the turns are in place the anchor is gone. If the load failed or added no turn, it must not block the next.
          window.setTimeout(() => { if (anchor.current === saved) anchor.current = undefined; }, 1000);
        };
        Promise.resolve(onLoadOlderRef.current()).then(settle, settle);
      }
    } else if (distanceFromBottom < 600 && !anchor.current && lastRef.current < built.current.length) {
      revealDown();
    }
    // The turn being read is the last one to start in the upper third, or the last of all at the bottom.
    const line = el.getBoundingClientRect().top + el.clientHeight / 3;
    const shown = [...el.querySelectorAll<HTMLElement>('[data-turn]')];
    const turn = shown.filter((t) => atBottom || t.getBoundingClientRect().top <= line).at(-1) ?? shown[0];
    setCurrent(turn && Number(turn.dataset.turn));
  }, []);

  const onScroll = useCallback(() => {
    const el = scroller.current;
    if (!el || el.clientHeight === 0) return;
    if (!scrollRaf.current) scrollRaf.current = requestAnimationFrame(measureScroll);
  }, [measureScroll]);

  useEffect(() => () => {
    if (scrollRaf.current) cancelAnimationFrame(scrollRaf.current);
    cancelAnimationFrame(glideRaf.current);
  }, []);

  /** Scrolls smoothly to a drawn turn or the end. It re-aims on every frame, as turns can change height or load on the way. */
  const glideTo = ({ key, instant, mark }: Goal) => {
    stopGlide();
    pinned.current = false;
    const still = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    let start: number | undefined;
    let done = 0;
    const step = (now: number) => {
      const el = scroller.current;
      const turn = el?.querySelector(`[data-turn="${key}"]`);
      if (!el || (!turn && key !== 'end') || el.clientHeight === 0) {
        glideRaf.current = 0;
        return;
      }
      start ??= now;
      const t = still || instant ? 1 : Math.min(1, (now - start) / GLIDE_MS);
      const eased = t < 0.5 ? 4 * t ** 3 : 1 - (2 - 2 * t) ** 3 / 2;
      const gap = turn ? parseFloat(getComputedStyle(turn).scrollMarginTop) || 0 : 0;
      const end = el.scrollHeight - el.clientHeight;
      const top = turn ? Math.min(el.scrollTop + turn.getBoundingClientRect().top - el.getBoundingClientRect().top - gap, end) : end;
      el.scrollTop += t === 1 ? top - el.scrollTop : (top - el.scrollTop) * ((eased - done) / (1 - done));
      done = eased;
      if (t < 1) {
        glideRaf.current = requestAnimationFrame(step);
      } else {
        glideRaf.current = 0;
        measureScroll();
        const marked = mark === 'question' ? turn?.firstElementChild : mark && turn;
        if (marked) flash(marked, still);
      }
    };
    if (still || instant) step(performance.now());
    else glideRaf.current = requestAnimationFrame(step);
  };

  // The reader's own scrolling takes over from a glide.
  const interruptGlide = () => {
    if (!glideRaf.current) return;
    stopGlide();
    onScroll();
  };

  const jumpTo = useCallback((to: Goal) => {
    const { key } = to;
    const list = built.current;
    if (key === 'end') {
      if (lastRef.current < list.length) {
        stopGlide();
        saveAnchor();
        goal.current = to;
        setWindowState({ from: list[Math.max(0, list.length - MAX_TURNS)].key, end: undefined });
      } else {
        glideTo(to);
      }
      return;
    }
    const index = list.findIndex((t) => t.key === key);
    if (index >= 0 && (index < firstRef.current || index >= lastRef.current)) {
      stopGlide();
      pinned.current = false;
      saveAnchor();
      goal.current = to;
      const nextFirst = Math.max(0, index - 5);
      const nextEnd = list.length - nextFirst > MAX_TURNS ? list[nextFirst + MAX_TURNS - 1]?.key : undefined;
      setWindowState({ from: list[nextFirst].key, end: nextEnd });
      return;
    }
    glideTo(to);
    // Everything these use is in refs, so the first render's copies stay good.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const jumpToQuestion = useCallback((key: number) => jumpTo({ key, mark: 'question' }), [jumpTo]);

  // Follow new output only while the reader is already at the bottom.
  useLayoutEffect(() => {
    if (!content.current) return;
    const ro = new ResizeObserver(() => {
      const el = scroller.current;
      if (!el || el.clientHeight === 0 || !viewActiveRef.current) return;
      const sh = el.scrollHeight;
      if (sh === lastScrollHeightRef.current) return;
      lastScrollHeightRef.current = sh;
      if (pinned.current) {
        toBottom();
        return;
      }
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

  // A search result scrolls into view in the chat on screen, and a chat that it opens starts there. Its turn may still
  // have to load. Each choice jumps once, not again on every later event.
  const focused = useRef<{ seq: number; instant: boolean; done: boolean } | undefined>(undefined);
  const wasActive = useRef(false);
  useLayoutEffect(() => {
    if (!focusSeq) {
      focused.current = undefined;
      return;
    }
    if (focused.current?.seq !== focusSeq) focused.current = { seq: focusSeq, instant: !wasActive.current, done: false };
    if (focused.current.done) return;
    const turn = turns.find((t) => t.key <= focusSeq && focusSeq <= t.endSeq);
    if (!turn) return;
    focused.current.done = true;
    jumpTo({ key: turn.key, instant: focused.current.instant, mark: turn.user?.seq === focusSeq ? 'question' : 'turn' });
  }, [focusSeq, turns, jumpTo]);
  useLayoutEffect(() => { wasActive.current = viewActive; }, [viewActive]);

  return (
    <Box sx={{ flex: 1, minHeight: 0, position: 'relative' }}>
      <Box ref={scroller} onScroll={onScroll} onWheel={interruptGlide} onTouchStart={interruptGlide} onPointerDown={interruptGlide} onKeyDown={interruptGlide} sx={{ height: '100%', overflow: 'auto', scrollbarColor: `${m3Tokens.outline} transparent` }}>
        <Stack ref={content} spacing={4} sx={{ maxWidth: 800, mx: 'auto', px: { xs: 2, sm: 3 }, pt: 2, pb: 4 }}>
          {loadingOlder && (
            <Box sx={{ display: 'flex', justifyContent: 'center', py: 1 }}>
              <Loader size={24} label="Loading earlier messages" />
            </Box>
          )}
          <SubagentsContext.Provider value={detail.children ?? NO_AGENTS}><MarkdownSession value={detail.session.id}>{turns.slice(first, last).map((t) => {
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
          })}</MarkdownSession></SubagentsContext.Provider>
          {pending && <UserMessage event={pending} sending />}
          {(thinking || detail.session.status === 'compacting') && (
            <Working label={(waited) => (detail.session.status === 'compacting' ? 'Summarizing earlier messages…' : waitingLabel(streaming, waited, detail.token_stats.total_tokens))} since={events[events.length - 1]?.created_at ?? detail.session.updated_at} />
          )}
        </Stack>
      </Box>
      <QuestionRail questions={questions} current={current} onJump={jumpToQuestion} />
      <Box sx={{ position: 'absolute', bottom: 12, right: 12, display: 'flex', justifyContent: 'flex-end', pointerEvents: 'none', zIndex: 2 }}>
        <Zoom in={showJump} unmountOnExit>
          <Fab
            size="small"
            aria-label="Jump to latest"
            onClick={() => jumpTo({ key: 'end' })}
            sx={{ pointerEvents: showJump ? 'auto' : 'none', width: 38, height: 38, borderRadius: '14px', boxShadow: 2, bgcolor: m3Tokens.secondaryContainer, color: m3Tokens.onSecondaryContainer, '&:hover': { bgcolor: m3Tokens.secondaryContainer }, '&:active': { borderRadius: '10px' } }}
          >
            <DownIcon fontSize="small" />
          </Fab>
        </Zoom>
      </Box>
    </Box>
  );
}
