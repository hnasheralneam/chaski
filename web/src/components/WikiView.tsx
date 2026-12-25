import { useCallback, useEffect, useRef, useState } from 'react';
import { Box, Button, Chip, IconButton, InputBase, List, ListItemButton, ListItemText, Stack, Tooltip, Typography } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import BackIcon from '@mui/icons-material/ArrowBack';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import HistoryIcon from '@mui/icons-material/History';
import { api } from '../api';
import type { PeerGrant } from '../types';
import { m3Tokens, mono } from '../theme/m3';
import { ConfirmDialog } from './ConfirmDialog';
import { Markdown } from './Markdown';
import { WikiHistory } from './WikiHistory';

interface Props {
  isMobile: boolean;
  onError: (e: unknown) => void;
}

const toSlug = (s: string) => s.trim().toLowerCase().replace(/\.md$/, '').replace(/[^a-z0-9_-]+/g, '-').replace(/^-+|-+$/g, '');

export function WikiView({ isMobile, onError }: Props) {
  const [pages, setPages] = useState<string[] | null>(null);
  const [slug, setSlug] = useState('');
  const [saved, setSaved] = useState('');
  const [draft, setDraft] = useState<string | null>(null);
  const [newName, setNewName] = useState('');
  const [historyOpen, setHistoryOpen] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [leaveTo, setLeaveTo] = useState<string | null>(null);
  const [grants, setGrants] = useState<PeerGrant[]>([]);
  const dirty = draft !== null && draft !== saved;

  const loadList = useCallback(async () => {
    try {
      setPages((await api.wikiList()).pages || []);
    } catch (e) {
      onError(e);
    }
  }, [onError]);

  useEffect(() => { loadList(); }, [loadList]);

  const opening = useRef('');
  const open = async (target: string) => {
    opening.current = target;
    if (!target) {
      setSlug('');
      setDraft(null);
      return;
    }
    try {
      const r = await api.wikiRead(target);
      if (opening.current !== target) return; // another page was picked meanwhile
      setSlug(target);
      setSaved(r.content);
      setDraft(null);
      api.peerGrants({ slug: target }).then((g) => setGrants(g.grants || [])).catch(() => setGrants([]));
    } catch (e) {
      onError(e);
    }
  };
  const requestOpen = (target: string) => (dirty ? setLeaveTo(target) : open(target));

  const create = () => {
    const next = toSlug(newName);
    if (!next || dirty) {
      if (next) setLeaveTo(next);
      return;
    }
    setNewName('');
    if (pages?.includes(next)) {
      open(next);
      return;
    }
    // The page is written on first save, so abandoning it leaves nothing behind.
    opening.current = next;
    setSlug(next);
    setSaved('');
    setDraft(`# ${newName.trim()}\n\n`);
  };

  const save = async () => {
    if (draft === null) return;
    try {
      await api.wikiWrite(slug, draft);
      setSaved(draft);
      setDraft((now) => (now === draft ? null : now)); // keep what was typed meanwhile
      loadList();
    } catch (e) {
      onError(e);
    }
  };

  const remove = async () => {
    setConfirmDelete(false);
    try {
      await api.wikiDelete(slug);
      open('');
      loadList();
    } catch (e) {
      onError(e);
    }
  };

  const pane = { bgcolor: m3Tokens.surface, borderRadius: isMobile ? 0 : '28px', overflow: 'hidden' };

  const list = (
    <Stack sx={{ width: isMobile ? '100%' : 280, height: '100%', flexShrink: 0, bgcolor: m3Tokens.canvas }}>
      <Stack justifyContent="center" sx={{ px: 2.5, height: 64, flexShrink: 0 }}><Typography variant="h5">Wiki</Typography></Stack>
      <Stack direction="row" alignItems="center" sx={{ mx: 1.5, mb: 1, pl: 1.75, pr: 0.5, height: 44, borderRadius: '22px', bgcolor: m3Tokens.surface }}>
        <InputBase fullWidth placeholder="New page name" value={newName} onChange={(e) => setNewName(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && create()} inputProps={{ 'aria-label': 'New page name' }} sx={{ fontSize: 14 }} />
        <IconButton size="small" aria-label="Create page" disabled={!toSlug(newName)} onClick={create}><AddIcon fontSize="small" /></IconButton>
      </Stack>
      <List dense sx={{ flex: 1, overflow: 'auto', px: 1.25 }}>
        {pages?.map((p) => (
          <ListItemButton key={p} selected={p === slug} onClick={() => requestOpen(p)} sx={{ minHeight: 42, px: 1.75 }}>
            <ListItemText primary={p} slotProps={{ primary: { noWrap: true, variant: 'body2' } }} />
          </ListItemButton>
        ))}
        {pages?.length === 0 && (
          <Typography variant="body2" color="text.secondary" sx={{ px: 1.5, pt: 1 }}>
            No pages yet. Chaski lists page names in every new session, so facts you keep here carry over.
          </Typography>
        )}
      </List>
    </Stack>
  );

  return (
    <Stack direction="row" sx={{ flex: 1, minHeight: 0, minWidth: 0 }}>
      {(!isMobile || !slug) && list}
      {slug ? (
        <Stack sx={{ flex: 1, minWidth: 0, ...pane }}>
          <Stack direction="row" alignItems="center" spacing={1} sx={{ height: { xs: 64, md: 76 }, flexShrink: 0, px: { xs: 1, md: 3 } }}>
            {isMobile && <IconButton aria-label="Back to pages" onClick={() => requestOpen('')}><BackIcon /></IconButton>}
            <Typography variant="h6" noWrap sx={{ flex: 1, minWidth: 0 }}>{slug}</Typography>
            {draft === null ? (
              <>
                <Tooltip title="History"><IconButton aria-label="Page history" onClick={() => setHistoryOpen(true)}><HistoryIcon fontSize="small" /></IconButton></Tooltip>
                <Tooltip title="Delete page"><IconButton aria-label="Delete page" onClick={() => setConfirmDelete(true)}><DeleteIcon fontSize="small" /></IconButton></Tooltip>
                <Button variant="contained" onClick={() => setDraft(saved)}>Edit</Button>
              </>
            ) : (
              <>
                <Button onClick={() => (pages?.includes(slug) ? setDraft(null) : open(''))}>Discard</Button>
                <Button variant="contained" disabled={!dirty} onClick={save}>Save</Button>
              </>
            )}
          </Stack>
          {grants.length > 0 && (
            <Stack direction="row" alignItems="center" flexWrap="wrap" gap={1} sx={{ mx: { xs: 2, md: 3 }, mb: 1.5, px: 2, py: 1, borderRadius: 3, bgcolor: m3Tokens.secondaryContainer, color: m3Tokens.onSecondaryContainer }}>
              <Typography variant="caption" fontWeight={600}>Shared with:</Typography>
              {grants.map((g) => (
                <Chip
                  key={g.id}
                  size="small"
                  label={`${g.server_name || 'Server'} · ${g.scope_type === 'server' ? 'all' : g.scope_label || g.scope_id}`}
                  onDelete={async () => {
                    try {
                      await api.peerRevokeGrant(g.id);
                      setGrants((prev) => prev.filter((x) => x.id !== g.id));
                    } catch (e) {
                      onError(e);
                    }
                  }}
                />
              ))}
            </Stack>
          )}
          <Box sx={{ flex: 1, overflow: 'auto', px: { xs: 2, md: 3 }, pb: 4 }}>
            <Box sx={{ maxWidth: 800, mx: 'auto', pt: 1 }}>
              {draft === null ? <Markdown text={saved || '*This page is empty.*'} /> : (
                <InputBase autoFocus fullWidth multiline minRows={20} value={draft} onFocus={(e) => e.target.setSelectionRange(e.target.value.length, e.target.value.length)} onChange={(e) => setDraft(e.target.value)} inputProps={{ 'aria-label': 'Page content' }} sx={{ p: 2.5, borderRadius: 5, bgcolor: m3Tokens.surfaceContainerLow, fontFamily: mono, fontSize: 14, lineHeight: 1.6 }} />
              )}
            </Box>
          </Box>
        </Stack>
      ) : !isMobile && (
        <Box sx={{ flex: 1, display: 'grid', placeItems: 'center', ...pane }}>
          <Typography color="text.secondary">Pick a page, or name a new one to start writing.</Typography>
        </Box>
      )}
      <WikiHistory slug={slug} open={historyOpen} onClose={() => setHistoryOpen(false)} onError={onError} />
      <ConfirmDialog open={confirmDelete} title="Delete this page?" body={`“${slug}” is removed from the wiki. Its past versions stay in the wiki's git history.`} confirmLabel="Delete" onConfirm={remove} onClose={() => setConfirmDelete(false)} />
      <ConfirmDialog open={leaveTo !== null} title="Discard your changes?" body={`Your edits to “${slug}” are not saved.`} confirmLabel="Discard" onConfirm={() => { const t = leaveTo!; setLeaveTo(null); setDraft(null); if (!t || pages?.includes(t)) open(t); else { setNewName(''); setSlug(t); setSaved(''); setDraft(`# ${t}\n\n`); } }} onClose={() => setLeaveTo(null)} />
    </Stack>
  );
}
