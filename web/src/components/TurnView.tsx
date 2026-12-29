import { Fragment, memo, useCallback, useEffect, useState } from 'react';
import type { Streaming } from '../hooks/useSessions';
import { Box, Button, ButtonBase, Collapse, Paper, Stack, Typography } from '@mui/material';
import ChevronIcon from '@mui/icons-material/ChevronRight';
import { useExperience } from '../lib/experience';
import { duration, shortPath, telemetryParts } from '../lib/format';
import { noticeText, type Unsent } from '../lib/recovery';
import type { Turn, TurnItem } from '../lib/turns';
import { m3Tokens, motion } from '../theme/m3';
import type { SessionEvent } from '../types';
import { ConfirmDialog } from './ConfirmDialog';
import { Markdown } from './Markdown';
import { MessageActions } from './MessageActions';
import { RecoveryCard } from './RecoveryCard';
import { SubagentStep } from './SubagentStep';
import { ThinkingRow } from './ThinkingRow';
import { ToolStepRow } from './ToolStepRow';
import { UserMessage } from './UserMessage';

/** What a person can do with the messages of a conversation. */
export interface ChatActions {
  inspect: (ev: SessionEvent) => void;
  openSession: (id: string) => void;
  /** Loads a session the reader is about to open. */
  preloadSession: (id: string) => void;
  /** Sends text in place of a user message; absent in transcripts that cannot be changed. */
  replace?: (message: SessionEvent, text: string, model?: string) => Promise<unknown>;
  /** Continues the last turn where it ended; absent where that is not possible. */
  resume?: (model?: string) => Promise<unknown>;
  /** Continues, and turns on continuing past the step limit; absent when that is already on. */
  alwaysContinue?: () => Promise<unknown>;
  sendUnsent?: (messages: Unsent[]) => Promise<unknown>;
  branch?: (seq: number) => void;
}

interface Props {
  turn: Turn;
  /** Only the last turn can be continued. */
  last: boolean;
  running: boolean;
  streaming?: Streaming;
  liveOutput: Record<string, string>;
  workspace: string;
  showThinking: boolean;
  models: string[];
  modelLabels?: Record<string, string>;
  focusSeq?: number;
  actions: ChatActions;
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
        <Paper sx={{ mt: 1, p: 2, borderRadius: 5, bgcolor: m3Tokens.surfaceContainerLow }}><Markdown text={event.payload?.content || ''} /></Paper>
      </Collapse>
    </Box>
  );
}

function Notice({ event, workspace }: { event: SessionEvent; workspace: string }) {
  const msg = event.kind === 'file/edit' ? `You edited ${shortPath(event.payload.path, workspace)}` : event.kind === 'file/undo' ? `You undid a change to ${shortPath(event.payload.path, workspace)}` : noticeText(event.payload?.message || '');
  return <Typography variant="caption" color="text.secondary" sx={{ display: 'block', textAlign: 'center', my: 1, overflowWrap: 'anywhere' }}>{msg}</Typography>;
}

type ItemsProps = Pick<Props, 'running' | 'liveOutput' | 'workspace' | 'showThinking' | 'actions'> & {
  items: TurnItem[];
  /** The event a recovery card already explains. */
  endingSeq?: number;
  /** Unsent messages are listed below the turn, so their notices are left out. */
  offerUnsent?: boolean;
};

