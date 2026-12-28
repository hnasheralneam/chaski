import { Suspense, lazy } from 'react';
import { Box, ButtonBase, Typography } from '@mui/material';
import DesktopIcon from '@mui/icons-material/DesktopWindowsOutlined';
import ExpandLessIcon from '@mui/icons-material/ExpandLess';
import { DESKTOP_PLUGIN_ID } from '../lib/desktop';
import { m3Tokens } from '../theme/m3';
import type { PluginSummary } from '../types';
import { Loader } from './Shapes';
import { SidePanel } from './SidePanel';

const PluginView = lazy(() => import('./PluginView').then((m) => ({ default: m.PluginView })));

interface PanelProps {
  open: boolean;
  isMobile: boolean;
  /** True when the desktop viewport is wide enough to dock the panel side-by-side. */
  docked: boolean;
  plugin: PluginSummary;
  onClose: () => void;
  onExpand: () => void;
  onStartChat: (prompt: string, title?: string) => void;
  onToast: (msg: string) => void;
  onPalette: () => void;
  onError: (e: unknown) => void;
}

/**
 * Embeds the Desktop VNC plugin UI alongside the chat on desktop, or as a
 * slide-up bottom sheet on mobile.
 */
export function DesktopPanel({ open, isMobile, docked, plugin, onClose, onExpand, onStartChat, onToast, onPalette, onError }: PanelProps) {
  const view = (
    <Suspense fallback={<Box sx={{ flex: 1, display: 'grid', placeItems: 'center' }}><Loader label="Loading desktop" /></Box>}>
      <PluginView
        key={DESKTOP_PLUGIN_ID}
        pluginId={DESKTOP_PLUGIN_ID}
        plugin={plugin}
        embedded
        onExpand={onExpand}
        onClose={onClose}
        onStartChat={onStartChat}
        onToast={onToast}
        onPalette={onPalette}
        onError={onError}
      />
    </Suspense>
  );

  return <SidePanel open={open} isMobile={isMobile} docked={docked} label="Desktop viewer" onClose={onClose}>{view}</SidePanel>;
}

interface PillProps {
  active: boolean;
  open: boolean;
  onClick: () => void;
}

/** Compact pill indicator shown on mobile so users can slide up the Desktop VNC viewer. */
export function DesktopPill({ active, open, onClick }: PillProps) {
  return (
    <Box sx={{ display: 'flex', justifyContent: 'center', mb: 1 }}>
      <ButtonBase
        onClick={onClick}
        aria-expanded={open}
        aria-label={active ? 'Open live desktop viewer' : 'Open desktop viewer'}
        sx={{
          display: 'inline-flex',
          alignItems: 'center',
          gap: 0.75,
          px: 1.75,
          py: 0.75,
          borderRadius: 999,
          bgcolor: active ? m3Tokens.primaryContainer : m3Tokens.surfaceContainerHigh,
          color: active ? m3Tokens.onPrimaryContainer : m3Tokens.onSurface,
          border: `1px solid ${active ? 'transparent' : m3Tokens.outlineVariant}`,
          boxShadow: 1,
        }}
      >
        <DesktopIcon sx={{ fontSize: 16 }} />
        <Typography component="span" variant="caption" sx={{ fontSize: 13, fontWeight: 600, lineHeight: 1 }}>
          {active ? 'Desktop live' : 'Desktop'}
        </Typography>
        {active && (
          <Box
            aria-hidden
            sx={{
              width: 7,
              height: 7,
              borderRadius: '50%',
              bgcolor: m3Tokens.tertiary,
              '@keyframes desktopPulse': {
                '0%, 100%': { opacity: 1 },
                '50%': { opacity: 0.35 },
              },
              animation: 'desktopPulse 1.6s ease-in-out infinite',
            }}
          />
        )}
        <ExpandLessIcon sx={{ fontSize: 18, opacity: 0.8 }} />
      </ButtonBase>
    </Box>
  );
}
