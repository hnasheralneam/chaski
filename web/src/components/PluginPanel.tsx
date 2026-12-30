import { Suspense, lazy } from 'react';
import { Box } from '@mui/material';
import type { PanelCall } from '../lib/pluginPanels';
import type { PluginSummary } from '../types';
import { Loader } from './Shapes';
import { SidePanel } from './SidePanel';

const PluginView = lazy(() => import('./PluginView').then((m) => ({ default: m.PluginView })));

interface Props {
  isMobile: boolean;
  docked: boolean;
  sessionId: string;
  plugin: PluginSummary;
  /** The call that last opened this panel in the session, if a tool did. */
  call: PanelCall | null;
  /** Changes with everything that happens in the session. */
  tick: number;
  onAsk?: (text: string) => void;
  onClose: () => void;
  onExpand: () => void;
  onStartChat: (prompt: string, title?: string) => void;
  onToast: (msg: string) => void;
  onPalette: () => void;
  onError: (e: unknown) => void;
}

/** A plugin's own page beside the chat, without a file. */
export function PluginPanel({ isMobile, docked, sessionId, plugin, call, tick, onAsk, onClose, onExpand, onStartChat, onToast, onPalette, onError }: Props) {
  return (
    <SidePanel open isMobile={isMobile} docked={docked} label={`${plugin.name} panel`} wide onClose={onClose}>
      <Suspense fallback={<Box sx={{ flex: 1, display: 'grid', placeItems: 'center' }}><Loader label="Loading panel" /></Box>}>
        <PluginView
          key={`${plugin.id} ${sessionId}`}
          pluginId={plugin.id}
          plugin={plugin}
          embedded
          panel={{ session: sessionId, args: call?.args ?? {}, seq: call?.seq ?? 0 }}
          tick={tick}
          onAsk={onAsk}
          onExpand={onExpand}
          onClose={onClose}
          onStartChat={onStartChat}
          onToast={onToast}
          onPalette={onPalette}
          onError={onError}
        />
      </Suspense>
    </SidePanel>
  );
}
