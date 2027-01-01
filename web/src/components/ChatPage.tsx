import { Suspense, lazy, memo, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Box, Button, Chip, Stack, Typography, useMediaQuery } from '@mui/material';
import FolderOpenIcon from '@mui/icons-material/FolderOpenOutlined';
import { api, type NewSession } from '../api';
import type { useSessions } from '../hooks/useSessions';
import { usePending } from '../hooks/usePending';
import { useViewActive, ViewActiveContext } from '../hooks/useViewActive';
import { desktopUsage } from '../lib/desktop';
import { baseName, canOpenDocument, isMarkdownFile, lastDocument, namedFile, openerFor, sessionFiles, type OpenDocument } from '../lib/documents';
import { samePanel, savePanel, savedPanel, type Panel } from '../lib/panels';
import { lastPanelCall, panelPlugins } from '../lib/pluginPanels';
import { siteUsage } from '../lib/sites';
import { NEW_SESSION, appendDraft, readDraft, restoreDraft, writeDraft } from '../lib/drafts';
import type { Tip } from '../lib/tips';
import type { Unsent } from '../lib/recovery';
import { parseCommand } from '../lib/commands';
import { isWorking } from '../lib/projects';
import { activeEvents, currentTodos } from '../lib/turns';
import { m3Tokens, segmented } from '../theme/m3';
import type { Attachment, ConnectedDevice, LocalFolder, PluginSummary, Session, SessionDetail, SessionEvent } from '../types';
import { ApprovalCard } from './ApprovalCard';
import type { AsideQuestion } from './AsideCard';
import { CredentialCard } from './CredentialCard';
import { DesktopPanel, DesktopPill } from './DesktopPanel';
import { DocumentContext, DocumentPanel } from './DocumentPanel';
import { MarkdownPanel } from './MarkdownPanel';
import { PluginPanel } from './PluginPanel';
import { SitePanel } from './SitePanel';
import { QuestionCard } from './QuestionCard';
import { Composer, type SendMode } from './Composer';
import { AgentsPanel, GoalPanel, JobsPanel, TodoPanel } from './Dock';
import { LoadError } from './LoadError';
import { QueueTray } from './QueueTray';
import { SessionHeader } from './SessionHeader';
import type { SessionActions } from './SessionMenu';
import { SessionOptions, type Options } from './SessionOptions';
import { Emblem, Loader } from './Shapes';
import { StartOverview } from './StartOverview';
import { StartTips } from './StartTips';
import { useAppearance } from '../theme/appearance';
import { Backdrop } from './Backdrop';
import type { ChatActions } from './TurnView';

interface Props {
  sessionId: string | null;
  live: ReturnType<typeof useSessions>;
  models: string[];
  /** Display names (actual gateway model names) keyed by model alias. */
  modelLabels: Record<string, string>;
  /** The endpoint behind each alias, once there are several. */
  modelHints: Record<string, string>;
  /** Settings a new session starts with. */
  defaults: Options;
  /** Reasoning efforts of models known to accept only some, by alias. */
  effortLevels: Record<string, string[]>;
  showThinking: boolean;
  focusSeq?: number;
  /** A site to show beside its session, as chosen on the Sites page. */
  siteFocus?: { sessionId: string; siteId: string } | null;
  /** Computers can connect here, so the app for that is offered. */
  offerComputerApp: boolean;
  isMobile: boolean;
  actions: SessionActions;
  onOpen: (id: string) => void;
  onNew: () => void;
  onInspect: (ev: SessionEvent) => void;
  onOpenDrawer: () => void;
  /** Runs an API call, reports failures, and returns whether it succeeded. */
  attempt: (fn: () => Promise<unknown>) => Promise<boolean>;
  onError: (e: unknown) => void;
  /** The enabled desktop plugin, when available to show in the side panel or bottom sheet. */
  desktopPlugin?: PluginSummary;
  /** Some of these open kinds of files, or a panel of their own, beside the chat. */
  plugins: PluginSummary[];
  onOpenPlugin: (id: string) => void;
  onStartPluginChat: (prompt: string, title?: string) => void;
  onToast: (msg: string) => void;
  onPalette: () => void;
}

const loadChatView = () => import('./ChatView');
const ChatView = lazy(() => loadChatView().then((m) => ({ default: m.ChatView })));

const MAX_CACHED_SESSIONS = 4;
const ACTIVE_CHAT_SX = { display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0, minWidth: 0 } as const;
const HIDDEN_CHAT_SX = { display: 'none' } as const;

interface CachedChat {
  key: string;
  sessionId: string;
  focusSeq?: number;
  detail: SessionDetail;
  events: SessionEvent[];
}

interface CachedChatSlotProps {
  active: boolean;
  detail: SessionDetail;
  events: SessionEvent[];
  focusSeq?: number;
  showThinking: boolean;
  models: string[];
  modelLabels: Record<string, string>;
  actions: ChatActions;
  pending?: SessionEvent;
  loadingOlder: boolean;
  children: React.ReactNode;
}

