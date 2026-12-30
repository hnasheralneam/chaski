import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { Box, Button, Drawer, IconButton, Stack, ToggleButton, ToggleButtonGroup, Tooltip, Typography } from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import HistoryIcon from '@mui/icons-material/History';
import FullIcon from '@mui/icons-material/FitScreenOutlined';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import PhoneIcon from '@mui/icons-material/PhoneIphoneOutlined';
import RefreshIcon from '@mui/icons-material/Refresh';
import ShareIcon from '@mui/icons-material/ShareOutlined';
import TabletIcon from '@mui/icons-material/TabletMacOutlined';
import UnavailableIcon from '@mui/icons-material/CloudOffOutlined';
import { api, ApiError } from '../api';
import { fixPrompt, isUp, siteStatus } from '../lib/sites';
import { m3Tokens, slideIn } from '../theme/m3';
import { RIGHT_SIDEBAR_KEY, RIGHT_SIDEBAR_MAX, RIGHT_SIDEBAR_MIN } from '../lib/sidebarWidth';
import { ResizeHandle, useSidebarWidth } from './ResizeHandle';
import type { Site } from '../types';
import { Loader, ShapeIcon } from './Shapes';
import { ShareSiteDialog } from './ShareSiteDialog';
import { SiteVersionsDialog } from './SiteVersionsDialog';

interface PanelProps {
  open: boolean;
  isMobile: boolean;
  docked: boolean;
  /** Local Chaski site ID (shows Share/visibility controls and live status). */
  siteId?: string | null;
  /** Direct URL for viewing a remote shared site (e.g. from a Relay group card). */
  externalUrl?: string | null;
  title?: string;
  /** Changes when any site does, so the panel follows along. */
  version?: number;
  /** Puts a prompt in a chat, for a site that needs repair. */
  onAsk?: (prompt: string, site: Site) => void;
  onClose: () => void;
  onToast: (msg: string) => void;
  onError: (e: unknown) => void;
}

/** Page widths to try a site at, in CSS pixels. Full uses the panel as it is. */
const WIDTHS = { phone: 390, tablet: 820, full: 0 };
type Device = keyof typeof WIDTHS;

const DEVICES: { device: Device; label: string; Icon: typeof PhoneIcon }[] = [
  { device: 'phone', label: 'Phone width', Icon: PhoneIcon },
  { device: 'tablet', label: 'Tablet width', Icon: TabletIcon },
  { device: 'full', label: 'Full width', Icon: FullIcon },
];

function Unavailable({ title, body, children }: { title: string; body: string; children?: ReactNode }) {
  return (
    <Stack role="status" alignItems="center" justifyContent="center" sx={{ height: '100%', p: 3, textAlign: 'center' }}>
      <ShapeIcon size={104}><UnavailableIcon /></ShapeIcon>
      <Typography component="h3" variant="h6" sx={{ mt: 2 }}>{title}</Typography>
      <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5, mb: 2.5, maxWidth: 360 }}>{body}</Typography>
      <Stack direction="row" flexWrap="wrap" justifyContent="center" gap={1}>{children}</Stack>
    </Stack>
  );
}

/** The site itself, drawn at the chosen width and scaled down when the panel is narrower. */
function Frame({ src, title, device }: { src: string; title: string; device: Device }) {
  const box = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ w: 0, h: 0 });
  const [loaded, setLoaded] = useState(false);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const observer = new ResizeObserver(([entry]) => setSize({ w: entry.contentRect.width, h: entry.contentRect.height }));
    observer.observe(el);
    return () => observer.disconnect();
  }, []);
  const width = WIDTHS[device] || size.w;
  const scale = width > size.w && width > 0 ? size.w / width : 1;
  return (
    <Box ref={box} sx={{ position: 'relative', height: '100%', overflow: 'hidden' }}>
      <Box
        component="iframe" src={src} title={title} onLoad={() => setLoaded(true)}
        sandbox="allow-scripts allow-forms allow-popups allow-downloads allow-modals"
        style={{ width: width || '100%', height: scale < 1 ? size.h / scale : '100%', left: scale < 1 ? 0 : `calc(50% - ${width / 2}px)`, transform: scale < 1 ? `scale(${scale})` : undefined }}
        sx={{ position: 'absolute', top: 0, border: 0, display: 'block', transformOrigin: '0 0', bgcolor: '#fff' }}
      />
      {!loaded && <Box sx={{ position: 'absolute', inset: 0, display: 'grid', placeItems: 'center', bgcolor: m3Tokens.surface }}><Loader label="Loading site" /></Box>}
    </Box>
  );
}