function Items({ items: all, running, liveOutput, workspace, showThinking, actions, endingSeq, offerUnsent }: ItemsProps) {
  const items = showThinking ? all : all.filter((it) => it.type !== 'thinking');
  return (
    <Box>
      {items.map((it, i) => {
        if (it.type === 'tool') {
          const first = items[i - 1]?.type !== 'tool';
          const last = items[i + 1]?.type !== 'tool';
          const Row = it.name === 'subagent' ? SubagentStep : ToolStepRow;
          return (
            <Box key={it.call.seq} sx={{ position: 'relative', mt: first ? 0.5 : 0, mb: last ? 1 : 0 }}>
              {!(first && last) && (
                <Box aria-hidden sx={{ position: 'absolute', left: 12, width: '2px', top: first ? 19 : 0, bottom: last ? 'auto' : 0, height: last ? 19 : 'auto', bgcolor: m3Tokens.outlineVariant }} />
              )}
              <Row step={it} running={running} live={liveOutput[it.callId]} workspace={workspace} onInspect={actions.inspect} onOpenSession={actions.openSession} onPreloadSession={actions.preloadSession} />
            </Box>
          );
        }
        const ev = it.event;
        if (it.type === 'thinking') return <ThinkingRow key={`t${ev.seq}`} text={ev.payload.reasoning} />;
        if (it.type === 'text') return <Box key={ev.seq} sx={{ my: 1.5 }}><Markdown text={ev.payload.content} /></Box>;
        if (it.type === 'compaction') return <Compaction key={ev.seq} event={ev} />;
        if (it.type === 'interrupted') {
          return (
            <Fragment key={ev.seq}>
              {ev.payload?.partial_content && <Box sx={{ my: 1.5 }}><Markdown text={ev.payload.partial_content} /></Box>}
              {ev.seq !== endingSeq && ev.payload?.reason !== 'error' && <Typography variant="caption" color="text.secondary" sx={{ display: 'block', my: 1 }}>Stopped here</Typography>}
            </Fragment>
          );
        }
        if (ev.seq === endingSeq || (offerUnsent && ev.payload?.unsent)) return null;
        return <Notice key={ev.seq} event={ev} workspace={workspace} />;
      })}
    </Box>
  );
}