/** Keeps a recently viewed ChatView mounted while hidden, and skips re-rendering on return if nothing changed. */
const CachedChatSlot = memo(
  function CachedChatSlot({ children }: CachedChatSlotProps) {
    return <>{children}</>;
  },
  (prev, next) => {
    if (!next.active) return true;
    return (
      prev.detail === next.detail &&
      prev.events === next.events &&
      prev.focusSeq === next.focusSeq &&
      prev.showThinking === next.showThinking &&
      prev.models === next.models &&
      prev.modelLabels === next.modelLabels &&
      prev.actions === next.actions &&
      prev.pending === next.pending &&
      prev.loadingOlder === next.loadingOlder
    );
  },
);
const AsideCard = lazy(() => import('./AsideCard').then((m) => ({ default: m.AsideCard })));
const FilesPanel = lazy(() => import('./FilesPanel').then((m) => ({ default: m.FilesPanel })));
const ComputerFoldersPanel = lazy(() => import('./ComputerFoldersPanel').then((m) => ({ default: m.ComputerFoldersPanel })));
const UserMessage = lazy(() => import('./UserMessage').then((m) => ({ default: m.UserMessage })));

function folderLabel(path: string): string {
  const parts = path.replace(/[\\/]+$/, '').split(/[\\/]/).filter(Boolean);
  return parts[parts.length - 1] || path;
}

const NO_EVENTS: SessionEvent[] = [];