export function SitePanel({ open, isMobile, docked, siteId, externalUrl, title, version = 0, onAsk, onClose, onToast, onError }: PanelProps) {
  const [loadedSite, setSite] = useState<Site | null>(null);
  const [gone, setGone] = useState('');
  const [reloads, setReloads] = useState(0);
  const [device, setDevice] = useState<Device>('full');
  const [shareOpen, setShareOpen] = useState(false);
  const [versionsOpen, setVersionsOpen] = useState(false);
  const asideRef = useRef<HTMLDivElement>(null);
  const { width: panelWidth, setWidth: setPanelWidth, commitWidth: commitPanelWidth, resetWidth: resetPanelWidth } = useSidebarWidth(RIGHT_SIDEBAR_KEY, RIGHT_SIDEBAR_MIN, RIGHT_SIDEBAR_MAX);
  // The last site stays in state until the next one has loaded, and must not show under its name.
  const site = loadedSite?.id === siteId ? loadedSite : null;
  const missing = Boolean(siteId) && gone === siteId;

  const requestRef = useRef(0);
  const loadSite = useCallback(async () => {
    if (!siteId) return;
    const request = ++requestRef.current;
    try {
      const next = await api.getSite(siteId);
      if (request !== requestRef.current) return;
      setSite(next);
      setGone('');
    } catch (e) {
      if (request !== requestRef.current) return;
      if (e instanceof ApiError && e.status === 404) setGone(siteId);
      else onError(e);
    }
  }, [siteId, onError]);

  useEffect(() => {
    if (open) void loadSite();
  }, [open, loadSite, version]);

  const reload = () => {
    setReloads((n) => n + 1);
    void loadSite();
  };

  // The page only allows frames of this server, so a site hosted elsewhere opens in its own tab.
  const elsewhere = Boolean(externalUrl) && new URL(externalUrl!, location.href).origin !== location.origin;
  const src = externalUrl || site?.preview_url || '';
  const fullUrl = externalUrl || site?.public_url || site?.preview_url || '';
  const heading = site?.title || title || siteId || 'Site preview';
  const showFrame = Boolean(src) && !elsewhere && !missing && (!site || isUp(site));
  const openFull = () => window.open(fullUrl, '_blank', 'noopener,noreferrer');

  const content = () => {
    if (missing) return <Unavailable title="This site was removed" body="It is no longer registered. Ask Chaski to publish it again if you still need it." />;
    if (elsewhere) {
      return (
        <Unavailable title="Hosted outside this server" body="For your safety, Chaski only previews sites from its own server here.">
          <Button variant="contained" startIcon={<OpenInNewIcon />} onClick={openFull}>Open in new tab</Button>
        </Unavailable>
      );
    }
    if (site && !isUp(site)) {
      return (
        <Unavailable
          title={siteStatus(site)}
          body={site.status === 'missing' ? 'The folder with this site’s files was moved or deleted.' : `Nothing is answering on port ${site.port}, so there is no page to show.`}
        >
          <Button variant="outlined" startIcon={<RefreshIcon />} onClick={reload}>Retry</Button>
          {onAsk && <Button variant="contained" onClick={() => onAsk(fixPrompt(site), site)}>Ask Chaski to fix it</Button>}
        </Unavailable>
      );
    }
    // A publish changes updated_at, which loads the new version.
    if (showFrame) return <Frame key={`${src} ${site?.updated_at ?? ''} ${reloads}`} src={src} title={heading} device={isMobile ? 'full' : device} />;
    return <Box sx={{ height: '100%', display: 'grid', placeItems: 'center' }}><Loader label="Loading site" /></Box>;
  };

  const body = (
    <Stack sx={{ flex: 1, minHeight: 0, px: 1.5, pb: 1.5, overflow: 'hidden' }}>
      <Stack direction="row" alignItems="center" spacing={0.5} sx={{ minHeight: { xs: 56, md: 76 }, pl: 1, flexShrink: 0 }}>
        <Box sx={{ flex: 1, minWidth: 0 }}>
          <Typography component="h2" variant="subtitle1" noWrap title={heading}>{heading}</Typography>
          {site && !missing && <Typography variant="caption" color={isUp(site) ? 'text.secondary' : 'error'} component="p" noWrap>{siteStatus(site)}{site.public_url ? ', public' : ''}</Typography>}
        </Box>
        {site?.kind === 'static' && !missing && <Tooltip title="Versions"><IconButton aria-label="Versions" onClick={() => setVersionsOpen(true)}><HistoryIcon /></IconButton></Tooltip>}
        {site && !missing && <Button size="small" variant="contained" startIcon={<ShareIcon />} onClick={() => setShareOpen(true)}>Share</Button>}
        <Tooltip title="Close"><IconButton aria-label="Close site preview" onClick={onClose}><CloseIcon /></IconButton></Tooltip>
      </Stack>

      <Box sx={{ flex: 1, minHeight: 0, borderRadius: '20px', overflow: 'hidden', bgcolor: m3Tokens.surface }}>{content()}</Box>

      {showFrame && (
        <Stack role="toolbar" aria-label="Preview" direction="row" alignItems="center" spacing={0.5} sx={{ alignSelf: 'center', mt: 1.5, p: 0.75, borderRadius: '28px', bgcolor: m3Tokens.surfaceContainerHigh, flexShrink: 0 }}>
          {!isMobile && (
            <ToggleButtonGroup exclusive value={device} onChange={(_, next: Device | null) => next && setDevice(next)} aria-label="Preview width">
              {DEVICES.map(({ device: d, label, Icon }) => (
                <ToggleButton key={d} value={d} aria-label={label} title={label}><Icon fontSize="small" /></ToggleButton>
              ))}
            </ToggleButtonGroup>
          )}
          <Tooltip title="Reload"><IconButton aria-label="Reload preview" onClick={reload}><RefreshIcon /></IconButton></Tooltip>
          <Tooltip title="Open in new tab"><IconButton aria-label="Open in new tab" onClick={openFull}><OpenInNewIcon /></IconButton></Tooltip>
        </Stack>
      )}

      {site && <ShareSiteDialog open={shareOpen} site={site} onClose={() => setShareOpen(false)} onUpdated={setSite} onToast={onToast} onError={onError} />}
      {site && versionsOpen && <SiteVersionsDialog site={site} version={version} onClose={() => setVersionsOpen(false)} onUpdated={setSite} onToast={onToast} onError={onError} />}
    </Stack>
  );

  if (isMobile) {
    return (
      <Drawer
        anchor="bottom" open={open} onClose={onClose}
        slotProps={{ paper: { 'aria-label': 'Site preview', sx: { height: '86dvh', maxHeight: 'calc(100dvh - 32px)', borderRadius: '28px 28px 0 0', overflow: 'hidden', display: 'flex', flexDirection: 'column', pb: 'env(safe-area-inset-bottom, 0px)' } } }}
      >
        <Box sx={{ width: 36, height: 4, mt: 1, mx: 'auto', borderRadius: 2, bgcolor: m3Tokens.outlineVariant, flexShrink: 0 }} />
        {open && body}
      </Drawer>
    );
  }

  if (docked) {
    if (!open) return null;
    return (
      <>
        <ResizeHandle
          side="right"
          label="Resize Site preview"
          value={panelWidth}
          min={RIGHT_SIDEBAR_MIN}
          max={RIGHT_SIDEBAR_MAX}
          getStartWidth={() => asideRef.current?.getBoundingClientRect().width ?? 460}
          getMaxWidth={() => {
            const parentWidth = asideRef.current?.parentElement?.getBoundingClientRect().width ?? window.innerWidth;
            return Math.max(RIGHT_SIDEBAR_MIN, parentWidth - 320);
          }}
          onResize={setPanelWidth}
          onCommit={commitPanelWidth}
          onReset={resetPanelWidth}
        />
        <Stack
          ref={asideRef}
          component="aside"
          aria-label="Site preview"
          sx={{
            ...slideIn,
            width: panelWidth !== null ? `${panelWidth}px` : 'clamp(380px, 46%, 720px)',
            maxWidth: 'calc(100% - 320px)',
            minWidth: 0,
            minHeight: 0,
            flexShrink: 0,
            bgcolor: m3Tokens.surfaceContainerLow,
            borderRadius: '28px',
          }}
        >
          {body}
        </Stack>
      </>
    );
  }

  return (
    <Drawer anchor="right" open={open} onClose={onClose} slotProps={{ paper: { 'aria-label': 'Site preview', sx: { width: 'min(600px, 80vw)', display: 'flex', flexDirection: 'column', overflow: 'hidden' } } }}>
      {open && body}
    </Drawer>
  );
}
