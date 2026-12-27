import { useCallback, useEffect, useRef, useState } from 'react';
import { Box, Button, ButtonBase, Drawer, IconButton, Popover, Stack, Typography } from '@mui/material';
import ApprovalIcon from '@mui/icons-material/FrontHandOutlined';
import DoneIcon from '@mui/icons-material/CheckCircleOutline';
import CloseIcon from '@mui/icons-material/Close';
import { ago } from '../lib/format';
import { m3Tokens } from '../theme/m3';
import type { Notice } from '../types';

interface Props {
  /** The bell that was clicked. Null while closed. */
  anchor: HTMLElement | null;
  isMobile: boolean;
  notices: Notice[];
  onOpen: (n: Notice) => void;
  onDismiss: (n: Notice) => void;
  onReadAll: () => void;
  onClose: () => void;
}

const DISMISSED_KEY = 'chaski.dismissedNotices';

function loadDismissed(): Set<number> {
  try {
    const raw = JSON.parse(localStorage.getItem(DISMISSED_KEY) || '[]');
    if (Array.isArray(raw)) return new Set(raw.filter((x): x is number => typeof x === 'number'));
  } catch { /* ignore */ }
  return new Set();
}

function saveDismissed(ids: Set<number>) {
  try {
    localStorage.setItem(DISMISSED_KEY, JSON.stringify([...ids].slice(-100)));
  } catch { /* ignore */ }
}

