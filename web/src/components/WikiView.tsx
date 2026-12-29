import { useCallback, useEffect, useRef, useState } from 'react';
import { Box, Button, Chip, IconButton, InputBase, List, ListItemButton, ListItemText, ListSubheader, Menu, MenuItem, Select, Stack, Tooltip, Typography } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import BackIcon from '@mui/icons-material/ArrowBack';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import HistoryIcon from '@mui/icons-material/History';
import ShareIcon from '@mui/icons-material/GroupAddOutlined';
import WikiIcon from '@mui/icons-material/MenuBook';
import { api } from '../api';
import { useViewActive } from '../hooks/useViewActive';
import { LruCache } from '../lib/cache';
import type { PeerGrant, SharedPageInfo, SharedSpace } from '../types';
import { m3Tokens, mono } from '../theme/m3';
import { ConfirmDialog } from './ConfirmDialog';
import { EmptyState } from './EmptyState';
import { Markdown } from './Markdown';
import { WikiHistory } from './WikiHistory';

interface Props {
  isMobile: boolean;
  onError: (e: unknown) => void;
}

const toSlug = (s: string) => s.trim().toLowerCase().replace(/\.md$/, '').replace(/[^a-z0-9_-]+/g, '-').replace(/^-+|-+$/g, '');

export function WikiView({ isMobile, onError }: Props) {
  const viewActive = useViewActive();
  const wasActiveRef = useRef(viewActive);
  const openRef = useRef<(target: string) => Promise<void>>(async () => {});
  const [pages, setPages] = useState<string[] | null>(null);
  const [shared, setShared] = useState<SharedSpace[]>([]);
  /** Where a new page goes: a space, or '' for a personal page. */
  const [newSpace, setNewSpace] = useState('');
  const requestedTarget = useRef(location.hash.split('/').slice(2).filter(Boolean).map((p) => { try { return decodeURIComponent(p); } catch { return p; } }).join('/'));
  /** Of the open shared page; null for a personal or unsaved one. */
  const [info, setInfo] = useState<SharedPageInfo | null>(null);
  const [shareAnchor, setShareAnchor] = useState<HTMLElement | null>(null);
  const [slug, setSlug] = useState('');
  const activeSlugRef = useRef(slug);
  activeSlugRef.current = slug;
  const [saved, setSaved] = useState('');
  const [draft, setDraft] = useState<string | null>(null);
  const draftRef = useRef(draft);
  draftRef.current = draft;
  const [newName, setNewName] = useState('');
  const [historyOpen, setHistoryOpen] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [leaveTo, setLeaveTo] = useState<string | null>(null);
  const [grants, setGrants] = useState<PeerGrant[]>([]);
  const dirty = draft !== null && draft !== saved;
  const isShared = slug.includes('/');
  const exists = (ref: string) => {
    const [space, page] = ref.split('/');
    return page === undefined ? !!pages?.includes(ref) : !!shared.find((s) => s.slug === space)?.pages.includes(page);
  };

  const loadList = useCallback(async () => {
    try {
      const r = await api.wikiList();
      setPages(r.pages || []);
      setShared(r.shared || []);
      if (requestedTarget.current) {
        const target = requestedTarget.current;
        requestedTarget.current = '';
        if (target.includes('/')) {
          const [sp, pg] = target.split('/');
          if (r.shared?.some((s) => s.slug === sp && s.pages.includes(pg))) {
            void openRef.current(target);
          }
        } else if (r.pages?.includes(target)) {
          void openRef.current(target);
        } else if (r.shared?.some((s) => s.slug === target)) {
          setNewSpace(target);
          const heading = 'wiki-space-' + target;
          requestAnimationFrame(() => document.getElementById(heading)?.scrollIntoView({ block: 'nearest' }));
        }
      }
      if (r.shared_error) onError(new Error(r.shared_error));
    } catch (e) {
      onError(e);
    }
  }, [onError]);

  useEffect(() => { loadList(); }, [loadList]);

  // Refresh the page list when returning to the cached Wiki view so agent edits appear.
  useEffect(() => {
    const returned = viewActive && !wasActiveRef.current;
    wasActiveRef.current = viewActive;
    if (!returned) return;
    void loadList();
    if (activeSlugRef.current && draftRef.current === null && !requestedTarget.current) void openRef.current(activeSlugRef.current);
  }, [viewActive, loadList]);

  const pageCache = useRef(new LruCache<string, { content: string; info: SharedPageInfo | null }>(50));
  const opening = useRef('');
  const open = useCallback(async (target: string) => {
    opening.current = target;
    if (!target) {
      setSlug('');
      setDraft(null);
      return;
    }
    const cached = pageCache.current.get(target);
    if (cached) {
      setSlug(target);
      setSaved(cached.content);
      setInfo(cached.info);
      setDraft(null);
    }
    try {
      const r = await api.wikiRead(target);
      const nextInfo = r.version ? { version: r.version, updated_by: r.updated_by || '', updated_at: r.updated_at || '' } : null;
      pageCache.current.set(target, { content: r.content, info: nextInfo });
      if (opening.current !== target) return; // another page was picked meanwhile
      // An edit of the cached text goes on from that text, so saving it finds out that the page has changed since.
      if (cached && draftRef.current !== null) return;
      setSlug(target);
      setSaved(r.content);
      setInfo(nextInfo);
      setDraft(null);
      setGrants([]);
      if (!target.includes('/')) api.peerGrants({ slug: target }).then((g) => { if (opening.current === target) setGrants(g.grants || []); }).catch(() => {});
    } catch (e) {
      if (!cached) onError(e);
    }
  }, [onError]);
  openRef.current = open;
  const requestOpen = useCallback((target: string) => (dirty ? setLeaveTo(target) : open(target)), [dirty, open]);

  // Respond to #/wiki/... hash navigation while WikiView stays mounted.
  useEffect(() => {
    const onHash = () => {
      if (!location.hash.startsWith('#/wiki/')) return;
      const target = location.hash.split('/').slice(2).filter(Boolean).map((p) => { try { return decodeURIComponent(p); } catch { return p; } }).join('/');
      if (target && target !== opening.current) void requestOpen(target);
    };
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, [requestOpen]);

  // A new page is written on first save, so abandoning it leaves nothing behind.
  const start = (ref: string, text: string) => {
    opening.current = ref;
    setSlug(ref);
    setSaved('');
    setInfo(null);
    setGrants([]);
    setDraft(text);
  };

  const create = () => {
    const page = toSlug(newName);
    const next = page && newSpace ? `${newSpace}/${page}` : page;
    if (!next || dirty) {
      if (next) setLeaveTo(next);
      return;
    }
    setNewName('');
    if (exists(next)) open(next);
    else start(next, `# ${newName.trim()}\n\n`);
  };

  const save = async () => {
    if (draft === null) return;
    const saveSlug = slug;
    const saveDraft = draft;
    try {
      const r = await api.wikiWrite(saveSlug, saveDraft, info?.version, saved);
      const nextInfo = r.version ? { version: r.version, updated_by: r.updated_by || '', updated_at: r.updated_at || '' } : null;
      pageCache.current.set(saveSlug, { content: saveDraft, info: nextInfo });
      if (activeSlugRef.current !== saveSlug) {
        loadList();
        return;
      }
      setInfo(nextInfo);
      setSaved(saveDraft);
      setDraft((now) => (now === saveDraft ? null : now)); // keep what was typed meanwhile
      loadList();
    } catch (e) {
      onError(e);
    }
  };

  // The copy opens as a draft, so it can be checked before others see it.
  const share = (space: string) => {
    setShareAnchor(null);
    const ref = `${space}/${toSlug(slug)}`;
    if (exists(ref)) onError(new Error(`${ref} already exists. Open it to add to it.`));
    else start(ref, saved);
  };

  const remove = async () => {
    setConfirmDelete(false);
    try {
      await api.wikiDelete(slug);
      pageCache.current.delete(slug);
      open('');
      loadList();
    } catch (e) {
      onError(e);
    }
  };

  const pane = { bgcolor: m3Tokens.surface, borderRadius: isMobile ? 0 : '28px', overflow: 'hidden' };

  const list = (
    <Stack sx={{ width: isMobile ? '100%' : 280, height: '100%', flexShrink: 0, bgcolor: m3Tokens.canvas }}>
      <Stack justifyContent="center" sx={{ px: 2.5, height: 64, flexShrink: 0 }}><Typography component="h1" variant="h5">Wiki</Typography></Stack>
      <Stack direction="row" alignItems="center" sx={{ mx: 1.5, mb: 1, pl: 1.75, pr: 0.5, height: 44, borderRadius: '22px', bgcolor: m3Tokens.surface }}>
        <InputBase fullWidth placeholder="New page name" value={newName} onChange={(e) => setNewName(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && create()} inputProps={{ 'aria-label': 'New page name' }} sx={{ fontSize: 14 }} />
        <IconButton size="small" aria-label="Create page" disabled={!toSlug(newName)} onClick={create}><AddIcon fontSize="small" /></IconButton>
      </Stack>
      {shared.length > 0 && (
        <Select size="small" value={newSpace} displayEmpty onChange={(e) => setNewSpace(e.target.value)} inputProps={{ 'aria-label': 'Where to create the page' }} sx={{ mx: 1.5, mb: 1, fontSize: 13 }}>
          <MenuItem value="">New pages: only me</MenuItem>
          {shared.map((s) => <MenuItem key={s.slug} value={s.slug}>New pages: {s.name}</MenuItem>)}
        </Select>
      )}
      <List dense sx={{ flex: 1, overflow: 'auto', px: 1.25 }}>
        {shared.length > 0 && <ListSubheader disableSticky sx={{ bgcolor: 'transparent', lineHeight: 2.6 }}>Personal</ListSubheader>}
        {pages?.map((p) => (
          <ListItemButton key={p} selected={p === slug} onClick={() => requestOpen(p)} sx={{ minHeight: 42, px: 1.75 }}>
            <ListItemText primary={p} slotProps={{ primary: { noWrap: true, variant: 'body2' } }} />
          </ListItemButton>
        ))}
        {pages?.length === 0 && (
          <Typography component="li" variant="body2" color="text.secondary" sx={{ listStyle: 'none', px: 1.5, pt: 1 }}>
            No pages yet. Chaski lists page names in every new session, so facts you keep here carry over.
          </Typography>
        )}
        {shared.map((s) => (
          <Box key={s.slug} component="li" sx={{ listStyle: 'none' }}>
            <ListSubheader id={'wiki-space-' + s.slug} component="div" disableSticky sx={{ bgcolor: 'transparent', lineHeight: 2.6, mt: 1 }}>{s.name} · shared</ListSubheader>
            {s.pages.map((p) => (
              <ListItemButton key={p} selected={`${s.slug}/${p}` === slug} onClick={() => requestOpen(`${s.slug}/${p}`)} sx={{ minHeight: 42, px: 1.75 }}>
                <ListItemText primary={p} slotProps={{ primary: { noWrap: true, variant: 'body2' } }} />
              </ListItemButton>
            ))}
            {s.pages.length === 0 && <Typography variant="body2" color="text.secondary" sx={{ px: 1.75, pb: 1 }}>No pages yet.</Typography>}
          </Box>
        ))}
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
            <Box sx={{ flex: 1, minWidth: 0 }}>
              <Typography component={isMobile ? 'h1' : 'h2'} variant="h6" noWrap>{slug}</Typography>
              {isShared && (
                <Typography variant="caption" color="text.secondary" noWrap sx={{ display: 'block' }}>
                  {info ? `Shared · last saved by ${info.updated_by}, ${new Date(info.updated_at).toLocaleString()}` : 'Shared · visible to others once you save'}
                </Typography>
              )}
            </Box>
            {draft === null ? (
              <>
                {!isShared && shared.length > 0 && <Tooltip title="Copy to a shared space"><IconButton aria-label="Copy to a shared space" onClick={(e) => setShareAnchor(e.currentTarget)}><ShareIcon fontSize="small" /></IconButton></Tooltip>}
                <Tooltip title="History"><IconButton aria-label="Page history" onClick={() => setHistoryOpen(true)}><HistoryIcon fontSize="small" /></IconButton></Tooltip>
                <Tooltip title="Delete page"><IconButton aria-label="Delete page" onClick={() => setConfirmDelete(true)}><DeleteIcon fontSize="small" /></IconButton></Tooltip>
                <Button variant="contained" onClick={() => setDraft(saved)}>Edit</Button>
              </>
            ) : (
              <>
                <Button onClick={() => (exists(slug) ? setDraft(null) : open(''))}>Discard</Button>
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
          <EmptyState plain icon={<WikiIcon />} title="Your wiki">Pick a page, or name a new one to start writing.</EmptyState>
        </Box>
      )}
      <Menu anchorEl={shareAnchor} open={!!shareAnchor} onClose={() => setShareAnchor(null)}>
        {shared.map((s) => <MenuItem key={s.slug} onClick={() => share(s.slug)}>Copy to {s.name}</MenuItem>)}
      </Menu>
      <WikiHistory slug={slug} open={historyOpen} onClose={() => setHistoryOpen(false)} onError={onError} />
      <ConfirmDialog open={confirmDelete} title="Delete this page?" body={isShared ? `“${slug}” is removed for everyone. An admin can restore it.` : `“${slug}” is removed from the wiki. Its past versions stay in the wiki's git history.`} confirmLabel="Delete" onConfirm={remove} onClose={() => setConfirmDelete(false)} />
      <ConfirmDialog open={leaveTo !== null} title="Discard your changes?" body={`Your edits to “${slug}” are not saved.`} confirmLabel="Discard" onConfirm={() => { const t = leaveTo!; setLeaveTo(null); setDraft(null); if (!t || exists(t)) open(t); else { setNewName(''); start(t, `# ${t.split('/').pop()}\n\n`); } }} onClose={() => setLeaveTo(null)} />
    </Stack>
  );
}
