import { useCallback, useMemo, useState } from 'react';
import { Box, Button, Stack, Typography } from '@mui/material';
import { api, type NewSession } from '../api';
import type { useSessions } from '../hooks/useSessions';
import type { Unsent } from '../lib/recovery';
import { activeEvents, currentTodos } from '../lib/turns';
import { segmented } from '../theme/m3';
import type { Attachment, Session, SessionEvent } from '../types';
import { ApprovalCard } from './ApprovalCard';
import { AsideCard, type AsideQuestion } from './AsideCard';
import { ChatView } from './ChatView';
import { Composer, type SendMode } from './Composer';
import { AgentsPanel, JobsPanel, TodoPanel } from './Dock';
import { FilesPanel } from './FilesPanel';
import { QueueTray } from './QueueTray';
import { SessionHeader } from './SessionHeader';
import type { SessionActions } from './SessionMenu';
import { SessionOptions, type Options } from './SessionOptions';
import { Emblem, Loader } from './Shapes';
import { useAppearance } from '../theme/appearance';
import { Backdrop } from './Backdrop';
import type { ChatActions } from './TurnView';

interface Props {
  sessionId: string | null;
  live: ReturnType<typeof useSessions>;
  models: string[];
  /** Display names (actual gateway model names) keyed by model alias. */
  modelLabels: Record<string, string>;
  /** Settings a new session starts with. */
  defaults: Options;
  /** Reasoning efforts of models known to accept only some, by alias. */
  effortLevels: Record<string, string[]>;
  showThinking: boolean;
  focusSeq?: number;
  isMobile: boolean;
  actions: SessionActions;
  onOpen: (id: string) => void;
  onInspect: (ev: SessionEvent) => void;
  onOpenDrawer: () => void;
  /** Runs an API call, reports failures, and returns whether it succeeded. */
  attempt: (fn: () => Promise<unknown>) => Promise<boolean>;
  onError: (e: unknown) => void;
}

const NO_EVENTS: SessionEvent[] = [];