function RowContent({ notice: n, onClick, onDismissClick }: { notice: Notice; onClick: () => void; onDismissClick?: () => void }) {
  const Icon = n.urgent ? ApprovalIcon : DoneIcon;
  return (
    <Box sx={{ display: 'flex', alignItems: 'center', width: '100%', bgcolor: m3Tokens.surfaceContainerHigh, borderRadius: 4, '&:hover .dismiss-btn, &:focus-within .dismiss-btn': { opacity: 1 } }}>
      <ButtonBase onClick={onClick} sx={{ flex: 1, minWidth: 0, px: 1.5, py: 1, gap: 1.5, borderRadius: 4, alignItems: 'flex-start', justifyContent: 'flex-start', textAlign: 'left', '&:hover, &.Mui-focusVisible': { bgcolor: m3Tokens.surfaceContainerHighest } }}>
        <Icon color={n.urgent ? 'primary' : 'inherit'} sx={{ fontSize: 20, mt: 0.25, ...(!n.urgent && { color: 'text.secondary' }) }} />
        <Box sx={{ flex: 1, minWidth: 0 }}>
          <Stack direction="row" alignItems="baseline" spacing={1}>
            <Typography variant="body2" fontWeight={n.read_at ? 450 : 650} noWrap sx={{ flex: 1 }}>{n.title}</Typography>
            <Typography variant="caption" color="text.secondary" sx={{ flexShrink: 0 }}>{ago(n.created_at)}</Typography>
          </Stack>
          <Typography variant="caption" color="text.secondary" component="p" sx={{ display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden', overflowWrap: 'anywhere' }}>{n.body}</Typography>
        </Box>
        <Box {...(!n.read_at && { role: 'img', 'aria-label': 'Unread' })} sx={{ mt: 0.75, width: 10, height: 10, flexShrink: 0, borderRadius: 9, bgcolor: n.read_at ? 'transparent' : m3Tokens.primary }} />
      </ButtonBase>
      {onDismissClick && (
        <IconButton
          size="small"
          className="dismiss-btn"
          aria-label={`Dismiss ${n.title}`}
          onClick={onDismissClick}
          sx={{ mr: 0.5, flexShrink: 0, color: 'text.secondary', opacity: { xs: 0.7, md: 0 }, transition: 'opacity 150ms ease' }}
        >
          <CloseIcon sx={{ fontSize: 18 }} />
        </IconButton>
      )}
    </Box>
  );
}

/**
 * Swipe-to-dismiss row using native CSS Scroll Snap (3-column track) + IntersectionObserver
 * with an accessible dismiss button alternative (WCAG 2.5.1).
 */
function SwipeableRow({ notice: n, onOpen, onCommit }: { notice: Notice; onOpen: () => void; onCommit: (n: Notice) => void }) {
  const itemRef = useRef<HTMLLIElement>(null);
  const trackRef = useRef<HTMLDivElement>(null);
  const contentRef = useRef<HTMLDivElement>(null);
  const removingRef = useRef(false);

  const commit = useCallback(async (direction: 'left' | 'right', rect?: DOMRect, rootRect?: DOMRect) => {
    if (removingRef.current) return;
    removingRef.current = true;
    const item = itemRef.current;
    const content = contentRef.current;
    const track = trackRef.current;
    if (!item || !content || !track) {
      onCommit(n);
      return;
    }

    const r = rect ?? content.getBoundingClientRect();
    const rr = rootRect ?? track.getBoundingClientRect();
    const reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    const opts: KeyframeAnimationOptions = { duration: reduce ? 120 : 240, easing: 'ease', fill: 'forwards' };
    const x = r.x - rr.x;
    const translate = direction === 'left' ? r.width - x : -(x + r.width);

    item.classList.add('is-removing');
    item.animate([{ height: `${r.height}px` }, { height: '0px' }], opts);
    if (!reduce) content.animate([{ translate: `${translate}px` }], opts);
    await Promise.allSettled(item.getAnimations({ subtree: true }).map((a) => a.finished));
    onCommit(n);
  }, [n, onCommit]);

  useEffect(() => {
    const item = itemRef.current;
    const track = trackRef.current;
    const content = contentRef.current;
    if (!item || !track || !content) return;

    item.classList.add('is-initialized');

    const needsScrollWorkaround = !CSS.supports('scroll-initial-target', 'nearest');
    let ro: ResizeObserver | null = null;
    if (needsScrollWorkaround) {
      track.scrollLeft = track.clientWidth;
      ro = new ResizeObserver(() => {
        if (!removingRef.current) track.scrollLeft = track.clientWidth;
      });
      ro.observe(track);
    }

    const activateThreshold = 0.8;
    const commitThreshold = 0.2;
    const io = new IntersectionObserver((entries) => {
      const entry = entries.at(-1);
      if (!entry || !entry.rootBounds) return;
      const ratio = entry.intersectionRatio;
      const direction: 'left' | 'right' = (entry.boundingClientRect.x - entry.rootBounds.x) > 0 ? 'left' : 'right';

      if (ratio < commitThreshold) {
        ro?.disconnect();
        io.disconnect();
        void commit(direction, entry.boundingClientRect, entry.rootBounds);
        return;
      }

      item.classList.toggle('is-activating', ratio < activateThreshold);
      if (entry.boundingClientRect.x !== entry.rootBounds.x) {
        item.dataset.swipeDirection = direction;
      }
    }, {
      root: track,
      threshold: [commitThreshold, activateThreshold],
    });

    io.observe(content);
    return () => {
      ro?.disconnect();
      io.disconnect();
    };
  }, [commit]);

  return (
    <Box component="li" ref={itemRef} className="notice-swipe-item" sx={{ position: 'relative', contain: 'content', borderRadius: 4, my: 0.25 }}>
      <div ref={trackRef} className="notice-swipe-track">
        <div ref={contentRef} className="notice-swipe-content">
          <RowContent notice={n} onClick={onOpen} onDismissClick={() => void commit('right')} />
        </div>
      </div>
    </Box>
  );
}

const SWIPE_STYLES = `
.notice-swipe-list {
  list-style: none;
  margin: 0;
  padding: 0;
}
.notice-swipe-item.is-initialized .notice-swipe-track {
  display: grid;
  grid-template-columns: 100% 100% 100%;
  overflow: scroll clip;
  overscroll-behavior-x: none;
  scrollbar-width: none;
  scroll-snap-type: x mandatory;
}
.notice-swipe-item.is-initialized .notice-swipe-track::-webkit-scrollbar {
  display: none;
}
.notice-swipe-item.is-initialized .notice-swipe-track::before,
.notice-swipe-item.is-initialized .notice-swipe-track::after {
  content: '';
  scroll-snap-align: start;
  background-color: var(--swipe-bg);
}
.notice-swipe-content {
  position: relative;
  z-index: 2;
  scroll-snap-align: start;
}
.notice-swipe-item.is-initialized .notice-swipe-content {
  scroll-initial-target: nearest;
}
.notice-swipe-item.is-initialized::before,
.notice-swipe-item.is-initialized::after {
  content: '';
  position: absolute;
  z-index: 1;
  width: 22px;
  height: 22px;
  top: 50%;
  translate: 0 -50%;
  transition: scale 180ms ease, opacity 180ms ease;
  background: var(--swipe-fg);
  mask: url("data:image/svg+xml;utf8,<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='black'><path d='M9 16.2 4.8 12l-1.4 1.4L9 19 21 7l-1.4-1.4z'/></svg>") center / contain no-repeat;
}
.notice-swipe-item.is-initialized::before { left: 20px; }
.notice-swipe-item.is-initialized::after { right: 20px; }
.notice-swipe-item.is-activating::before,
.notice-swipe-item.is-activating::after {
  scale: 1.25;
}
.notice-swipe-item.is-removing::before,
.notice-swipe-item.is-removing::after {
  scale: 0.6;
  opacity: 0;
}
.notice-swipe-item.is-activating[data-swipe-direction="left"]::after,
.notice-swipe-item.is-activating[data-swipe-direction="right"]::before {
  visibility: hidden;
}
@media (prefers-reduced-motion: reduce) {
  .notice-swipe-item.is-activating::before,
  .notice-swipe-item.is-activating::after {
    scale: 1;
  }
}
`;

/** Past notifications: beside the bell, or as a sheet from the bottom of a phone. */
export function NoticePanel({ anchor, isMobile, notices, onOpen, onDismiss, onReadAll, onClose }: Props) {
  const [dismissed, setDismissed] = useState<Set<number>>(loadDismissed);
  const [status, setStatus] = useState('');

  const handleDismiss = useCallback((n: Notice) => {
    setDismissed((prev) => {
      const next = new Set(prev);
      next.add(n.id);
      saveDismissed(next);
      return next;
    });
    setStatus(`${n.title} dismissed`);
    onDismiss(n);
  }, [onDismiss]);

  const visible = notices.filter((n) => !dismissed.has(n.id));

  const content = (
    <>
      {isMobile && <style>{SWIPE_STYLES}</style>}
      <Stack direction="row" alignItems="center" sx={{ pl: 2.5, pr: 1.5, minHeight: 60, flexShrink: 0 }}>
        <Typography component="h2" variant="h6" sx={{ flex: 1 }}>Notifications</Typography>
        {visible.some((n) => !n.read_at) && <Button size="small" onClick={onReadAll}>Mark all as read</Button>}
      </Stack>
      <Box
        sx={{
          overflow: 'auto',
          px: 1,
          pb: isMobile ? 'calc(8px + env(safe-area-inset-bottom, 0px))' : 1,
          '--swipe-bg': m3Tokens.secondaryContainer,
          '--swipe-fg': m3Tokens.onSecondaryContainer,
        }}
      >
        {isMobile ? (
          <ul className="notice-swipe-list" role="list" aria-label="Notifications">
            {visible.map((n) => (
              <SwipeableRow key={n.id} notice={n} onOpen={() => onOpen(n)} onCommit={handleDismiss} />
            ))}
          </ul>
        ) : (
          visible.map((n) => (
            <Box key={n.id} sx={{ my: 0.25 }}>
              <RowContent notice={n} onClick={() => onOpen(n)} onDismissClick={() => handleDismiss(n)} />
            </Box>
          ))
        )}
        {!visible.length && (
          <Typography variant="body2" color="text.secondary" sx={{ px: 1.5, pb: 1.5 }}>
            Nothing yet. When Chaski finishes something or needs your approval, it shows up here.
          </Typography>
        )}
        <Box role="status" sx={{ position: 'absolute', width: 1, height: 1, overflow: 'hidden', clipPath: 'inset(50%)' }}>
          {status}
        </Box>
      </Box>
    </>
  );
  const paper = { display: 'flex', flexDirection: 'column', bgcolor: m3Tokens.surfaceContainerHigh } as const;
  if (isMobile) {
    return (
      <Drawer
        anchor="bottom"
        open={Boolean(anchor)}
        onClose={onClose}
        slotProps={{ paper: { 'aria-label': 'Notifications', sx: { ...paper, maxHeight: '75dvh', borderRadius: '28px 28px 0 0' } } }}
      >
        {content}
      </Drawer>
    );
  }
  return (
    <Popover
      open={Boolean(anchor)} anchorEl={anchor} onClose={onClose}
      anchorOrigin={{ vertical: 'top', horizontal: 'right' }} transformOrigin={{ vertical: 'top', horizontal: 'left' }}
      slotProps={{ paper: { role: 'dialog', 'aria-label': 'Notifications', sx: { ...paper, width: 400, maxHeight: 'min(560px, 80dvh)', ml: 1, borderRadius: '24px' } } }}
    >
      {content}
    </Popover>
  );
}
