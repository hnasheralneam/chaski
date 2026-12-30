import { useCallback, useEffect, useRef, useState } from 'react';
import { Box } from '@mui/material';
import { clampWidth, readSidebarWidth, saveSidebarWidth } from '../lib/sidebarWidth';
import { m3Tokens, motion } from '../theme/m3';

const SYNC_EVENT = 'chaski:sidebar-width';

interface SyncDetail {
  key: string;
  width: number | null;
}

export function useSidebarWidth(key: string, min: number, max: number) {
  const [width, setWidthState] = useState<number | null>(() => readSidebarWidth(key, min, max));

  useEffect(() => {
    const onSync = (e: Event) => {
      const detail = (e as CustomEvent<SyncDetail>).detail;
      if (detail?.key !== key) return;
      setWidthState(detail.width === null ? null : clampWidth(detail.width, min, max));
    };
    window.addEventListener(SYNC_EVENT, onSync);
    return () => window.removeEventListener(SYNC_EVENT, onSync);
  }, [key, min, max]);

  const emit = useCallback((next: number | null) => {
    window.dispatchEvent(new CustomEvent<SyncDetail>(SYNC_EVENT, { detail: { key, width: next } }));
  }, [key]);

  const setWidth = useCallback((next: number) => {
    setWidthState(clampWidth(next, min, max));
  }, [min, max]);

  const commitWidth = useCallback((next: number) => {
    const clamped = clampWidth(next, min, max);
    saveSidebarWidth(key, clamped);
    setWidthState(clamped);
    emit(clamped);
  }, [key, min, max, emit]);

  const resetWidth = useCallback(() => {
    saveSidebarWidth(key, null);
    setWidthState(null);
    emit(null);
  }, [key, emit]);

  return { width, setWidth, commitWidth, resetWidth };
}

interface ResizeHandleProps {
  /** Edge of the sidebar being resized: 'left' for a left sidebar, 'right' for a right sidebar. */
  side: 'left' | 'right';
  label: string;
  value: number | null;
  min: number;
  max: number;
  /** Returns the panel's current rendered pixel width when a drag or key resize begins. */
  getStartWidth: () => number;
  /** Optionally caps width based on current container/viewport size. */
  getMaxWidth?: () => number;
  onResize: (width: number) => void;
  onCommit: (width: number) => void;
  onReset: () => void;
  /** Occupy the 12px gap between two rounded cards instead of overlapping the seam. */
  gap?: boolean;
}

const KEY_STEP = 16;
const KEY_STEP_LARGE = 48;

export function ResizeHandle({
  side,
  label,
  value,
  min,
  max,
  getStartWidth,
  getMaxWidth,
  onResize,
  onCommit,
  onReset,
  gap,
}: ResizeHandleProps) {
  const [dragging, setDragging] = useState(false);
  const dragRef = useRef<{ pointerId: number; startX: number; startWidth: number; maxWidth: number; lastWidth: number } | null>(null);

  const effectiveMax = () => Math.max(min, Math.min(max, getMaxWidth?.() ?? max));

  const handlePointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    e.preventDefault();
    const startWidth = getStartWidth();
    const maxWidth = effectiveMax();
    dragRef.current = { pointerId: e.pointerId, startX: e.clientX, startWidth, maxWidth, lastWidth: startWidth };
    setDragging(true);
    e.currentTarget.setPointerCapture(e.pointerId);
  };

  const handlePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (!drag || drag.pointerId !== e.pointerId) return;
    const delta = side === 'left' ? e.clientX - drag.startX : drag.startX - e.clientX;
    const next = clampWidth(drag.startWidth + delta, min, drag.maxWidth);
    if (next !== drag.lastWidth) {
      drag.lastWidth = next;
      onResize(next);
    }
  };

  const finishDrag = (e: React.PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (!drag || drag.pointerId !== e.pointerId) return;
    dragRef.current = null;
    setDragging(false);
    if (e.currentTarget.hasPointerCapture(e.pointerId)) {
      e.currentTarget.releasePointerCapture(e.pointerId);
    }
    if (drag.lastWidth !== drag.startWidth) {
      onCommit(drag.lastWidth);
    }
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (e.key === 'Home') {
      e.preventDefault();
      onReset();
      return;
    }
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    e.preventDefault();
    const step = e.shiftKey ? KEY_STEP_LARGE : KEY_STEP;
    const dir = (e.key === 'ArrowRight' ? 1 : -1) * (side === 'left' ? 1 : -1);
    const next = clampWidth(getStartWidth() + dir * step, min, effectiveMax());
    onCommit(next);
  };

  return (
    <>
      {dragging && (
        <Box
          aria-hidden="true"
          sx={{
            position: 'fixed',
            inset: 0,
            zIndex: 9999,
            cursor: 'col-resize',
            userSelect: 'none',
          }}
        />
      )}
      <Box
        role="separator"
        aria-orientation="vertical"
        aria-label={label}
        aria-valuemin={min}
        aria-valuemax={max}
        aria-valuenow={value ?? undefined}
        tabIndex={0}
        title="Drag to resize · Double-click to reset"
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={finishDrag}
        onPointerCancel={finishDrag}
        onDoubleClick={onReset}
        onKeyDown={handleKeyDown}
        sx={{
          position: 'relative',
          width: gap ? 12 : 10,
          mx: gap ? 0 : '-5px',
          flexShrink: 0,
          alignSelf: 'stretch',
          zIndex: 10,
          cursor: 'col-resize',
          touchAction: 'none',
          outline: 'none',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          userSelect: 'none',
          '&::after': {
            content: '""',
            width: 3,
            height: dragging ? 64 : 40,
            borderRadius: 2,
            bgcolor: dragging ? m3Tokens.primary : m3Tokens.outlineVariant,
            opacity: dragging ? 1 : 0,
            transition: `opacity ${motion.effects}, background-color ${motion.effects}, height ${motion.fast}`,
          },
          '&:hover::after, &:focus-visible::after': {
            opacity: 1,
          },
          '&:focus-visible::after': {
            bgcolor: m3Tokens.primary,
          },
        }}
      />
    </>
  );
}