export const TurnView = memo(function TurnView({ turn, last, running, streaming, liveOutput, workspace, showThinking, models, modelLabels, focusSeq, actions }: Props) {
  const { isDeveloper } = useExperience();
  const { answer, user } = turn;
  const foldable = Boolean(answer) && turn.work.some((w) => w.type === 'tool');
  const [open, setOpen] = useState(false);
  const [retryConfirm, setRetryConfirm] = useState<{ model?: string } | null>(null);

  useEffect(() => {
    if (focusSeq && turn.work.some((w) => (w.type === 'tool' ? w.call.seq === focusSeq || w.result?.seq === focusSeq : w.event.seq === focusSeq))) setOpen(true);
  }, [focusSeq, turn]);

  const { replace, branch } = actions;
  // The callbacks stay the same between draws, so memoized rows below skip re-rendering while the answer streams.
  const typed = Boolean(user && (user.source === 'web' || user.source === 'discord'));
  const canRetry = Boolean(replace) && typed;
  const retry = useCallback((model?: string) => (user && replace ? replace(user, user.payload.content || '', model) : undefined), [user, replace]);
  const requestRetry = useCallback((model?: string) => setRetryConfirm({ model }), []);
  const onRetry = canRetry ? requestRetry : undefined;
  const startOver = useCallback(() => retry() ?? Promise.resolve(), [retry]);
  const replaceUser = useCallback((text: string) => (user && replace ? replace(user, text) : Promise.resolve()), [user, replace]);
  const onBranch = useCallback(() => { if (answer) branch?.(answer.seq); }, [answer, branch]);
  const ending = last && !running ? turn.ending : undefined;
  const offerUnsent = last && !running && Boolean(actions.sendUnsent) && turn.unsent.length > 0;
  const shared = { running, liveOutput, workspace, showThinking, actions, endingSeq: ending?.seq, offerUnsent };
  const answerText = [...turn.lead.map((it) => (it.type === 'tool' ? '' : it.type === 'interrupted' ? it.event.payload.partial_content : it.type === 'text' ? it.event.payload.content : '')), answer?.payload.content].filter(Boolean).join('\n');
  const stats = isDeveloper ? telemetryParts(answer?.telemetry) : [];

  return (
    <Box component="article" data-turn={turn.key} sx={{ scrollMarginTop: 16 }}>
      {user && <UserMessage event={user} onReplace={replace && replaceUser} />}

      {foldable ? (
        <>
          <ButtonBase
            onClick={() => setOpen(!open)}
            aria-expanded={open}
            sx={{ gap: 0.5, pr: 1.75, pl: 1, height: 34, mb: 1.5, borderRadius: '17px', color: 'text.secondary', bgcolor: m3Tokens.surfaceContainerLow, transition: `border-radius ${motion.fast}`, '&:hover, &.Mui-focusVisible': { bgcolor: m3Tokens.surfaceContainerHigh }, '&:active': { borderRadius: '10px' } }}
          >
            <ChevronIcon sx={{ fontSize: 18, transform: open ? 'rotate(90deg)' : 'none', transition: `transform ${motion.fast}` }} />
            <Typography variant="body2">
              Worked for {duration(turn.elapsedMs)}, {turn.toolCount} {turn.toolCount === 1 ? 'step' : 'steps'}
            </Typography>
          </ButtonBase>
          <Collapse in={open} unmountOnExit><Items items={turn.work} {...shared} /></Collapse>
        </>
      ) : (
        <Items items={turn.work} {...shared} />
      )}

      {turn.lead.length > 0 && <Items items={turn.lead} {...shared} />}
      {answer && (
        <Box sx={{ '&:hover .message-actions': { opacity: 1 } }}>
          <Markdown text={answer.payload.content} />
          <Box sx={{ mt: 0.75, ml: -0.75 }}>
            <MessageActions text={answerText} models={models} modelLabels={modelLabels} onRetry={running ? undefined : onRetry} onBranch={branch && onBranch}>
              {stats.length > 0 && (
                <ButtonBase
                  onClick={() => actions.inspect(answer)}
                  aria-label="Inspect this response"
                  sx={{ ml: 0.5, px: 1, py: 0.5, borderRadius: 2, color: 'text.secondary', '&:hover, &.Mui-focusVisible': { bgcolor: m3Tokens.surfaceContainer, color: 'text.primary' } }}
                >
                  <Typography variant="caption" sx={{ fontVariantNumeric: 'tabular-nums', textAlign: 'left' }}>{stats.join('  ·  ')}</Typography>
                </ButtonBase>
              )}
            </MessageActions>
          </Box>
        </Box>
      )}
      {turn.after.length > 0 && <Items items={turn.after} {...shared} />}
      {ending && (
        <RecoveryCard
          key={ending.seq}
          ending={ending}
          models={models}
          modelLabels={modelLabels}
          onContinue={actions.resume}
          onAlwaysContinue={actions.alwaysContinue}
          onStartOver={canRetry ? startOver : undefined}
        />
      )}
      {offerUnsent && (
        <Stack direction="row" alignItems="center" spacing={1.5} sx={{ my: 1.5, pl: 2, pr: 1, py: 0.75, borderRadius: 5, bgcolor: m3Tokens.surfaceContainerLow }}>
          <Typography variant="caption" color="text.secondary" sx={{ flexShrink: 0 }}>Not sent</Typography>
          <Box sx={{ flex: 1, minWidth: 0 }}>
            {turn.unsent.map((m, i) => <Typography key={i} variant="body2" noWrap>{m.text || m.attachments?.map((a) => a.name).join(', ')}</Typography>)}
          </Box>
          <Button size="small" onClick={() => actions.sendUnsent!(turn.unsent)} sx={{ flexShrink: 0 }}>{turn.unsent.length > 1 ? 'Send all' : 'Send now'}</Button>
        </Stack>
      )}
      {showThinking && streaming?.thinking && <ThinkingRow text={streaming.thinking} live={!streaming.text} />}
      {streaming?.text && <Box sx={{ my: 1.5 }}><Markdown text={streaming.text} streaming /></Box>}
      <ConfirmDialog
        open={Boolean(retryConfirm)}
        title="Try this again?"
        body="Replaces everything after this message. File changes stay."
        confirmLabel="Try again"
        onClose={() => setRetryConfirm(null)}
        onConfirm={() => {
          const target = retryConfirm;
          setRetryConfirm(null);
          if (target) void retry(target.model);
        }}
      />
    </Box>
  );
});