export function ChatPage({ sessionId, live, models, modelLabels, modelHints, defaults, effortLevels, showThinking, focusSeq, siteFocus, offerComputerApp, isMobile, actions, onOpen, onNew, onInspect, onOpenDrawer, attempt, onError, desktopPlugin, plugins, onOpenPlugin, onStartPluginChat, onToast, onPalette }: Props) {
  const { sessions, approvals: asked, detail, loadError, refreshDetail, preload, settingsVersion, pluginsVersion } = live;
  const wideDesktop = useMediaQuery('(min-width:1200px)');
  const [chosen, setChosen] = useState<Partial<Options>>({});
  const { backdrop } = useAppearance();
  const [filesOpen, setFilesOpen] = useState(false);
  const [foldersOpen, setFoldersOpen] = useState(false);
  const [draftFolders, setDraftFolders] = useState<LocalFolder[]>([]);
  const [devices, setDevices] = useState<ConnectedDevice[]>([]);
  const [pickingFolder, setPickingFolder] = useState(false);
  const [dropActive, setDropActive] = useState(false);
  const dragDepthRef = useRef(0);
  const [desktopOpen, setDesktopOpen] = useState(false);
  const [siteOpen, setSiteOpen] = useState(false);
  const [shownDocument, setShownDocument] = useState<OpenDocument | null>(null);
  /** The plugin whose own panel is open. */
  const [shownPlugin, setShownPlugin] = useState<string | null>(null);
  /** What was last beside the chat, which the header's toggle opens again. */
  const [lastPanel, setLastPanel] = useState<Panel | null>(null);
  // The newest event that brought a document or a plugin's panel into view.
  const seenShown = useRef<{ sessionId: string | null; seq: number }>({ sessionId: null, seq: 0 });
  const [chosenSite, setChosenSite] = useState<string | null>(null);
  const siteFocusRef = useRef<typeof siteFocus>(null);
  const lastSeenDesktopRef = useRef<{ sessionId: string | null; seq: number }>({ sessionId: null, seq: 0 });
  const lastSeenSiteRef = useRef<{ sessionId: string | null; seq: number }>({ sessionId: null, seq: 0 });
  // The session that the panel state is about; behind sessionId for one render after a switch.
  const [panelSession, setPanelSession] = useState<string | null>(null);
  const returning = useRef(false);
  const isMobileRef = useRef(isMobile);
  isMobileRef.current = isMobile;
  const [aside, setAside] = useState<AsideQuestion | null>(null);
  const closeAside = useCallback(() => setAside(null), []);
  // Incremented when a start-page tip fills the composer, so it takes the cursor.
  const [focusTick, setFocusTick] = useState(0);
  const all = detail?.events;
  const events = useMemo(() => (all ? activeEvents(all) : NO_EVENTS), [all]);
  const desktop = useMemo(() => desktopUsage(events), [events]);
  const activeSite = useMemo(() => siteUsage(events), [events]);
  const activeDocument = useMemo(() => lastDocument(events, plugins), [events, plugins]);
  const activePanel = useMemo(() => lastPanelCall(events, plugins), [events, plugins]);
  const withPanel = useMemo(() => panelPlugins(plugins), [plugins]);
  const panelPlugin = withPanel.find((p) => p.id === shownPlugin);
  const panelCall = useMemo(() => (shownPlugin ? lastPanelCall(events, plugins, shownPlugin) : null), [events, plugins, shownPlugin]);
  const shownSite = chosenSite ?? activeSite.siteId;
  const todos = useMemo(() => currentTodos(events), [events]);
  const session: Session | undefined = detail?.session;
  const id = session?.id;
  const openFolders = sessionId ? (session?.local_folders ?? []) : draftFolders;
  const folderDevices = useMemo(() => devices.filter((d) => d.folders), [devices]);

  // Poll connected computers so folder opening works immediately when the desktop app connects.
  useEffect(() => {
    if (!offerComputerApp && openFolders.length === 0 && !foldersOpen) return;
    let disposed = false;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    async function poll() {
      try {
        const list = await api.devices();
        if (!disposed && !controller.signal.aborted) setDevices(list ?? []);
      } catch {
        // Ignore transient polling failures.
      } finally {
        if (!disposed && !controller.signal.aborted) {
          timer = setTimeout(() => void poll(), 4000);
        }
      }
    }
    const onFocus = () => { void poll(); };
    window.addEventListener('focus', onFocus);
    void poll();
    return () => {
      disposed = true;
      window.removeEventListener('focus', onFocus);
      controller.abort();
      if (timer !== undefined) clearTimeout(timer);
    };
  }, [offerComputerApp, openFolders.length, foldersOpen]);

  const pickComputerFolder = useCallback(async (deviceId: string) => {
    if (pickingFolder) return;
    setPickingFolder(true);
    try {
      const res = await api.pickDeviceFolder(deviceId);
      if (res.cancelled || !res.path || !res.client_id) return;
      const picked: LocalFolder = {
        client_id: res.client_id,
        computer_name: res.computer_name ?? '',
        path: res.path,
      };
      if (sessionId) {
        await api.addSessionFolder(sessionId, picked);
        await refreshDetail();
      } else {
        setDraftFolders((prev) => (prev.some((f) => f.client_id === picked.client_id && f.path === picked.path) ? prev : [...prev, picked]));
      }
      setFilesOpen(false);
      setFoldersOpen(true);
      onToast(`Opened ${folderLabel(picked.path)}`);
    } catch (e) {
      onError(e);
    } finally {
      setPickingFolder(false);
    }
  }, [pickingFolder, sessionId, refreshDetail, onToast, onError]);

  const removeComputerFolder = useCallback(async (folder: LocalFolder) => {
    if (sessionId) {
      await attempt(async () => {
        await api.removeSessionFolder(sessionId, folder);
        await refreshDetail();
      });
    } else {
      setDraftFolders((prev) => prev.filter((f) => !(f.client_id === folder.client_id && f.path === folder.path)));
    }
  }, [sessionId, attempt, refreshDetail]);

  const canShowDesktop = Boolean(desktopPlugin && desktop.used && id);

  useEffect(() => {
    // On a phone a panel covers the chat, so there it stays closed.
    const saved = sessionId ? savedPanel(sessionId) : undefined, panel = saved?.open && !isMobileRef.current ? saved.panel : null;
    returning.current = saved !== undefined;
    setPanelSession(sessionId);
    setDesktopOpen(panel?.kind === 'desktop');
    setSiteOpen(panel?.kind === 'site');
    setLastPanel(saved?.panel ?? null);
    setChosenSite(saved?.panel?.kind === 'site' ? saved.panel.siteId : null);
    setShownDocument(panel?.kind === 'document' ? panel.document : null);
    setShownPlugin(panel?.kind === 'plugin' ? panel.id : null);
    setFilesOpen(false);
    setFoldersOpen(false);
    // In a session seen before, only what happens from now on opens a panel.
    const seenIn = returning.current ? null : sessionId;
    lastSeenDesktopRef.current = { sessionId: seenIn, seq: 0 };
    lastSeenSiteRef.current = { sessionId: seenIn, seq: 0 };
  }, [sessionId]);

  useEffect(() => {
    if (!sessionId || panelSession !== sessionId) return;
    const panel: Panel | null = shownDocument ? { kind: 'document', document: shownDocument } : shownPlugin ? { kind: 'plugin', id: shownPlugin } : siteOpen ? { kind: 'site', siteId: chosenSite } : desktopOpen ? { kind: 'desktop' } : null;
    if (panel) setLastPanel((prev) => (samePanel(prev, panel) ? prev : panel));
    savePanel(sessionId, { panel: panel ?? lastPanel, open: Boolean(panel) });
  }, [sessionId, panelSession, shownDocument, shownPlugin, siteOpen, chosenSite, desktopOpen, lastPanel]);

  // Runs after the reset above, and once per choice, so that a panel closed since stays closed.
  useEffect(() => {
    if (!siteFocus || siteFocus.sessionId !== sessionId || siteFocusRef.current === siteFocus) return;
    siteFocusRef.current = siteFocus;
    setDesktopOpen(false);
    setChosenSite(siteFocus.siteId);
    setSiteOpen(true);
  }, [siteFocus, sessionId]);

  useEffect(() => {
    if (!detail || detail.session.id !== sessionId || !activeSite.siteId || activeSite.lastSeq === 0) return;
    const seen = lastSeenSiteRef.current;
    if (seen.sessionId !== sessionId) {
      lastSeenSiteRef.current = { sessionId, seq: activeSite.lastSeq };
      return;
    }
    if (activeSite.lastSeq > seen.seq) {
      lastSeenSiteRef.current = { sessionId, seq: activeSite.lastSeq };
      setChosenSite(null);
      if (!desktopPlugin || activeSite.lastSeq >= desktop.lastSeq) {
        setDesktopOpen(false);
        setSiteOpen(true);
      }
    }
  }, [detail, sessionId, activeSite.siteId, activeSite.lastSeq, desktopPlugin, desktop.lastSeq]);

  useEffect(() => {
    if (!desktopPlugin || !detail || detail.session.id !== sessionId) return;
    if (desktop.lastSeq === 0) return;
    const seen = lastSeenDesktopRef.current;
    if (seen.sessionId !== sessionId) {
      lastSeenDesktopRef.current = { sessionId, seq: desktop.lastSeq };
      if (!isMobile && !returning.current && desktop.active && desktop.lastSeq >= activeSite.lastSeq) {
        setSiteOpen(false);
        setDesktopOpen(true);
      }
      return;
    }
    if (desktop.lastSeq > seen.seq) {
      lastSeenDesktopRef.current = { sessionId, seq: desktop.lastSeq };
      if (!isMobile && desktop.lastSeq >= activeSite.lastSeq) {
        setSiteOpen(false);
        setDesktopOpen(true);
      }
    }
  }, [desktopPlugin, detail, sessionId, desktop.lastSeq, desktop.active, isMobile, activeSite.lastSeq]);

  const openDocument = useCallback((path: string, name = baseName(path)) => {
    setDesktopOpen(false);
    setSiteOpen(false);
    setFilesOpen(false);
    setShownPlugin(null);
    setShownDocument({ path, name });
  }, []);
  const openPluginPanel = useCallback((plugin: string) => {
    setDesktopOpen(false);
    setSiteOpen(false);
    setFilesOpen(false);
    setShownDocument(null);
    setShownPlugin(plugin);
  }, []);
  // As text, so that the messages render again only when there is another file.
  const files = useMemo(() => sessionFiles(events).join('\n'), [events]);
  const documents = useMemo(() => {
    const canOpen = (name: string) => canOpenDocument(plugins, name), known = files.split('\n').filter(canOpen);
    return { canOpen, open: openDocument, find: (name: string) => namedFile(known, name) };
  }, [plugins, openDocument, files]);
  const documentPlugin = shownDocument ? openerFor(plugins, shownDocument.name) : undefined;
  const documentIsMarkdown = Boolean(shownDocument && !documentPlugin && isMarkdownFile(shownDocument.name));

  // What the agent just made, changed, or opened comes into view, but nothing opens by itself on returning to a session.
  useEffect(() => {
    if (!detail || detail.session.id !== sessionId || plugins.length === 0) return;
    const seen = seenShown.current, documentSeq = activeDocument?.seq ?? 0, panelSeq = activePanel?.seq ?? 0;
    const seq = Math.max(documentSeq, panelSeq);
    seenShown.current = { sessionId, seq };
    if (seen.sessionId !== sessionId || seq <= seen.seq || isMobile) return;
    if (activePanel && panelSeq === seq) openPluginPanel(activePanel.plugin);
    else if (activeDocument) openDocument(activeDocument.path);
  }, [detail, sessionId, plugins, activeDocument, activePanel, isMobile, openDocument, openPluginPanel]);

  // One panel at a time: another that opens takes the place of the document or the plugin.
  useEffect(() => {
    if (!desktopOpen && !siteOpen) return;
    setShownDocument(null);
    setShownPlugin(null);
  }, [desktopOpen, siteOpen]);

  const canShow = (panel: Panel): boolean => {
    switch (panel.kind) {
      case 'document': return canOpenDocument(plugins, panel.document.name);
      case 'plugin': return withPanel.some((p) => p.id === panel.id);
      case 'site': return Boolean(panel.siteId ?? activeSite.siteId);
      case 'desktop': return canShowDesktop;
    }
  };
  const panelVisible = Boolean((shownDocument && (documentPlugin || documentIsMarkdown)) || panelPlugin || (siteOpen && shownSite) || (desktopOpen && canShowDesktop));
  // Without anything from before in this browser, it is what the agent last worked on.
  const reopenable = [
    lastPanel,
    ...([
      [activeDocument?.seq, activeDocument && { kind: 'document', document: { path: activeDocument.path, name: baseName(activeDocument.path) } }],
      [activePanel?.seq, activePanel && { kind: 'plugin', id: activePanel.plugin }],
      [activeSite.lastSeq, { kind: 'site', siteId: null }],
      [desktop.lastSeq, { kind: 'desktop' }],
    ] as [number | undefined, Panel | null][]).sort((a, b) => (b[0] ?? 0) - (a[0] ?? 0)).map(([, panel]) => panel),
  ].find((panel): panel is Panel => Boolean(panel && canShow(panel)));
  const togglePanel = () => {
    if (panelVisible) {
      setShownDocument(null);
      setShownPlugin(null);
      setSiteOpen(false);
      setDesktopOpen(false);
      return;
    }
    switch (reopenable?.kind) {
      case 'document': openDocument(reopenable.document.path, reopenable.document.name); break;
      case 'plugin': openPluginPanel(reopenable.id); break;
      case 'site': setDesktopOpen(false); setChosenSite(reopenable.siteId); setSiteOpen(true); break;
      case 'desktop': setSiteOpen(false); setDesktopOpen(true); break;
    }
  };
  const reopenName = reopenable?.kind === 'document' ? reopenable.document.name
    : reopenable?.kind === 'plugin' ? withPanel.find((p) => p.id === reopenable.id)?.name
    : reopenable?.kind === 'site' ? 'site preview' : 'desktop';

  // Warm the chat view chunk after first paint (or right away when opening a session).
  useEffect(() => {
    if (sessionId) {
      void loadChatView();
      return;
    }
    const id = window.setTimeout(() => { void loadChatView(); }, 1500);
    return () => clearTimeout(id);
  }, [sessionId]);

  // The prompt or tools may have changed on another page, or through a plugin or setting.
  const loadedRef = useRef(false);
  loadedRef.current = Boolean(detail);
  useEffect(() => { if (loadedRef.current) refreshDetail(); }, [refreshDetail, settingsVersion, pluginsVersion]);

  const readOnly = Boolean(session?.parent_id);
  const options: Options = session ?? { ...defaults, ...chosen };

  const busy = Boolean(session && session.status !== 'idle');
  const { pending, begin, visible } = usePending(sessionId, detail);

  const send = async (text: string, mode: SendMode, attachments: Attachment[]) => {
    const command = parseCommand(text);
    const goal = command?.name === 'goal' ? command.rest : undefined;
    const deliver = (to: string) => (goal !== undefined ? api.goal(to, goal, attachments) : api.sendMessage(to, { text, mode, attachments }));
    // The server words a goal itself, so only an ordinary message can be shown ahead of it.
    const message = goal === undefined ? begin(text, attachments, all?.[all.length - 1]?.seq ?? 0, busy && mode !== 'interrupt') : undefined;
    let target = sessionId;
    const sent = await attempt(async () => {
      if (!target) {
        if (goal && /^(pause|resume|clear)$/i.test(goal)) throw new Error('No goal is set yet. Type /goal and what to achieve.');
        // A session is created with its first message, so opening the start screen leaves no empty rows.
        const created = await api.createSession({
          ...options,
          ...(draftFolders.length > 0 ? { local_folders: draftFolders } : {}),
        } satisfies NewSession);
        target = created.id;
        setDraftFolders([]);
        message?.in(target);
        onOpen(target);
      }
      await deliver(target);
    });
    if (sent) {
      message?.taken();
      return;
    }
    // Where the session was already created, the message waits there to be sent again.
    restoreDraft(target ?? NEW_SESSION, { text, files: attachments });
    message?.failed();
  };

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
    preloadSession: preload,
    ...(id && !readOnly && {
      replace: (message: SessionEvent, text: string, model?: string) => attempt(async () => {
        if (model) await api.patchSession(id, { model_alias: model });
        await api.sendMessage(id, { text, mode: 'queue', attachments: message.payload.attachments, replace_seq: message.seq });
      }),
      resume: (model?: string) => attempt(async () => {
        if (model) await api.patchSession(id, { model_alias: model });
        await api.resumeSession(id);
      }),
      neverPause: () => attempt(async () => {
        await api.putSettings({ ...(await api.getSettings()).settings, step_check: 'off' });
        await api.resumeSession(id);
      }),
      sendUnsent: (messages: Unsent[]) => attempt(async () => {
        for (const m of messages) await api.sendMessage(id, { text: m.text, mode: 'queue', attachments: m.attachments });
      }),
      branch: (seq: number) => attempt(async () => onOpen((await api.branch(id, seq)).id)),
    }),
  }), [attempt, id, onInspect, onOpen, preload, readOnly]);

  const approvals = detail?.approvals ?? [];
  const asker = detail?.children?.find((c) => c.id === approvals[0]?.session_id)?.title;
  const hasPlanAnswer = useMemo(() => {
    if (session?.approval !== 'plan' || busy || approvals.length > 0 || readOnly) return false;
    for (let i = events.length - 1; i >= 0; i--) {
      const ev = events[i];
      if (ev.kind === 'user/message') return false;
      if (ev.kind === 'assistant/message' && ev.payload?.content && !ev.payload?.tool_calls?.length) return true;
    }
    return false;
  }, [session?.approval, busy, approvals.length, readOnly, events]);
  const approvePlan = (mode: 'full' | 'ask') => id && attempt(async () => {
    await api.patchSession(id, { approval: mode });
    await refreshDetail();
    await api.sendMessage(id, { text: 'Approved. Execute the plan.', mode: 'queue' });
  });
  const stop = (target: string) => attempt(() => api.stopSession(target));
  // A tip puts its prompt in the draft, after anything already typed; the user reviews and sends.
  const pickTip = (tip: Tip) => {
    appendDraft(NEW_SESSION, tip.prompt);
    setFocusTick((t) => t + 1);
  };
  const recent = [...new Set([defaults.workspace_path, ...sessions.map((s) => s.workspace_path)])];

  const dock = (
    <Box sx={{ width: '100%', maxWidth: 848, mx: 'auto', px: { xs: 1.5, md: 3 }, pb: { xs: 1.5, md: 2.5 }, flexShrink: 0 }}>
      {detail && id && (
        <>
          <Box sx={{ ...segmented, '&:not(:empty)': { mb: 1 } }}>
            <AgentsPanel agents={detail.children ?? []} onOpen={onOpen} onPreload={preload} onStop={stop} />
            <JobsPanel jobs={detail.jobs ?? []} onKill={(jid) => attempt(() => api.killJob(id, jid))} />
            <GoalPanel goal={detail.session.goal} onCommand={(command) => attempt(() => api.goal(id, command))} />
            <TodoPanel todos={todos} />
            <QueueTray key={id} queue={visible(detail.queue || [])} running={busy} sending={pending?.queued ? pending.text : undefined} onSend={() => attempt(() => api.sendQueue(id))} onInterrupt={(qid) => attempt(() => api.interruptQueue(id, qid))} onEdit={(qid, text) => attempt(() => api.editQueue(id, qid, text))} onDelete={(qid) => attempt(() => api.deleteQueue(id, qid))} />
          </Box>
          {approvals[0] && (
            approvals[0].credential ? (
              <CredentialCard
                key={approvals[0].id}
                approval={approvals[0]}
                more={approvals.length - 1}
                asker={asker}
                onSave={(values) => attempt(() => api.saveCredential(approvals[0].id, values))}
                onDecline={() => attempt(() => api.decide(approvals[0].id, 'deny'))}
              />
            ) : approvals[0].questions?.length ? (
              <QuestionCard
                key={approvals[0].id}
                approval={approvals[0]}
                more={approvals.length - 1}
                asker={asker}
                onAnswer={(answers) => attempt(() => api.decide(approvals[0].id, 'answer', '', answers))}
                onDismiss={() => attempt(() => api.decide(approvals[0].id, 'deny', ''))}
              />
            ) : (
              <ApprovalCard key={approvals[0].id} approval={approvals[0]} more={approvals.length - 1} asker={asker} onDecide={(d, note) => attempt(() => api.decide(approvals[0].id, d, note))} />
            )
          )}
          {hasPlanAnswer && (
            <Stack
              role="region"
              aria-label="Plan approval"
              direction={{ xs: 'column', sm: 'row' }}
              alignItems={{ xs: 'stretch', sm: 'center' }}
              gap={1}
              sx={{ mb: 1, px: 2, py: 1.25, borderRadius: 4, bgcolor: m3Tokens.surfaceContainer, border: `1px solid ${m3Tokens.outlineVariant}` }}
            >
              <Typography variant="body2" color="text.secondary" sx={{ flex: 1 }}>
                Plan mode — reply below to refine the plan, or approve to start executing.
              </Typography>
              <Stack direction="row" spacing={1} sx={{ flexShrink: 0 }}>
                <Button size="small" variant="outlined" color="inherit" onClick={() => approvePlan('ask')}>Approve (Ask first)</Button>
                <Button size="small" variant="contained" onClick={() => approvePlan('full')}>Approve &amp; execute</Button>
              </Stack>
            </Stack>
          )}
        </>
      )}
      {isMobile && canShowDesktop && !desktopOpen && (
        <DesktopPill active={desktop.active} open={desktopOpen} onClick={() => setDesktopOpen(true)} />
      )}
      {aside && aside.sessionId === sessionId && (
        <Suspense fallback={null}><AsideCard key={aside.key} aside={aside} onClose={closeAside} /></Suspense>
      )}
      {readOnly ? (
        <Stack direction="row" alignItems="center" justifyContent="center" spacing={2} sx={{ minHeight: 44 }}>
          <Typography variant="body2" color="text.secondary">This subagent reports to the main session.</Typography>
          {busy && id && <Button size="small" color="error" onClick={() => stop(id)}>Stop subagent</Button>}
        </Stack>
      ) : (
        <>
          {openFolders.length > 0 && (
            <Stack direction="row" flexWrap="wrap" gap={0.75} sx={{ mb: 1, px: 0.5 }}>
              {openFolders.map((f) => {
                const online = devices.some((d) => d.client_id && d.client_id === f.client_id);
                return (
                  <Chip
                    key={`${f.client_id}:${f.path}`}
                    size="small"
                    icon={<FolderOpenIcon />}
                    label={`${folderLabel(f.path)} · ${f.computer_name || 'your computer'}${online ? '' : ' (offline)'}`}
                    title={`On your computer (${f.computer_name || 'desktop app'}): ${f.path}${online ? '' : ' — currently offline'}`}
                    color={online ? 'primary' : 'default'}
                    variant="outlined"
                    onClick={() => { setFilesOpen(false); setFoldersOpen(true); }}
                    onDelete={() => void removeComputerFolder(f)}
                  />
                );
              })}
            </Stack>
          )}
          <Composer
            key={sessionId ?? NEW_SESSION}
            draftId={sessionId ?? NEW_SESSION}
            busy={busy}
            locked={!sessionId && Boolean(pending)}
            focusTick={focusTick}
            onSend={send}
            onStop={() => sessionId && stop(sessionId)}
            onAside={ask}
            onError={onError}
            options={<SessionOptions sessionId={sessionId} offerComputerApp={offerComputerApp && !isMobile} folderDevices={folderDevices} onPickComputerFolder={(did) => void pickComputerFolder(did)} options={options} models={models} modelLabels={modelLabels} modelHints={modelHints} effortLevels={detail && sessionId ? detail.effort_levels : effortLevels[options.model_alias]} folders={sessionId ? undefined : recent} onChange={change} />}
          />
        </>
      )}
    </Box>
  );

  const hasRunning = sessions.some(isWorking);

  const start = (
    <Stack sx={{ flex: 1, minHeight: 0, overflow: 'auto', '&::before, &::after': { content: '""', flex: '1 0 24px' }, '& > *': { flexShrink: 0 } }}>
      <Stack alignItems="center" spacing={2.5} sx={{ mb: 4, px: 2 }}>
        <Emblem size={isMobile ? 96 : 128} />
        <Typography component="p" variant="h3" sx={{ textAlign: 'center', fontSize: { xs: 34, md: 46 } }}>What needs doing?</Typography>
      </Stack>
      {dock}
      {!hasRunning && <StartTips onPick={pickTip} />}
      <StartOverview sessions={sessions} approvals={asked} folder={options.workspace_path} onOpen={onOpen} onFolder={(workspace_path) => change({ workspace_path })} />
    </Stack>
  );

  // The first message of a session, from the moment it is sent until the session has loaded.
  const opening = pending && (
    <>
      <Box sx={{ flex: 1, minHeight: 0, overflow: 'auto' }}>
        <Box sx={{ maxWidth: 800, mx: 'auto', px: { xs: 2, sm: 3 }, pt: 2 }}>
          <Suspense fallback={null}><UserMessage event={pending.event} sending /></Suspense>
        </Box>
      </Box>
      {dock}
    </>
  );

  const viewActive = useViewActive();
  const cachedChatsRef = useRef<CachedChat[]>([]);
  const cachedOrderRef = useRef<string[]>([]);
  const activeChatKey = sessionId ?? '';
  const showingChat = Boolean(sessionId && detail && detail.session.id === sessionId);
  if (showingChat && detail) {
    const idx = cachedChatsRef.current.findIndex((c) => c.key === activeChatKey);
    const entry: CachedChat = { key: activeChatKey, sessionId: sessionId!, focusSeq, detail, events };
    if (idx >= 0) {
      cachedChatsRef.current[idx] = entry;
    } else {
      cachedChatsRef.current = [...cachedChatsRef.current, entry];
    }
    const order = cachedOrderRef.current.filter((k) => k !== activeChatKey);
    order.push(activeChatKey);
    while (order.length > MAX_CACHED_SESSIONS) {
      const oldest = order.shift()!;
      cachedChatsRef.current = cachedChatsRef.current.filter((c) => c.key !== oldest);
    }
    cachedOrderRef.current = order;
  }
  const desktopPanel = canShowDesktop && desktopPlugin ? (
    <DesktopPanel
      open={desktopOpen}
      isMobile={isMobile}
      docked={wideDesktop}
      plugin={desktopPlugin}
      onClose={() => setDesktopOpen(false)}
      onExpand={() => { setDesktopOpen(false); onOpenPlugin(desktopPlugin.id); }}
      onStartChat={onStartPluginChat}
      onToast={onToast}
      onPalette={onPalette}
      onError={onError}
    />
  ) : null;

  const handleWindowDrop = async (e: React.DragEvent) => {
    dragDepthRef.current = 0;
    setDropActive(false);
    const dropped = [...(e.dataTransfer?.files ?? [])];
    if (!dropped.length) return;
    e.preventDefault();
    const targetDraft = sessionId ?? NEW_SESSION;
    for (const file of dropped) {
      try {
        const saved = await api.upload(file);
        const cur = readDraft(targetDraft);
        writeDraft(targetDraft, { ...cur, files: [...cur.files, saved] });
      } catch (err) {
        onError(err);
      }
    }
    onToast(dropped.length === 1 ? `Attached ${dropped[0].name}` : `Attached ${dropped.length} files`);
  };

  return (
    <DocumentContext.Provider value={documents}>
    <Stack direction="row" sx={{ flex: 1, minHeight: 0, minWidth: 0, overflow: 'hidden' }}>
      <Stack
        onDragEnter={(e) => {
          if (!e.dataTransfer?.types?.includes('Files')) return;
          dragDepthRef.current++;
          setDropActive(true);
        }}
        onDragOver={(e) => {
          if (!e.dataTransfer?.types?.includes('Files')) return;
          e.preventDefault();
        }}
        onDragLeave={() => {
          dragDepthRef.current = Math.max(0, dragDepthRef.current - 1);
          if (dragDepthRef.current === 0) setDropActive(false);
        }}
        onDrop={(e) => void handleWindowDrop(e)}
        sx={{ flex: 1, minHeight: 0, minWidth: 0, overflow: 'hidden', position: 'relative' }}
      >
        {dropActive && (
          <Box
            role="status"
            aria-label="Drop files to attach"
            sx={{
              position: 'absolute',
              inset: 12,
              zIndex: 50,
              display: 'grid',
              placeItems: 'center',
              borderRadius: 4,
              border: `2px dashed ${m3Tokens.primary}`,
              bgcolor: `color-mix(in srgb, ${m3Tokens.primaryContainer} 82%, transparent)`,
              color: m3Tokens.onPrimaryContainer,
              pointerEvents: 'none',
            }}
          >
            <Typography variant="h6" sx={{ fontWeight: 650 }}>Drop files to attach</Typography>
          </Box>
        )}
        <SessionHeader
          detail={detail}
          title={sessionId ? sessions.find((s) => s.id === sessionId)?.title ?? '' : 'New session'}
          isMobile={isMobile}
          actions={actions}
          onOpenDrawer={onOpenDrawer}
          onOpenFiles={() => { setFoldersOpen(false); setFilesOpen(true); }}
          onOpenComputerFolders={(folderDevices.length > 0 || openFolders.length > 0) ? () => { setFilesOpen(false); setFoldersOpen(true); } : undefined}
          computerFolderCount={openFolders.length}
          onOpenParent={onOpen}
          onToggleDesktop={canShowDesktop ? () => { setSiteOpen(false); setDesktopOpen((v) => !v); } : undefined}
          desktopOpen={desktopOpen}
          desktopActive={desktop.active}
          onToggleSite={shownSite ? () => { setDesktopOpen(false); setSiteOpen((v) => !v); } : undefined}
          siteOpen={siteOpen}
          sidePanel={id === sessionId && panelSession === sessionId && (panelVisible || reopenable) ? { open: panelVisible, name: reopenName ?? '', toggle: togglePanel } : undefined}
          panels={withPanel}
          openPanel={panelPlugin?.id}
          onTogglePanel={(plugin) => (plugin === panelPlugin?.id ? setShownPlugin(null) : openPluginPanel(plugin))}
        />
        {!showingChat && !loadError && opening ? opening : null}
        {!sessionId && !opening ? (backdrop === 'off' ? start : <Backdrop source={backdrop}>{start}</Backdrop>) : null}
        {sessionId && !showingChat && !loadError && !opening ? (
          <Box sx={{ flex: 1, display: 'grid', placeItems: 'center' }}><Loader label="Loading session" /></Box>
        ) : null}
        {sessionId && !showingChat && loadError ? (
          <LoadError error={loadError} onRetry={refreshDetail} onNew={onNew} />
        ) : null}
        {showingChat && detail?.header_outdated && (
          <Box sx={{ width: '100%', maxWidth: 848, mx: 'auto', px: { xs: 1.5, md: 3 }, pb: 1, flexShrink: 0 }}>
            <Stack role="status" direction="row" alignItems="center" spacing={2} sx={{ px: 2, py: 1, borderRadius: 3, bgcolor: m3Tokens.primaryContainer, color: m3Tokens.onPrimaryContainer }}>
              <Typography variant="body2" sx={{ flex: 1 }}>This session still uses an older prompt or tool set.</Typography>
              <Button size="small" color="inherit" onClick={() => actions.reloadTools(detail.session)}>Reload</Button>
            </Stack>
          </Box>
        )}
        <Box sx={showingChat ? ACTIVE_CHAT_SX : HIDDEN_CHAT_SX}>
          {cachedChatsRef.current.map((entry) => {
            const isCurrent = showingChat && entry.key === activeChatKey;
            const d = isCurrent ? detail! : entry.detail;
            const evs = isCurrent ? events : entry.events;
            const curPending = isCurrent && pending && !pending.queued ? pending.event : undefined;
            const curLoadingOlder = isCurrent ? live.loadingOlder : false;
            return (
              <Box key={entry.key} sx={isCurrent ? ACTIVE_CHAT_SX : HIDDEN_CHAT_SX}>
                <ViewActiveContext.Provider value={viewActive && isCurrent}>
                  <CachedChatSlot
                    active={isCurrent}
                    detail={d}
                    events={evs}
                    focusSeq={entry.focusSeq}
                    showThinking={showThinking}
                    models={models}
                    modelLabels={modelLabels}
                    actions={chatActions}
                    pending={curPending}
                    loadingOlder={curLoadingOlder}
                  >
                    <Suspense fallback={<Box sx={{ flex: 1, display: 'grid', placeItems: 'center' }}><Loader label="Loading session" /></Box>}>
                      <ChatView
                        detail={d}
                        events={evs}
                        live={live.live}
                        focusSeq={entry.focusSeq}
                        showThinking={showThinking}
                        models={models}
                        modelLabels={modelLabels}
                        actions={chatActions}
                        pending={curPending}
                        loadingOlder={curLoadingOlder}
                        onLoadOlder={isCurrent ? live.loadOlder : undefined}
                      />
                    </Suspense>
                  </CachedChatSlot>
                </ViewActiveContext.Provider>
              </Box>
            );
          })}
        </Box>
        {showingChat && dock}
        {showingChat && detail && filesOpen && (
          <Suspense fallback={null}><FilesPanel key={detail.session.id} open={filesOpen} session={detail.session} onClose={() => setFilesOpen(false)} onError={onError} /></Suspense>
        )}
        {foldersOpen && (
          <Suspense fallback={null}>
            <ComputerFoldersPanel
              open={foldersOpen}
              folders={openFolders}
              devices={devices}
              picking={pickingFolder}
              onClose={() => setFoldersOpen(false)}
              onPickFolder={(did) => void pickComputerFolder(did)}
              onRemoveFolder={(f) => void removeComputerFolder(f)}
              onAsk={(prompt) => {
                appendDraft(sessionId ?? NEW_SESSION, prompt);
                setFocusTick((t) => t + 1);
                if (isMobile) setFoldersOpen(false);
              }}
            />
          </Suspense>
        )}
      </Stack>
      {desktopPanel}
      {sessionId && shownDocument && documentIsMarkdown && (
        <MarkdownPanel
          open
          isMobile={isMobile}
          docked={wideDesktop}
          sessionId={sessionId}
          document={shownDocument}
          tick={all?.[all.length - 1]?.seq ?? 0}
          onClose={() => setShownDocument(null)}
          onToast={onToast}
        />
      )}
      {sessionId && shownDocument && documentPlugin && (
        <DocumentPanel
          open
          isMobile={isMobile}
          docked={wideDesktop}
          sessionId={sessionId}
          document={shownDocument}
          plugin={documentPlugin}
          tick={all?.[all.length - 1]?.seq ?? 0}
          onAsk={readOnly ? undefined : (text) => {
            appendDraft(sessionId, text);
            setFocusTick((t) => t + 1);
            if (!wideDesktop) setShownDocument(null);
          }}
          onClose={() => setShownDocument(null)}
          onStartChat={onStartPluginChat}
          onToast={onToast}
          onPalette={onPalette}
          onError={onError}
        />
      )}
      {sessionId && id === sessionId && panelPlugin && (
        <PluginPanel
          isMobile={isMobile}
          docked={wideDesktop}
          sessionId={sessionId}
          plugin={panelPlugin}
          call={panelCall}
          tick={all?.[all.length - 1]?.seq ?? 0}
          onAsk={readOnly ? undefined : (text) => {
            appendDraft(sessionId, text);
            setFocusTick((t) => t + 1);
            if (!wideDesktop) setShownPlugin(null);
          }}
          onClose={() => setShownPlugin(null)}
          onExpand={() => { setShownPlugin(null); onOpenPlugin(panelPlugin.id); }}
          onStartChat={onStartPluginChat}
          onToast={onToast}
          onPalette={onPalette}
          onError={onError}
        />
      )}
      {shownSite && (
        <SitePanel
          open={siteOpen}
          isMobile={isMobile}
          docked={wideDesktop}
          siteId={shownSite}
          version={live.sitesVersion}
          onAsk={readOnly ? undefined : (prompt) => {
            appendDraft(sessionId ?? NEW_SESSION, prompt);
            setFocusTick((t) => t + 1);
            if (!wideDesktop) setSiteOpen(false);
          }}
          onClose={() => setSiteOpen(false)}
          onToast={onToast}
          onError={onError}
        />
      )}
    </Stack>
    </DocumentContext.Provider>
  );
}
