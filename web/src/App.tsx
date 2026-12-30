import { activeEvents } from './lib/turns';
import { findDesktopPlugin } from './lib/desktop';
import { GroupDraft } from './components/GroupDraft';
import { TeamWelcome } from './components/TeamWelcome';
import { Suspense, lazy, memo, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, Drawer, Snackbar, Stack, TextField, Typography, useMediaQuery } from '@mui/material';
import { api, type BootstrapResponse, type UpdateStatus, UnauthorizedError } from './api';
import { modelChoices } from './lib/models';
import { waitingOnUser } from './lib/projects';
import type { SettingsResponse, SettingsSectionTitle } from './lib/settings';
import { NEW_SESSION, appendDraft, clearDraft } from './lib/drafts';
import { applyServerAppearance, setAppearanceSaver, toServerAppearance, useColors } from './theme/appearance';
import { m3Tokens, useScheme } from './theme/m3';
import type { Notice, PluginSummary, Session, SessionEvent } from './types';
import { useSessions } from './hooks/useSessions';
import { useAttention } from './hooks/useAttention';
import { useNotices } from './hooks/useNotices';
import { useInstallPrompt } from './hooks/useInstallPrompt';
import { acceptsComputers, signInToken } from './lib/desktopApp';
import { ViewActiveContext } from './hooks/useViewActive';
import { useRoute } from './hooks/useRoute';
import { useCommands } from './hooks/useCommands';
import { NavRail, BottomBar, DESTINATIONS } from './components/NavRail';
import { SessionList } from './components/SessionList';
import { ResizeHandle, useSidebarWidth } from './components/ResizeHandle';
import { SESSION_SIDEBAR_DEFAULT, SESSION_SIDEBAR_KEY, SESSION_SIDEBAR_MAX, SESSION_SIDEBAR_MIN } from './lib/sidebarWidth';
import type { SessionActions } from './components/SessionMenu';
import { ChatPage } from './components/ChatPage';
import { NoticePanel } from './components/NoticePanel';
import { AuthDialog } from './components/AuthDialog';
import { ConfirmDialog } from './components/ConfirmDialog';
import { ErrorBoundary } from './components/ErrorBoundary';
import { Loader } from './components/Shapes';

const TasksView = lazy(() => import('./components/TasksView').then((m) => ({ default: m.TasksView })));
const PeersView = lazy(() => import('./components/PeersView').then((m) => ({ default: m.PeersView })));
const SitesView = lazy(() => import('./components/SitesView').then((m) => ({ default: m.SitesView })));
const UsageView = lazy(() => import('./components/UsageView').then((m) => ({ default: m.UsageView })));
const WikiView = lazy(() => import('./components/WikiView').then((m) => ({ default: m.WikiView })));
const ConfigView = lazy(() => import('./components/ConfigView').then((m) => ({ default: m.ConfigView })));
const SettingsView = lazy(() => import('./components/SettingsView').then((m) => ({ default: m.SettingsView })));
const SetupPage = lazy(() => import('./components/SetupPage').then((m) => ({ default: m.SetupPage })));
const PluginView = lazy(() => import('./components/PluginView').then((m) => ({ default: m.PluginView })));
const TurnInspector = lazy(() => import('./components/TurnInspector').then((m) => ({ default: m.TurnInspector })));
const CommandPalette = lazy(() => import('./components/CommandPalette').then((m) => ({ default: m.CommandPalette })));

function ViewFallback() {
  return (
    <Box sx={{ flex: 1, display: 'grid', placeItems: 'center' }}>
      <Loader size={48} />
    </Box>
  );
}

const MAX_CACHED_PLUGINS = 4;

const ACTIVE_VIEW_SX = { display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0, minWidth: 0 } as const;
const HIDDEN_VIEW_SX = { display: 'none' } as const;

/** Skips re-rendering cached views while hidden so switching pages stays fast. */
const CachedView = memo(
  function CachedView({ children }: { active: boolean; freezeOnHide?: boolean; children: ReactNode }) {
    return <>{children}</>;
  },
  (prev, next) => {
    if (!prev.active && !next.active) return true;
    if (next.freezeOnHide && prev.active && !next.active) return true;
    return false;
  },
);

/** Keeps a cached view mounted while fully removing hidden views from layout and paint. */
function ViewSlot({ active, freezeOnHide, children }: { active: boolean; freezeOnHide?: boolean; children: ReactNode }) {
  return (
    <Box sx={active ? ACTIVE_VIEW_SX : HIDDEN_VIEW_SX}>
      <ViewActiveContext.Provider value={active}>
        <CachedView active={active} freezeOnHide={freezeOnHide}>
          {children}
        </CachedView>
      </ViewActiveContext.Provider>
    </Box>
  );
}

