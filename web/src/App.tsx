import { useCallback, useEffect, useState } from 'react';
import { Box, Button, CircularProgress, CssBaseline, Dialog, DialogActions, DialogContent, DialogTitle, Drawer, Snackbar, Stack, TextField, ThemeProvider, Typography, useMediaQuery } from '@mui/material';
import { api, UnauthorizedError } from './api';
import { m3Theme, m3Tokens } from './theme/m3';
import type { Session, SessionEvent } from './types';
import { useSessions } from './hooks/useSessions';
import { useRoute } from './hooks/useRoute';
import { NavRail, BottomBar } from './components/NavRail';
import { SessionList } from './components/SessionList';
import { SessionHeader } from './components/SessionHeader';
import type { SessionActions } from './components/SessionMenu';
import { ChatView } from './components/ChatView';
import { Composer, type SendMode } from './components/Composer';
import { TurnInspector } from './components/TurnInspector';
import { SearchModal } from './components/SearchModal';
import { WikiView } from './components/WikiView';
import { ConfigView } from './components/ConfigView';
import { AuthDialog } from './components/AuthDialog';
import { ConfirmDialog } from './components/ConfirmDialog';

export function App() {
  const isMobile = useMediaQuery('(max-width:900px)');
  const { view, sessionId, navigate } = useRoute();
  const [auth, setAuth] = useState<'checking' | 'locked' | 'ready'>('checking');
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const [showArchived, setShowArchived] = useState(false);
  const [models, setModels] = useState<string[]>([]);
  const [newModel, setNewModel] = useState('');
  const [focus, setFocus] = useState<{ id: string; seq: number } | null>(null);
  const [inspect, setInspect] = useState<SessionEvent | null>(null);
  const [deleting, setDeleting] = useState<Session | null>(null);
  const [renaming, setRenaming] = useState<{ session: Session; title: string } | null>(null);
  const [toast, setToast] = useState('');

  const onError = useCallback((e: unknown) => {
    if (e instanceof UnauthorizedError) setAuth('locked');
    else setToast(e instanceof Error ? e.message : 'Something went wrong');
  }, []);

  const { sessions, loaded, detail, streamingText, liveOutput, connected, refreshSessions, refreshDetail } =
    useSessions(auth === 'ready', sessionId, showArchived, onError);

  useEffect(() => {
    api.authStatus().then((s) => setAuth(s.required && !s.authorized ? 'locked' : 'ready')).catch(onError);
  }, [onError]);

  useEffect(() => {
    if (auth !== 'ready') return;
    api.getModels().then((m) => {
      setModels(Object.keys(m.models || {}).sort());
      setNewModel(m.default_alias);
    }).catch(onError);
  }, [auth, onError]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setSearchOpen(true);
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

  const send = useCallback((text: string, mode: SendMode) => attempt(async () => {
    if (sessionId) {
      await api.sendMessage(sessionId, text, mode);
      return;
    }
    // A session is created with its first message, so opening the start screen leaves no empty rows.
    const s = await api.createSession(newModel);
    navigate('chat', s.id);
    await api.sendMessage(s.id, text, mode);
  }), [attempt, navigate, newModel, sessionId]);

  const resend = useCallback((text: string) => { send(text, 'queue'); }, [send]);

  const actions: SessionActions = {
    rename: (session) => setRenaming({ session, title: session.title }),
    compact: (s) => attempt(() => api.compactSession(s.id)),
    reloadTools: (s) => attempt(async () => { await api.reloadTools(s.id); await refreshDetail(); }),
    toggleArchive: (s) => attempt(async () => {
      await api.patchSession(s.id, { archived: !s.archived_at });
      if (!s.archived_at && s.id === sessionId) navigate('chat', null);
      await refreshSessions();
    }),
    remove: setDeleting,
  };

  const confirmDelete = () => attempt(async () => {
    const s = deleting;
    setDeleting(null);
    if (!s) return;
    await api.deleteSession(s.id);
    if (s.id === sessionId) navigate('chat', null);
    await refreshSessions();
  });

  const confirmRename = () => attempt(async () => {
    const r = renaming;
    setRenaming(null);
    if (r?.title.trim()) await api.patchSession(r.session.id, { title: r.title.trim() });
  });

  const openSession = (id: string, seq?: number) => {
    setFocus(seq ? { id, seq } : null);
    navigate('chat', id);
    setDrawerOpen(false);
  };
  const startNew = () => { navigate('chat', null); setDrawerOpen(false); };

  const list = (
    <SessionList sessions={sessions} loaded={loaded} activeId={sessionId} showArchived={showArchived} onToggleArchived={() => setShowArchived((v) => !v)} onSelect={(id) => openSession(id)} actions={actions} />
  );
  const composer = (
    <Composer
      key={sessionId ?? 'new'}
      busy={Boolean(detail && detail.session.status !== 'idle')}
      queue={detail?.queue || []}
      models={models}
      model={detail?.session.model_alias ?? newModel}
      onSelectModel={(alias) => (sessionId ? attempt(async () => { await api.patchSession(sessionId, { model_alias: alias }); await refreshDetail(); }) : setNewModel(alias))}
      onSend={send}
      onStop={() => sessionId && attempt(() => api.stopSession(sessionId))}
      onEditQueue={(qid, text) => sessionId && attempt(() => api.editQueue(sessionId, qid, text))}
      onDeleteQueue={(qid) => sessionId && attempt(() => api.deleteQueue(sessionId, qid))}
    />
  );
  const focusSeq = focus && focus.id === sessionId ? focus.seq : undefined;

  return (
    <ThemeProvider theme={m3Theme}>
      <CssBaseline />
      <Stack direction="row" sx={{ height: '100dvh', overflow: 'hidden', bgcolor: m3Tokens.surface }}>
        {!isMobile && <NavRail view={view} onNavigate={(v) => navigate(v)} onNew={startNew} onSearch={() => setSearchOpen(true)} />}
        {!isMobile && view === 'chat' && list}
        {isMobile && (
          <Drawer open={drawerOpen} onClose={() => setDrawerOpen(false)}>
            {list}
            <Box sx={{ p: 1.5, bgcolor: m3Tokens.surfaceContainerLow }}><Button fullWidth variant="contained" onClick={startNew}>New session</Button></Box>
          </Drawer>
        )}

        <Stack component="main" sx={{ flex: 1, minWidth: 0, height: '100%' }}>
          {!connected && (
            <Typography role="status" variant="caption" sx={{ py: 0.75, textAlign: 'center', bgcolor: m3Tokens.primaryContainer, color: m3Tokens.onPrimaryContainer }}>
              Connection lost. Reconnecting…
            </Typography>
          )}
          {view === 'chat' && (
            <>
              <SessionHeader detail={detail} isMobile={isMobile} actions={actions} onOpenDrawer={() => setDrawerOpen(true)} onSearch={() => setSearchOpen(true)} />
              {!sessionId ? (
                <Stack justifyContent="center" sx={{ flex: 1, pb: 12 }}>
                  <Typography component="p" sx={{ mb: 3, textAlign: 'center', fontSize: 26, fontWeight: 600 }}>What needs doing?</Typography>
                  {composer}
                </Stack>
              ) : detail ? (
                <>
                  <ChatView key={`${sessionId}-${focusSeq ?? ''}`} detail={detail} streamingText={streamingText} liveOutput={liveOutput} focusSeq={focusSeq} onInspect={setInspect} onResend={resend} />
                  {composer}
                </>
              ) : (
                <Box sx={{ flex: 1, display: 'grid', placeItems: 'center' }}><CircularProgress size={28} aria-label="Loading session" /></Box>
              )}
            </>
          )}
          {view === 'wiki' && auth === 'ready' && <WikiView isMobile={isMobile} onError={onError} />}
          {view === 'tools' && auth === 'ready' && <ConfigView session={detail?.session ?? null} onReloadTools={actions.reloadTools} onError={onError} />}
          {isMobile && <BottomBar view={view} onNavigate={(v) => navigate(v)} />}
        </Stack>
      </Stack>

      <TurnInspector event={inspect} tools={detail?.session.request_header.tools || []} onClose={() => setInspect(null)} />
      <SearchModal open={searchOpen} onClose={() => setSearchOpen(false)} onSelect={openSession} />
      <AuthDialog open={auth === 'locked'} onUnlocked={() => setAuth('ready')} />
      <ConfirmDialog open={Boolean(deleting)} title="Delete this session?" body={`“${deleting?.title}” and all of its messages are permanently deleted, and disappear from search.`} confirmLabel="Delete" onConfirm={confirmDelete} onClose={() => setDeleting(null)} />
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
    </ThemeProvider>
  );
}
