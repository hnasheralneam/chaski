import { useCallback, useEffect, useRef, useState } from 'react';
import {
  Box, Button, ButtonBase, Chip, Dialog, DialogActions, DialogContent, DialogTitle, Divider, IconButton, ListItemIcon,
  ListItemText, Menu, MenuItem, Stack, TextField, ToggleButton, ToggleButtonGroup, Tooltip, Typography, useMediaQuery,
} from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import ChatIcon from '@mui/icons-material/ChatBubbleOutline';
import ContentCopyIcon from '@mui/icons-material/ContentCopyOutlined';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import EditIcon from '@mui/icons-material/EditOutlined';
import HistoryIcon from '@mui/icons-material/History';
import MissingIcon from '@mui/icons-material/FolderOffOutlined';
import MoreVertIcon from '@mui/icons-material/MoreVert';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import RefreshIcon from '@mui/icons-material/Refresh';
import ServerIcon from '@mui/icons-material/DnsOutlined';
import ShareIcon from '@mui/icons-material/ShareOutlined';
import WebAssetIcon from '@mui/icons-material/WebAssetOutlined';
import { api } from '../api';
import { useViewActive } from '../hooks/useViewActive';
import { copyText } from '../lib/clipboard';
import { ago } from '../lib/format';
import { filterSites, isPublic, isShared, isUp, siteStatus, type SiteFilter } from '../lib/sites';
import { m3Tokens, motion } from '../theme/m3';
import type { Site } from '../types';
import { ConfirmDialog } from './ConfirmDialog';
import { Page } from './Page';
import { SearchField } from './SearchField';
import { EmptyState } from './EmptyState';
import { Loader, ShapeIcon } from './Shapes';
import { ShareSiteDialog } from './ShareSiteDialog';
import { SitePanel } from './SitePanel';
import { SiteVersionsDialog } from './SiteVersionsDialog';

interface Props {
  isMobile: boolean;
  /** Changes when a site is published, edited, or deleted. */
  version: number;
  onOpenChat: (sessionId: string, siteId: string) => void;
  /** Opens a chat with a prompt to review and send; a new one without a session. */
  onDraft: (prompt: string, sessionId?: string) => void;
  onToast: (msg: string) => void;
  onError: (e: unknown) => void;
}

const BUILD_PROMPT = 'Build me a website and publish it as a site. It should ';
/** Fewer sites than this are quicker to look through than to search. */
const SEARCH_FROM = 7;
/** The page size a card preview is drawn at before it is scaled down. */
const SHOT = { width: 1200, height: 750 };

/** A small live picture of a static site. It exists only while on screen, since each one runs the site's scripts. */
function Preview({ site }: { site: Site }) {
  const box = useRef<HTMLDivElement>(null);
  const [near, setNear] = useState(false);
  const [scale, setScale] = useState(0);
  const [loaded, setLoaded] = useState(false);
  const [canPreview, setCanPreview] = useState(false);
  const live = site.kind === 'static' && site.status === 'ready';
  useEffect(() => {
    const el = box.current;
    if (!el || !live) return;
    const seen = new IntersectionObserver(([entry]) => {
      setNear(entry.isIntersecting);
      if (!entry.isIntersecting) setLoaded(false);
    });
    const sized = new ResizeObserver(([entry]) => setScale(entry.contentRect.width / SHOT.width));
    seen.observe(el);
    sized.observe(el);
    return () => { seen.disconnect(); sized.disconnect(); };
  }, [live]);
  useEffect(() => {
    if (!live || !near) {
      setCanPreview(false);
      return;
    }
    let cancelled = false;
    fetch(site.preview_url, { method: 'HEAD', credentials: 'same-origin' })
      .then((res) => {
        if (cancelled) return;
        const ct = res.headers.get('content-type') || '';
        setCanPreview(res.ok && ct.includes('text/html'));
      })
      .catch(() => { if (!cancelled) setCanPreview(false); });
    return () => { cancelled = true; };
  }, [live, near, site.preview_url, site.updated_at]);
  const Icon = site.status === 'missing' ? MissingIcon : site.kind === 'server' ? ServerIcon : WebAssetIcon;
  return (
    <Box ref={box} aria-hidden sx={{ position: 'relative', aspectRatio: `${SHOT.width} / ${SHOT.height}`, borderRadius: '20px', overflow: 'hidden', bgcolor: m3Tokens.surfaceContainerHigh, display: 'grid', placeItems: 'center' }}>
      <ShapeIcon size={88}><Icon /></ShapeIcon>
      {live && near && canPreview && scale > 0 && (
        <Box
          component="iframe" key={site.updated_at} src={site.preview_url} title="" sandbox="allow-scripts" tabIndex={-1} inert onLoad={() => setLoaded(true)}
          sx={{ position: 'absolute', top: 0, left: 0, border: 0, bgcolor: '#fff', pointerEvents: 'none', transformOrigin: '0 0', transition: `opacity ${motion.effects}` }}
          style={{ ...SHOT, transform: `scale(${scale})`, opacity: loaded ? 1 : 0 }}
        />
      )}
    </Box>
  );
}