export function ChatPage({ sessionId, live, models, modelLabels, defaults, effortLevels, showThinking, focusSeq, isMobile, actions, onOpen, onInspect, onOpenDrawer, attempt, onError }: Props) {
  const { sessions, detail, streaming, liveOutput, refreshDetail } = live;
  const [chosen, setChosen] = useState<Partial<Options>>({});
  const { backdrop } = useAppearance();
  const [filesOpen, setFilesOpen] = useState(false);
  const [aside, setAside] = useState<AsideQuestion | null>(null);
  const closeAside = useCallback(() => setAside(null), []);
  const all = detail?.events;
  const events = useMemo(() => (all ? activeEvents(all) : NO_EVENTS), [all]);
  const todos = useMemo(() => currentTodos(events), [events]);
  const session: Session | undefined = detail?.session;
  const id = session?.id;
  const readOnly = Boolean(session?.parent_id);
  const options: Options = session ?? { ...defaults, ...chosen };

  const send = (text: string, mode: SendMode, attachments: Attachment[]) => attempt(async () => {
    if (sessionId) {
      await api.sendMessage(sessionId, { text, mode, attachments });
      return;
    }
    // A session is created with its first message, so opening the start screen leaves no empty rows.
    const s = await api.createSession(options satisfies NewSession);
    onOpen(s.id);
    await api.sendMessage(s.id, { text, mode, attachments });
  });

  const ask = (question: string) => {
    if (!sessionId) {
      onError(new Error('/btw asks about a session. Send a first message to start one.'));
      return false;
    }
    setAside((prev) => ({ key: (prev?.key ?? 0) + 1, sessionId, question }));
    return true;
  };

  const change = (next: Partial<Options>) => (id
    ? attempt(async () => { await api.patchSession(id, next); await refreshDetail(); })
    : setChosen((c) => ({ ...c, ...next })));

  const chatActions = useMemo<ChatActions>(() => ({
    inspect: onInspect,
    openSession: onOpen,
    ...(id && !readOnly && {
      replace: (message: SessionEvent, text: string, model?: string) => attempt(async () => {
        if (model) await api.patchSession(id, { model_alias: model });
        await api.sendMessage(id, { text, mode: 'queue', attachments: message.payload.attachments, replace_seq: message.seq });
      }),
      resume: (model?: string) => attempt(async () => {
        if (model) await api.patchSession(id, { model_alias: model });
        await api.resumeSession(id);
      }),
      sendUnsent: (messages: Unsent[]) => attempt(async () => {
        for (const m of messages) await api.sendMessage(id, { text: m.text, mode: 'queue', attachments: m.attachments });
      }),
      branch: (seq: number) => attempt(async () => onOpen((await api.branch(id, seq)).id)),
    }),
  }), [attempt, id, onInspect, onOpen, readOnly]);

  const busy = Boolean(session && session.status !== 'idle');
  const approvals = detail?.approvals ?? [];
  const asker = detail?.children?.find((c) => c.id === approvals[0]?.session_id)?.title;
  const stop = (target: string) => attempt(() => api.stopSession(target));
  const recent = [...new Set([defaults.workspace_path, ...sessions.map((s) => s.workspace_path)])];

  const dock = (
    <Box sx={{ width: '100%', maxWidth: 848, mx: 'auto', px: { xs: 1.5, md: 3 }, pb: { xs: 1.5, md: 2.5 }, flexShrink: 0 }}>
      {detail && id && (
        <>
          <Box sx={{ ...segmented, '&:not(:empty)': { mb: 1 } }}>
            <AgentsPanel agents={detail.children ?? []} onOpen={onOpen} onStop={stop} />
            <JobsPanel jobs={detail.jobs ?? []} onKill={(jid) => attempt(() => api.killJob(id, jid))} />
            <TodoPanel todos={todos} />
            <QueueTray queue={detail.queue || []} running={busy} onSend={() => attempt(() => api.sendQueue(id))} onEdit={(qid, text) => attempt(() => api.editQueue(id, qid, text))} onDelete={(qid) => attempt(() => api.deleteQueue(id, qid))} />
          </Box>
          {approvals[0] && <ApprovalCard key={approvals[0].id} approval={approvals[0]} more={approvals.length - 1} asker={asker} onDecide={(d, note) => attempt(() => api.decide(approvals[0].id, d, note))} />}
        </>
      )}
      {aside && aside.sessionId === sessionId && <AsideCard key={aside.key} aside={aside} onClose={closeAside} />}
      {readOnly ? (
        <Stack direction="row" alignItems="center" justifyContent="center" spacing={2} sx={{ minHeight: 44 }}>
          <Typography variant="body2" color="text.secondary">This subagent reports to the main session.</Typography>
          {busy && id && <Button size="small" color="error" onClick={() => stop(id)}>Stop subagent</Button>}
        </Stack>
      ) : (
        <Composer
          key={sessionId ?? 'new'}
          busy={busy}
          onSend={send}
          onStop={() => sessionId && stop(sessionId)}
          onAside={ask}
          onError={onError}
          options={<SessionOptions options={options} models={models} modelLabels={modelLabels} effortLevels={detail && sessionId ? detail.effort_levels : effortLevels[options.model_alias]} folders={sessionId ? undefined : recent} onChange={change} />}
        />
      )}
    </Box>
  );

  const start = (
    <Stack justifyContent="center" sx={{ flex: 1, pb: 12 }}>
      <Stack alignItems="center" spacing={2.5} sx={{ mb: 4, px: 2 }}>
        <Emblem size={isMobile ? 96 : 128} />
        <Typography component="p" variant="h3" sx={{ textAlign: 'center', fontSize: { xs: 34, md: 46 } }}>What needs doing?</Typography>
      </Stack>
      {dock}
    </Stack>
  );

  return (
    <>
      <SessionHeader detail={detail} isMobile={isMobile} actions={actions} onOpenDrawer={onOpenDrawer} onOpenFiles={() => setFilesOpen(true)} onOpenParent={onOpen} />
      {!sessionId ? (backdrop === 'off' ? start : <Backdrop source={backdrop}>{start}</Backdrop>) : detail ? (
        <>
          <ChatView key={`${sessionId}-${focusSeq ?? ''}`} detail={detail} events={events} streaming={streaming} liveOutput={liveOutput} focusSeq={focusSeq} showThinking={showThinking} models={models} modelLabels={modelLabels} actions={chatActions} />
          {dock}
          <FilesPanel open={filesOpen} session={detail.session} onClose={() => setFilesOpen(false)} onError={onError} />
        </>
      ) : (
        <Box sx={{ flex: 1, display: 'grid', placeItems: 'center' }}><Loader label="Loading session" /></Box>
      )}
    </>
  );
}
