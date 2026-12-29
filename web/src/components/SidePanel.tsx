import type { ReactNode } from 'react';
import { Box, Drawer, Stack } from '@mui/material';
import { m3Tokens, slideIn } from '../theme/m3';

interface Props {
  open: boolean;
  isMobile: boolean;
  /** True when the window is wide enough to put the panel next to the chat. */
  docked: boolean;
  label: string;
  /** Takes more of the window, for pages that are read rather than watched. */
  wide?: boolean;
  onClose: () => void;
  children: ReactNode;
}

/** A plugin's page beside the chat: docked, as a drawer on narrow windows, or as a bottom sheet on phones. */
export function SidePanel({ open, isMobile, docked, label, wide, onClose, children }: Props) {
  if (isMobile) {
    return (
      <Drawer
        anchor="bottom" open={open} onClose={onClose}
        slotProps={{ paper: { 'aria-label': label, sx: { height: wide ? '90dvh' : '75dvh', maxHeight: 'calc(100dvh - 32px)', borderRadius: '24px 24px 0 0', bgcolor: m3Tokens.surface, overflow: 'hidden', display: 'flex', flexDirection: 'column', pb: 'env(safe-area-inset-bottom, 0px)' } } }}
      >
        <Box sx={{ display: 'flex', justifyContent: 'center', pt: 1, pb: 0.5, flexShrink: 0 }}>
          <Box sx={{ width: 36, height: 4, borderRadius: 2, bgcolor: m3Tokens.outlineVariant }} />
        </Box>
        <Stack sx={{ flex: 1, minHeight: 0 }}>{open && children}</Stack>
      </Drawer>
    );
  }
  if (docked) {
    if (!open) return null;
    return (
      <Stack component="aside" aria-label={label} sx={{ ...slideIn, width: wide ? 'clamp(420px, 52%, 960px)' : 'clamp(360px, 44%, 640px)', minWidth: 0, flexShrink: 0, minHeight: 0, borderLeft: `1px solid ${m3Tokens.outlineVariant}`, bgcolor: m3Tokens.surface }}>
        {children}
      </Stack>
    );
  }
  return (
    <Drawer anchor="right" open={open} onClose={onClose} slotProps={{ paper: { 'aria-label': label, sx: { width: wide ? 'min(720px, 85vw)' : 'min(560px, 60vw)', bgcolor: m3Tokens.surface, display: 'flex', flexDirection: 'column', overflow: 'hidden' } } }}>
      {open && children}
    </Drawer>
  );
}