// The desktop app opens Chaski with the token in the address. It must not stay there.
const appToken = signInToken(location.hash);
if (appToken) history.replaceState(null, '', location.pathname);
// If the token is wrong, the usual sign-in follows.
const appSignIn: Promise<unknown> = appToken ? api.login(appToken).catch(() => undefined) : Promise.resolve();

export function App() {
  const isMobile = useMediaQuery('(max-width:900px)');
  const install = useInstallPrompt();
  const [viewportHeight, setViewportHeight] = useState<number | null>(null);
  useEffect(() => {
    const vv = window.visualViewport;
    if (!vv) return;
    const sync = () => {
      // Only override 100dvh when the visual viewport is meaningfully shorter (e.g. mobile OSK open).
      setViewportHeight(vv.height < window.innerHeight - 80 ? vv.height : null);
    };
    vv.addEventListener('resize', sync);
    vv.addEventListener('scroll', sync);
    sync();
    return () => {
      vv.removeEventListener('resize', sync);
      vv.removeEventListener('scroll', sync);
    };
  }, []);
  const { view, sessionId, pluginId, navigate } = useRoute();
  const canvas = useColors()[useScheme()].canvas;
  const [auth, setAuth] = useState<'checking' | 'locked' | 'ready'>('checking');
  const [authRequired, setAuthRequired] = useState(false);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [showArchived, setShowArchived] = useState(false);
  const [config, setConfig] = useState<SettingsResponse | null>(null);
  const [plugins, setPlugins] = useState<PluginSummary[]>([]);
  const [boot, setBoot] = useState<BootstrapResponse | null>(null);
  const bootConfigRef = useRef(false);
  const bootPluginsRef = useRef(false);
  const bootPeersRef = useRef(false);
  const bootUpdatesRef = useRef<UpdateStatus | undefined>(undefined);
  const [focus, setFocus] = useState<{ id: string; seq: number; inspect?: boolean } | null>(null);
  const [inspect, setInspect] = useState<SessionEvent | null>(null);
  const [deleting, setDeleting] = useState<Session | null>(null);
  const [renaming, setRenaming] = useState<{ session: Session; title: string } | null>(null);
  const [toast, setToast] = useState('');
  const [undoNotice, setUndoNotice] = useState<Notice | null>(null);
  const [settingsFocus, setSettingsFocus] = useState<{ section: SettingsSectionTitle; key: number } | undefined>();
  const settingsFocusKey = useRef(0);
  const openSetting = useCallback((section: SettingsSectionTitle) => {
    settingsFocusKey.current += 1;
    setSettingsFocus({ section, key: settingsFocusKey.current });
    navigate('settings');
  }, [navigate]);

  const onError = useCallback((e: unknown) => {
    if (e instanceof UnauthorizedError) setAuth('locked');
    else setToast(e instanceof Error ? e.message : 'Something went wrong');
  }, []);

  const initialSessions = useMemo(
    () => (boot?.sessions ? { sessions: boot.sessions, approvals: boot.approvals ?? [] } : null),
    [boot],
  );
  const live = useSessions(auth === 'ready', sessionId, showArchived, onError, initialSessions, focus?.id === sessionId ? focus.seq : undefined);
  const { sessions, approvals, loaded, detail, connected, refreshSessions, refreshDetail, deleteSession } = live;

  const { notices, unread, refresh: refreshNotices, markRead, dismiss: dismissNotices, restore: restoreNotices } = useNotices(auth === 'ready', live.noticesVersion, view === 'chat' ? sessionId : null, onError, boot?.notices ?? null);

  const activeSession = view === 'chat' && sessionId
    ? (detail?.session.id === sessionId ? detail.session : sessions.find((s) => s.id === sessionId))
    : null;
  const activePlugin = view === 'plugin' && pluginId ? plugins.find((p) => p.id === pluginId) : null;
  const place = view === 'chat'
    ? (activeSession?.title || 'Sessions')
    : view === 'plugin'
      ? (activePlugin?.nav || activePlugin?.name || 'Plugin')
      : (DESTINATIONS.find((d) => d.view === view)?.label ?? '');
  useAttention(approvals, loaded, place, unread);
  // Approvals also cover sessions that are not listed, such as archived ones.
  const needsAttention = approvals.length > 0 || sessions.some(waitingOnUser(approvals));
  const [bell, setBell] = useState<HTMLElement | null>(null);
  const openNotices = (anchor: HTMLElement) => {
    setBell(anchor);
    refreshNotices(); // sessions may have been renamed since
  };

  useEffect(() => {
    let timer: number | undefined;
    let closed = false;
    const check = () => appSignIn.then(() => api.bootstrap()).then(
      (b) => {
        if (closed) return;
        setAuthRequired(b.auth.required);
        if (b.auth.required && !b.auth.authorized) {
          setAuth('locked');
          return;
        }
        if (b.settings) {
          bootConfigRef.current = true;
          setConfig(b.settings);
        }
        if (b.plugins) {
          bootPluginsRef.current = true;
          setPlugins(b.plugins);
        }
        if (b.groups_unread !== undefined) {
          bootPeersRef.current = true;
          setGroupsUnread(b.groups_unread);
        }
        if (b.updates) {
          bootUpdatesRef.current = b.updates;
          setUpdates(b.updates);
        }
        setBoot(b);
        setAuth('ready');
      },
      () => {
        if (closed) return;
        setToast('Chaski cannot be reached. Trying again…');
        timer = window.setTimeout(check, 3000);
      },
    );
    check();
    return () => { closed = true; clearTimeout(timer); };
  }, []);

  useEffect(() => {
    if (auth !== 'ready') return;
    let timer: number | undefined;
    setAppearanceSaver((next) => {
      window.clearTimeout(timer);
      timer = window.setTimeout(() => {
        void api.patchSettings({ appearance: toServerAppearance(next) }).catch(() => { /* local copy stays applied */ });
      }, 150);
    });
    return () => {
      window.clearTimeout(timer);
      setAppearanceSaver(null);
    };
  }, [auth]);

  useEffect(() => {
    applyServerAppearance(config?.settings.appearance);
  }, [config?.settings.appearance]);

  const loadConfig = useCallback(() => api.getSettings().then(setConfig).catch(onError), [onError]);
  const loadPlugins = useCallback(() => api.plugins().then((r) => setPlugins(r.plugins)).catch(onError), [onError]);

  useEffect(() => {
    if (auth !== 'ready') return;
    if (bootConfigRef.current && live.settingsVersion === 0) {
      bootConfigRef.current = false;
      return;
    }
    loadConfig();
  }, [auth, loadConfig, live.settingsVersion]);

  useEffect(() => {
    if (auth !== 'ready') return;
    if (bootPluginsRef.current && live.pluginsVersion === 0) {
      bootPluginsRef.current = false;
      return;
    }
    loadPlugins();
  }, [auth, loadPlugins, live.pluginsVersion]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setPaletteOpen((v) => !v);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  /** Runs an API call, reports failures, and returns whether it succeeded. */
  const attempt = useCallback(async (fn: () => Promise<unknown>) => {
    try {
      await fn();
      return true;
    } catch (e) {
      onError(e);
      return false;
    }
  }, [onError]);

  const actions: SessionActions = {
    rename: (session) => setRenaming({ session, title: session.title }),
    compact: (s) => attempt(() => api.compactSession(s.id)),
    reloadTools: (s) => attempt(async () => { await api.reloadTools(s.id); await refreshDetail(); }),
    toggleArchive: (s) => attempt(async () => {
      await api.patchSession(s.id, { archived: !s.archived_at });
      if (!s.archived_at && s.id === sessionId) navigate('chat', null);
      await refreshSessions();
    }),
    togglePin: (s) => attempt(async () => { await api.patchSession(s.id, { pinned: !s.pinned_at }); await refreshSessions(); }),
    remove: setDeleting,
  };

  const confirmDelete = () => attempt(async () => {
    const s = deleting;
    setDeleting(null);
    if (!s) return;
    clearDraft(s.id);
    if (s.id === sessionId) navigate('chat', null);
    await deleteSession(s.id);
  });

  const confirmRename = () => attempt(async () => {
    const r = renaming;
    setRenaming(null);
    if (r?.title.trim()) await api.patchSession(r.session.id, { title: r.title.trim() });
  });

  const openSession = useCallback((id: string, seq?: number, inspectEvent = false) => {
    setFocus(seq ? { id, seq, inspect: inspectEvent } : null);
    navigate('chat', id);
    setDrawerOpen(false);
  }, [navigate]);
  const openWiki = useCallback((slug: string) => {
    location.hash = slug ? `/wiki/${slug}` : '/wiki';
  }, []);
  const openPalette = useCallback(() => setPaletteOpen(true), []);
  const openChat = useCallback((id: string) => openSession(id), [openSession]);

  const [siteFocus, setSiteFocus] = useState<{ sessionId: string; siteId: string } | null>(null);
  const openSiteChat = useCallback((sid: string, siteId: string) => {
    setSiteFocus({ sessionId: sid, siteId });
    openSession(sid);
  }, [openSession]);
  /** Opens a chat with a prompt waiting in its composer. */
  const draftChat = useCallback((prompt: string, sid?: string) => {
    appendDraft(sid ?? NEW_SESSION, prompt);
    if (sid) openSession(sid);
    else navigate('chat', null);
  }, [navigate, openSession]);

  useEffect(() => setInspect(null), [view]);

  // The browser's own bars take the color behind the panes.
  useEffect(() => { document.querySelector('meta[name="theme-color"]')?.setAttribute('content', canvas); }, [canvas]);

  // Clicking a notification asks an open page to show its session.
  useEffect(() => {
    const onMessage = (e: MessageEvent) => { if (typeof e.data?.open === 'string') location.hash = e.data.open.split('#')[1] ?? ''; };
    navigator.serviceWorker?.addEventListener('message', onMessage);
    return () => navigator.serviceWorker?.removeEventListener('message', onMessage);
  }, []);

  // A call opened from the usage page shows its details once its session has loaded.
  useEffect(() => {
    if (!focus?.inspect || detail?.session.id !== focus.id) return;
    const hit = detail.events.find((e) => e.seq === focus.seq);
    if (hit) {
      setInspect(hit);
      setFocus({ id: focus.id, seq: focus.seq });
    } else if (!detail.has_more && detail.events.length > 0 && detail.events[0].seq > focus.seq) {
      setFocus(null);
    }
  }, [focus, detail]);

  const startNew = () => { navigate('chat', null); setDrawerOpen(false); };
  const handleDismissNotice = useCallback((n: Notice) => {
    dismissNotices([n]);
    setUndoNotice(n);
  }, [dismissNotices]);
  const handleCloseNotices = useCallback(() => setBell(null), []);
  const handleOpenNotice = useCallback((n: Notice) => {
    setBell(null);
    markRead([n]);
    openSession(n.session_id);
  }, [markRead, openSession]);
  const handleReadAllNotices = useCallback(() => markRead(notices), [markRead, notices]);
  const startPluginChat = useCallback((prompt: string, title?: string) => {
    if (!prompt.trim()) {
      navigate('chat', null);
      return;
    }
    void attempt(async () => {
      const s = await api.createSession({});
      if (title?.trim()) await api.patchSession(s.id, { title: title.trim() });
      await api.sendMessage(s.id, { text: prompt, mode: 'queue' });
      await refreshSessions();
      openChat(s.id);
    });
  }, [attempt, navigate, openChat, refreshSessions]);
  const applyConfig = useCallback((r: SettingsResponse) => {
    setConfig(r);
    setAuthRequired(r.system.auth_required);
  }, []);
  const [groupsUnread, setGroupsUnread] = useState(0);
  useEffect(() => {
    if (auth !== 'ready') return;
    if (bootPeersRef.current && live.peersVersion === 0) {
      bootPeersRef.current = false;
      return;
    }
    api.peerServers().then((r) => setGroupsUnread(r.total_unread ?? 0)).catch(() => {});
  }, [auth, live.peersVersion]);

  const canLogout = auth === 'ready' && (authRequired || Boolean(config?.system.managed));
  const relayUrl = config?.system.managed ? (config.system.enterprise_url || config.system.relay_url || undefined) : undefined;
  const team = config?.system.team;
  const [updates, setUpdates] = useState<UpdateStatus>();
  const [dismissed, setDismissed] = useState(() => {
    try { return localStorage.getItem('chaski.dismissedBuild'); } catch { return null; }
  });
  const canSeeUpdates = auth === 'ready' && config && (!config.system.managed || (team?.username && team.is_admin));
  const upgradeActive = updates?.upgrade?.state === 'downloading'
    || updates?.upgrade?.state === 'waiting'
    || updates?.upgrade?.state === 'restarting';
  useEffect(() => {
    if (!canSeeUpdates) { setUpdates(undefined); return; }
    let closed = false;
    let timer: number;
    const delayFor = (s: UpdateStatus) =>
      s.upgrade?.state === 'downloading' || s.upgrade?.state === 'waiting' || s.upgrade?.state === 'restarting'
        ? 1500
        : s.state === 'checking' && !s.failed
          ? 5000
          : 300000;
    async function refresh() {
      try {
        const status = await api.updates();
        if (closed) return;
        setUpdates(status);
        timer = window.setTimeout(refresh, delayFor(status));
      } catch {
        if (!closed) {
          setUpdates(undefined);
          timer = window.setTimeout(refresh, 60000);
        }
      }
    }
    const initial = bootUpdatesRef.current;
    if (initial) {
      bootUpdatesRef.current = undefined;
      timer = window.setTimeout(refresh, delayFor(initial));
    } else if (upgradeActive) {
      timer = window.setTimeout(refresh, 1500);
    } else {
      refresh();
    }
    return () => { closed = true; clearTimeout(timer); };
  }, [canSeeUpdates, live.settingsVersion, upgradeActive]);
  const availableBuild = canSeeUpdates ? updates?.available : undefined;
  const [upgrading, setUpgrading] = useState(false);
  const upgradeWorkspace = useCallback(async () => {
    try {
      setUpgrading(true);
      setToast('Upgrading workspace…');
      await api.upgradeWorkspace();
      window.location.reload();
    } catch (e) {
      setUpgrading(false);
      onError(new Error((e instanceof Error ? e.message : 'Upgrade failed') + ' · Retry from Account → Upgrade workspace.'));
    }
  }, [onError]);
  const logout = useCallback(async () => {
    if (config?.system.managed) {
      const base = new URL(config.system.enterprise_url || config.system.relay_url || '/', window.location.origin);
      window.location.href = new URL('/console/auth/logout', base).toString();
      return;
    }
    try {
      await api.logout();
      setAuth('locked');
    } catch (e) {
      onError(e);
    }
  }, [config?.system.managed, config?.system.enterprise_url, config?.system.relay_url, onError]);
  const sitesEnabled = config?.settings.sites_enabled ?? true;
  const commands = useCommands({
    view,
    pluginId,
    plugins,
    sitesEnabled,
    session: view === 'chat' && detail?.session.id === sessionId ? detail?.session ?? null : null,
    actions,
    onNew: startNew,
    onNavigate: (v, id) => navigate(v, id),
    onOpenSetting: openSetting,
    showUpdates: Boolean(canSeeUpdates),
    onStop: (id) => attempt(() => api.stopSession(id)),
    onLogout: canLogout ? logout : undefined,
    enterpriseUrl: relayUrl,
    byokAllowed: team?.byok_allowed,
  });

  const visitedViewsRef = useRef<Set<string>>(new Set());
  const visitedPluginsRef = useRef<string[]>([]);
  if (auth !== 'ready') {
    visitedViewsRef.current.clear();
    visitedPluginsRef.current = [];
  } else if (view !== 'chat' && view !== 'plugin') {
    visitedViewsRef.current.add(view);
  } else if (view === 'plugin' && pluginId) {
    const next = visitedPluginsRef.current.filter((id) => id !== pluginId);
    next.push(pluginId);
    if (next.length > MAX_CACHED_PLUGINS) next.splice(0, next.length - MAX_CACHED_PLUGINS);
    visitedPluginsRef.current = next;
  }
  const visitedViews = visitedViewsRef.current;
  const visitedPlugins = visitedPluginsRef.current;

  const sessionSidebar = useSidebarWidth(SESSION_SIDEBAR_KEY, SESSION_SIDEBAR_MIN, SESSION_SIDEBAR_MAX);
  const sessionWidth = sessionSidebar.width ?? SESSION_SIDEBAR_DEFAULT;
  const sessionResizeHandle = (
    <ResizeHandle
      side="left"
      label="Resize session sidebar"
      value={sessionWidth}
      min={SESSION_SIDEBAR_MIN}
      max={SESSION_SIDEBAR_MAX}
      getStartWidth={() => Math.min(sessionWidth, Math.max(SESSION_SIDEBAR_MIN, window.innerWidth - 420))}
      getMaxWidth={() => Math.max(SESSION_SIDEBAR_MIN, window.innerWidth - 420)}
      onResize={sessionSidebar.setWidth}
      onCommit={sessionSidebar.commitWidth}
      onReset={sessionSidebar.resetWidth}
      gap
    />
  );
  const list = (
    <SessionList sessions={sessions} approvals={approvals} loaded={loaded} activeId={sessionId} showArchived={showArchived} onToggleArchived={() => setShowArchived((v) => !v)} onSelect={(id) => openSession(id)} actions={actions} width={isMobile ? undefined : sessionWidth} resizeHandle={isMobile ? undefined : sessionResizeHandle} />
  );
  const shownEvents = useMemo(() => activeEvents(detail?.events ?? []), [detail?.events]);
  const { models, labels: modelLabels, hints: modelHints } = useMemo(() => modelChoices(config?.settings, config?.endpoints ?? []), [config]);
  const modelNames = useMemo(() => Object.values(config?.settings.models ?? {}).map((m) => m.model), [config]);
  const settingUp = view === 'chat' && !sessionId && auth === 'ready' && Boolean(config?.system.model_problem);
  const focusSeq = focus && focus.id === sessionId ? focus.seq : undefined;

  return (
    <>
      <Stack direction="row" sx={{ height: viewportHeight ? `${viewportHeight}px` : '100dvh', overflow: 'hidden', bgcolor: m3Tokens.canvas, ...(isMobile && { pt: 'env(safe-area-inset-top, 0px)' }) }}>
        {!isMobile && <NavRail view={view} pluginId={pluginId} plugins={plugins} sitesEnabled={sitesEnabled} onNavigate={(v, id) => navigate(v, id)} onNew={startNew} onSearch={() => setPaletteOpen(true)} unread={unread} groupsUnread={groupsUnread} needsAttention={needsAttention} updateReady={Boolean(availableBuild)} onNotices={openNotices} onLogout={canLogout ? logout : undefined} relayUrl={relayUrl} team={team} onUpgradeWorkspace={upgrading ? undefined : upgradeWorkspace} />}
        {!isMobile && view === 'chat' && list}
        {isMobile && (
          <Drawer open={drawerOpen} onClose={() => setDrawerOpen(false)} slotProps={{ paper: { sx: { bgcolor: m3Tokens.canvas } } }}>
            {list}
            <Box sx={{ p: 1.5 }}><Button fullWidth variant="contained" onClick={startNew}>New session</Button></Box>
          </Drawer>
        )}

        <Stack component="main" sx={{ flex: 1, minWidth: 0, overflow: 'hidden', bgcolor: m3Tokens.surface, ...(!isMobile && { m: 1.5, ml: 0, borderRadius: '28px', ...((view === 'wiki' || view === 'groups') && { bgcolor: 'transparent' }) }) }}>
          {isMobile && !install.isInstalled && !install.dismissed && (install.canInstall || install.isIos) && (
            <Stack role="region" aria-label="Install app" direction="row" alignItems="center" spacing={1} sx={{ px: 2, py: 0.75, bgcolor: m3Tokens.secondaryContainer, color: m3Tokens.onSecondaryContainer, flexShrink: 0 }}>
              <Typography variant="caption" sx={{ flex: 1, minWidth: 0 }}>
                {install.canInstall ? 'Install Chaski for a full-screen app experience.' : 'Install Chaski: tap Share, then Add to Home Screen.'}
              </Typography>
              {install.canInstall && <Button size="small" color="inherit" onClick={() => void install.promptInstall()}>Install</Button>}
              <Button size="small" color="inherit" onClick={install.dismiss}>Dismiss</Button>
            </Stack>
          )}
          {availableBuild && availableBuild !== dismissed && view !== 'settings' && (
            <Stack direction="row" alignItems="center" justifyContent="center" sx={{ bgcolor: m3Tokens.primaryContainer }}>
              <Button onClick={() => navigate('settings')}>Chaski {updates?.channel === 'git' ? availableBuild.slice(0, 12) : availableBuild} available · View updates</Button>
              <Button onClick={() => {
                setDismissed(availableBuild);
                try { localStorage.setItem('chaski.dismissedBuild', availableBuild); } catch { /* Session only. */ }
              }}>Dismiss</Button>
            </Stack>
          )}
          {upgrading && <Typography role="status" align="center">Waiting for the upgraded workspace…</Typography>}
          {!connected && (
            <Typography role="status" variant="caption" sx={{ py: 0.75, textAlign: 'center', bgcolor: m3Tokens.primaryContainer, color: m3Tokens.onPrimaryContainer }}>
              Connection lost. Reconnecting…
            </Typography>
          )}
          {view === 'chat' && !sessionId && config?.system.managed && <TeamWelcome key={team?.username} team={team} model={settingUp ? undefined : modelLabels[config.settings.default_alias] || modelLabels[models[0]]} />}
          {view === 'chat' && detail && detail.session.id === sessionId &&
            <GroupDraft key={sessionId} events={shownEvents} managed={!!config?.system.managed}
              ask={() => attempt(() => api.sendMessage(detail.session.id, { text: 'Draft a wiki entry with the decision, rationale and next steps. Flag unresolved questions. Return only Markdown for review without publishing.', mode: 'queue' }))} />}
          {settingUp && <Suspense fallback={<ViewFallback />}><SetupPage config={config!} plugins={plugins} onPluginsChange={setPlugins} onDone={applyConfig} onAuthChange={applyConfig} /></Suspense>}
          {!settingUp && (
            <>
              <ViewSlot active={view === 'chat'} freezeOnHide>
                <ChatPage
                  sessionId={sessionId}
                  live={live}
                  models={models}
                  modelLabels={modelLabels}
                  modelHints={modelHints}
                  defaults={{ model_alias: config?.settings.default_alias ?? '', effort: '', approval: 'ask', workspace_path: config?.system.workspace_path ?? '' }}
                  effortLevels={config?.effort_levels ?? {}}
                  showThinking={config?.settings.show_thinking ?? false}
                  focusSeq={focusSeq}
                  siteFocus={siteFocus}
                  offerComputerApp={Boolean(config) && !config?.system.managed && acceptsComputers(location.hostname)}
                  isMobile={isMobile}
                  actions={actions}
                  onOpen={openChat}
                  onNew={startNew}
                  onInspect={setInspect}
                  onOpenDrawer={() => setDrawerOpen(true)}
                  attempt={attempt}
                  onError={onError}
                  desktopPlugin={findDesktopPlugin(plugins)}
                  plugins={plugins}
                  onOpenPlugin={(id) => navigate('plugin', id)}
                  onStartPluginChat={startPluginChat}
                  onToast={setToast}
                  onPalette={openPalette}
                />
              </ViewSlot>
              {auth === 'ready' && (
                <>
                  {visitedViews.has('groups') && (
                    <ViewSlot active={view === 'groups'}>
                      <Suspense fallback={<ViewFallback />}>
                        <PeersView
                          active={view === 'groups'}
                          isMobile={isMobile}
                          models={models}
                          modelLabels={modelLabels}
                          statusVersion={live.peerStatusVersion}
                          lastMessage={live.lastPeerMessage}
                          lastError={live.lastPeerError}
                          typing={live.peerTyping}
                          team={team}
                          onStartChat={startPluginChat}
                          onOpenWiki={openWiki}
                          onToast={setToast}
                          onError={onError}
                        />
                      </Suspense>
                    </ViewSlot>
                  )}
                  {visitedViews.has('sites') && (
                    <ViewSlot active={view === 'sites'} freezeOnHide>
                      {sitesEnabled ? (
                        <Suspense fallback={<ViewFallback />}>
                          <SitesView
                            isMobile={isMobile}
                            version={live.sitesVersion}
                            onOpenChat={openSiteChat}
                            onDraft={draftChat}
                            onToast={setToast}
                            onError={onError}
                          />
                        </Suspense>
                      ) : (
                        <Stack alignItems="center" justifyContent="center" spacing={1.5} sx={{ height: '100%', px: 3, textAlign: 'center' }}>
                          <Typography variant="h6">Sites are disabled</Typography>
                          <Typography variant="body2" color="text.secondary">
                            Turn Sites back on in Settings to view, preview, or share your web apps.
                          </Typography>
                          <Button variant="outlined" onClick={() => openSetting('Sessions')}>Open Settings</Button>
                        </Stack>
                      )}
                    </ViewSlot>
                  )}
                  {visitedViews.has('tasks') && (
                    <ViewSlot active={view === 'tasks'} freezeOnHide>
                      <ErrorBoundary resetKey={view}>
                        <Suspense fallback={<ViewFallback />}>
                          <TasksView models={models} modelLabels={modelLabels} version={live.schedulesVersion} onOpen={openChat} attempt={attempt} onError={onError} />
                        </Suspense>
                      </ErrorBoundary>
                    </ViewSlot>
                  )}
                  {visitedViews.has('usage') && (
                    <ViewSlot active={view === 'usage'} freezeOnHide>
                      <ErrorBoundary resetKey={view}>
                        <Suspense fallback={<ViewFallback />}>
                          <UsageView modelNames={modelNames} onOpen={(id, seq) => openSession(id, seq, true)} onError={onError} />
                        </Suspense>
                      </ErrorBoundary>
                    </ViewSlot>
                  )}
                  {visitedViews.has('wiki') && (
                    <ViewSlot active={view === 'wiki'} freezeOnHide>
                      <ErrorBoundary resetKey={view}>
                        <Suspense fallback={<ViewFallback />}>
                          <WikiView isMobile={isMobile} onError={onError} />
                        </Suspense>
                      </ErrorBoundary>
                    </ViewSlot>
                  )}
                  {visitedViews.has('tools') && (
                    <ViewSlot active={view === 'tools'} freezeOnHide>
                      <ErrorBoundary resetKey={view}>
                        <Suspense fallback={<ViewFallback />}>
                          <ConfigView plugins={plugins} onPluginsChange={setPlugins} onOpenPlugin={(id) => navigate('plugin', id)} onError={onError} />
                        </Suspense>
                      </ErrorBoundary>
                    </ViewSlot>
                  )}
                  {visitedViews.has('settings') && (
                    <ViewSlot active={view === 'settings'} freezeOnHide>
                      <ErrorBoundary resetKey={view}>
                        <Suspense fallback={<ViewFallback />}>
                          <SettingsView updates={canSeeUpdates ? updates : undefined} plugins={plugins} version={live.settingsVersion} focusSection={settingsFocus} onSaved={() => { setToast('Settings saved'); loadConfig(); }} onError={onError} onLogout={canLogout ? logout : undefined} onConfig={applyConfig} onUpdates={setUpdates} onStartChat={startPluginChat} />
                        </Suspense>
                      </ErrorBoundary>
                    </ViewSlot>
                  )}
                  {visitedPlugins.map((pid) => (
                    <ViewSlot key={pid} active={view === 'plugin' && pluginId === pid} freezeOnHide>
                      <ErrorBoundary resetKey={`${view}:${pluginId ?? ''}`}>
                        <Suspense fallback={<ViewFallback />}>
                          <PluginView
                            pluginId={pid}
                            plugin={plugins.find((p) => p.id === pid)}
                            onStartChat={startPluginChat}
                            onDraft={draftChat}
                            onToast={setToast}
                            onPalette={openPalette}
                            onError={onError}
                          />
                        </Suspense>
                      </ErrorBoundary>
                    </ViewSlot>
                  ))}
                </>
              )}
            </>
          )}
          {isMobile && <BottomBar view={view} pluginId={pluginId} plugins={plugins} sitesEnabled={sitesEnabled} onNavigate={(v, id) => navigate(v, id)} onNew={startNew} onSearch={() => setPaletteOpen(true)} unread={unread} groupsUnread={groupsUnread} needsAttention={needsAttention} updateReady={Boolean(availableBuild)} onNotices={openNotices} onLogout={canLogout ? logout : undefined} relayUrl={relayUrl} team={team} onUpgradeWorkspace={upgrading ? undefined : upgradeWorkspace} onOpenSessions={() => setDrawerOpen(true)} />}
        </Stack>
      </Stack>

      {inspect && (
        <Suspense fallback={null}>
          <TurnInspector event={inspect} tools={detail?.session.request_header?.tools || []} onClose={() => setInspect(null)} />
        </Suspense>
      )}
      {paletteOpen && (
        <Suspense fallback={null}>
          <CommandPalette open={paletteOpen} commands={commands} sessions={sessions} currentId={view === 'chat' ? sessionId : null} onClose={() => setPaletteOpen(false)} onSelect={openSession} />
        </Suspense>
      )}
      <NoticePanel anchor={bell} isMobile={isMobile} notices={notices} onOpen={handleOpenNotice} onDismiss={handleDismissNotice} onReadAll={handleReadAllNotices} onClose={handleCloseNotices} />
      <AuthDialog open={auth === 'locked'} onUnlocked={() => setAuth('ready')} />
      <ConfirmDialog open={Boolean(deleting)} title="Delete this session?" body={`“${deleting?.title}” and all of its messages are permanently deleted, and disappear from search. Facts Chaski already remembered stay in your wiki.`} confirmLabel="Delete" onConfirm={confirmDelete} onClose={() => setDeleting(null)} />
      <Dialog open={Boolean(renaming)} onClose={() => setRenaming(null)} maxWidth="xs" fullWidth>
        <DialogTitle>Rename session</DialogTitle>
        <DialogContent>
          <TextField autoFocus fullWidth variant="standard" value={renaming?.title ?? ''} slotProps={{ htmlInput: { 'aria-label': 'Session title' } }} onChange={(e) => setRenaming((r) => r && { ...r, title: e.target.value })} onKeyDown={(e) => e.key === 'Enter' && confirmRename()} />
        </DialogContent>
        <DialogActions sx={{ px: 3, pb: 2.5 }}>
          <Button onClick={() => setRenaming(null)}>Cancel</Button>
          <Button variant="contained" disabled={!renaming?.title.trim()} onClick={confirmRename}>Rename</Button>
        </DialogActions>
      </Dialog>
      <Snackbar open={Boolean(toast)} autoHideDuration={6000} onClose={() => setToast('')} message={toast} />
      <Snackbar
        open={Boolean(undoNotice)}
        autoHideDuration={6000}
        onClose={() => setUndoNotice(null)}
        message={undoNotice ? `Dismissed “${undoNotice.title}”` : ''}
        action={undoNotice ? (
          <Button color="inherit" size="small" onClick={() => { restoreNotices([undoNotice]); setUndoNotice(null); }}>
            Undo
          </Button>
        ) : undefined}
      />
    </>
  );
}