interface CardProps {
  site: Site;
  selected: boolean;
  onPreview: () => void;
  onShare: () => void;
  onMenu: (anchor: HTMLElement) => void;
}

function SiteCard({ site, selected, onPreview, onShare, onMenu }: CardProps) {
  const up = isUp(site);
  return (
    <Box
      component="li"
      sx={{
        display: 'flex', flexDirection: 'column', minWidth: 0, p: 1, borderRadius: '28px', bgcolor: selected ? m3Tokens.secondaryContainer : m3Tokens.surfaceContainerLow, color: selected ? m3Tokens.onSecondaryContainer : m3Tokens.onSurface,
        transition: `border-radius ${motion.fast}, background-color ${motion.effects}`,
        '&:hover': { bgcolor: selected ? m3Tokens.secondaryContainer : m3Tokens.surfaceContainer },
        '&:has(> button:active)': { borderRadius: '20px' },
      }}
    >
      <ButtonBase
        onClick={onPreview} aria-label={`Preview ${site.title}`} aria-pressed={selected}
        sx={{ display: 'flex', flexDirection: 'column', justifyContent: 'flex-start', alignItems: 'stretch', width: '100%', flex: 1, borderRadius: '20px', textAlign: 'left', '&.Mui-focusVisible': { outline: `3px solid ${m3Tokens.tertiary}`, outlineOffset: 2 } }}
      >
        <Preview site={site} />
        <Box sx={{ px: 1, pt: 1.5 }}>
          <Typography component="h2" variant="subtitle1" noWrap>{site.title}</Typography>
          {site.description && <Typography variant="body2" sx={{ opacity: 0.8, display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden' }}>{site.description}</Typography>}
        </Box>
      </ButtonBase>
      <Stack direction="row" alignItems="center" sx={{ pl: 1, minHeight: 48 }}>
        <Box sx={{ flex: 1, minWidth: 0 }}>
          <Typography variant="caption" component="p" noWrap sx={{ fontWeight: 600, lineHeight: 1.4, color: up ? 'inherit' : 'error.main' }}>{siteStatus(site)}</Typography>
          <Typography variant="caption" component="p" noWrap sx={{ lineHeight: 1.4, opacity: 0.8 }}>Updated {ago(site.updated_at)}</Typography>
        </Box>
        {isPublic(site) && <Chip size="small" label="Public" sx={{ ml: 0.5 }} />}
        {isShared(site) && <Chip size="small" label="Shared" sx={{ ml: 0.5 }} />}
        <Tooltip title="Share"><IconButton aria-label={`Share ${site.title}`} onClick={onShare}><ShareIcon fontSize="small" /></IconButton></Tooltip>
        <IconButton aria-label={`More actions for ${site.title}`} aria-haspopup="menu" onClick={(e) => onMenu(e.currentTarget)}><MoreVertIcon fontSize="small" /></IconButton>
      </Stack>
    </Box>
  );
}

function RenameDialog({ site, onClose, onSave }: { site: Site; onClose: () => void; onSave: (title: string) => void }) {
  const [title, setTitle] = useState(site.title);
  const next = title.trim();
  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="xs">
      <form onSubmit={(e) => { e.preventDefault(); if (next) onSave(next); }}>
        <DialogTitle>Rename site</DialogTitle>
        <DialogContent><TextField autoFocus fullWidth label="Name" value={title} onChange={(e) => setTitle(e.target.value)} sx={{ mt: 1 }} /></DialogContent>
        <DialogActions sx={{ px: 3, pb: 2.5 }}>
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" variant="contained" disabled={!next}>Save</Button>
        </DialogActions>
      </form>
    </Dialog>
  );
}

export function SitesView({ isMobile, version, onOpenChat, onDraft, onToast, onError }: Props) {
  const active = useViewActive();
  const wide = useMediaQuery('(min-width:1200px)');
  const [sites, setSites] = useState<Site[] | null>(null);
  const [query, setQuery] = useState('');
  const [filter, setFilter] = useState<SiteFilter>('all');
  const [previewId, setPreviewId] = useState<string | null>(null);
  const [sharingId, setSharingId] = useState<string | null>(null);
  const [versionsId, setVersionsId] = useState<string | null>(null);
  const [menu, setMenu] = useState<{ anchor: HTMLElement; site: Site } | null>(null);
  const [menuOpen, setMenuOpen] = useState(false);
  const [renaming, setRenaming] = useState<Site | null>(null);
  const [deleting, setDeleting] = useState<Site | null>(null);
  const [failed, setFailed] = useState(false);

  const load = useCallback(async () => {
    try {
      setSites((await api.sites()).sites ?? []);
      setFailed(false);
    } catch (e) {
      setFailed(true);
      onError(e);
    }
  }, [onError]);
  // Servers start and stop without telling, so coming back to the page checks again.
  useEffect(() => { if (active) void load(); }, [active, load, version]);

  const act = async (fn: () => Promise<unknown>, done: string) => {
    try {
      await fn();
      onToast(done);
      await load();
    } catch (e) {
      onError(e);
    }
  };
  const update = (next: Site) => setSites((prev) => prev && prev.map((s) => (s.id === next.id ? next : s)));
  const choose = (fn: (site: Site) => void) => () => {
    setMenuOpen(false);
    if (menu) fn(menu.site);
  };
  const linkOf = (s: Site) => new URL(s.public_url || s.preview_url, location.href).href;

  const build = <Button variant="contained" startIcon={<AddIcon />} onClick={() => onDraft(BUILD_PROMPT)}>Build a site</Button>;
  const searchable = (sites?.length ?? 0) >= SEARCH_FROM;
  const shown = sites && (searchable ? filterSites(sites, query, filter) : sites);
  const sharing = sites?.find((s) => s.id === sharingId);
  const versionsOf = sites?.find((s) => s.id === versionsId);

  return (
    <Stack direction="row" sx={{ flex: 1, minHeight: 0, minWidth: 0 }}>
      <Page
        title="Sites" width={1200}
        actions={sites && sites.length > 0 && (
          <>
            <Tooltip title="Refresh"><IconButton aria-label="Refresh sites" onClick={() => void load()}><RefreshIcon /></IconButton></Tooltip>
            {build}
          </>
        )}
      >
        {!sites && !failed && <Box sx={{ py: 10, display: 'grid', placeItems: 'center' }}><Loader label="Loading sites" /></Box>}
        {!sites && failed && (
          <Stack alignItems="center" spacing={2} sx={{ py: 10 }}>
            <Typography color="text.secondary">Your sites could not be loaded.</Typography>
            <Button variant="outlined" startIcon={<RefreshIcon />} onClick={() => void load()}>Retry</Button>
          </Stack>
        )}
        {sites?.length === 0 && (
          <EmptyState icon={<WebAssetIcon />} title="No sites yet" action={build}><Box component="span" sx={{ textWrap: 'balance', display: 'inline-block' }}>Describe a page or app in a chat, and Chaski builds it and shows it here.</Box></EmptyState>
        )}
        {searchable && (
          <Stack direction={{ xs: 'column', sm: 'row' }} alignItems={{ sm: 'center' }} gap={1.5} sx={{ mb: 2 }}>
            <Box sx={{ flex: 1 }}><SearchField label="Search sites" value={query} onChange={setQuery} autoFocus={false} clearable /></Box>
            <ToggleButtonGroup exclusive value={filter} onChange={(_, next: SiteFilter | null) => next && setFilter(next)} aria-label="Show">
              <ToggleButton value="all">All</ToggleButton>
              <ToggleButton value="public">Public</ToggleButton>
              <ToggleButton value="shared">Shared</ToggleButton>
            </ToggleButtonGroup>
          </Stack>
        )}
        {searchable && shown?.length === 0 && (
          <Stack role="status" alignItems="center" spacing={1} sx={{ py: 6 }}>
            <Typography color="text.secondary">No sites match.</Typography>
            <Button onClick={() => { setQuery(''); setFilter('all'); }}>Show all sites</Button>
          </Stack>
        )}
        {shown && shown.length > 0 && (
          <Box component="ul" sx={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(min(100%, 280px), 1fr))', gap: 2, listStyle: 'none', p: 0, m: 0 }}>
            {shown.map((site) => (
              <SiteCard
                key={site.id} site={site} selected={previewId === site.id}
                onPreview={() => setPreviewId(site.id)} onShare={() => setSharingId(site.id)}
                onMenu={(anchor) => { setMenu({ anchor, site }); setMenuOpen(true); }}
              />
            ))}
          </Box>
        )}
      </Page>

      <SitePanel
        open={active && previewId !== null} isMobile={isMobile} docked={wide} siteId={previewId} version={version}
        onAsk={(prompt, site) => onDraft(prompt, site.session_id)}
        onClose={() => setPreviewId(null)} onToast={onToast} onError={onError}
      />

      <Menu anchorEl={menu?.anchor} open={menuOpen} onClose={() => setMenuOpen(false)}>
        <MenuItem onClick={choose((s) => window.open(linkOf(s), '_blank', 'noopener,noreferrer'))}><ListItemIcon><OpenInNewIcon fontSize="small" /></ListItemIcon><ListItemText>Open in new tab</ListItemText></MenuItem>
        <MenuItem onClick={choose((s) => void copyText(linkOf(s)).then((ok) => onToast(ok ? 'Copied link' : 'Copying is blocked by the browser')))}>
          <ListItemIcon><ContentCopyIcon fontSize="small" /></ListItemIcon><ListItemText>{menu && isPublic(menu.site) ? 'Copy public link' : 'Copy preview link'}</ListItemText>
        </MenuItem>
        {menu?.site.session_id && <MenuItem onClick={choose((s) => onOpenChat(s.session_id!, s.id))}><ListItemIcon><ChatIcon fontSize="small" /></ListItemIcon><ListItemText>Go to chat</ListItemText></MenuItem>}
        {menu?.site.kind === 'static' && <MenuItem onClick={choose((s) => setVersionsId(s.id))}><ListItemIcon><HistoryIcon fontSize="small" /></ListItemIcon><ListItemText>Versions</ListItemText></MenuItem>}
        <MenuItem onClick={choose(setRenaming)}><ListItemIcon><EditIcon fontSize="small" /></ListItemIcon><ListItemText>Rename</ListItemText></MenuItem>
        <Divider />
        <MenuItem onClick={choose(setDeleting)} sx={{ color: 'error.main' }}><ListItemIcon sx={{ color: 'inherit' }}><DeleteIcon fontSize="small" /></ListItemIcon><ListItemText>Delete</ListItemText></MenuItem>
      </Menu>

      {sharing && <ShareSiteDialog open site={sharing} onClose={() => setSharingId(null)} onUpdated={update} onToast={onToast} onError={onError} />}
      {versionsOf && <SiteVersionsDialog site={versionsOf} version={version} onClose={() => setVersionsId(null)} onUpdated={update} onToast={onToast} onError={onError} />}
      {renaming && <RenameDialog site={renaming} onClose={() => setRenaming(null)} onSave={(title) => { const s = renaming; setRenaming(null); void act(() => api.updateSite(s.id, { title }), 'Renamed'); }} />}
      <ConfirmDialog
        open={Boolean(deleting)} title="Delete this site?" confirmLabel="Delete"
        body={`“${deleting?.title}” is removed from Sites, and its links and group shares stop working. Its saved versions are deleted. The project files stay on disk.`}
        onClose={() => setDeleting(null)}
        onConfirm={() => {
          const s = deleting;
          setDeleting(null);
          if (!s) return;
          if (previewId === s.id) setPreviewId(null);
          void act(() => api.deleteSite(s.id), `Deleted ${s.title}`);
        }}
      />
    </Stack>
  );
}
