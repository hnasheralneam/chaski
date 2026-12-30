import { Suspense, createContext, lazy, useEffect, useState } from 'react';
import { Box } from '@mui/material';
import { api } from '../api';
import type { OpenDocument } from '../lib/documents';
import type { PluginSummary } from '../types';
import { Loader } from './Shapes';
import { SidePanel } from './SidePanel';

const PluginView = lazy(() => import('./PluginView').then((m) => ({ default: m.PluginView })));

/** Opens files of the chat beside it. canOpen is false for files that no plugin shows. */
export interface DocumentOpener {
  canOpen: (name: string) => boolean;
  open: (path: string, name?: string) => void;
  /** The path of a file of the session that a text names and that can be opened. */
  find: (name: string) => string | undefined;
}

export const DocumentContext = createContext<DocumentOpener>({ canOpen: () => false, open: () => {}, find: () => undefined });

interface Props {
  open: boolean;
  isMobile: boolean;
  docked: boolean;
  sessionId: string;
  document: OpenDocument;
  plugin: PluginSummary;
  /** Changes with everything that happens in the session, which may have changed the file. */
  tick: number;
  onAsk?: (text: string) => void;
  onClose: () => void;
  onStartChat: (prompt: string, title?: string) => void;
  onToast: (msg: string) => void;
  onPalette: () => void;
  onError: (e: unknown) => void;
}

/** Shows a file with the page of the plugin that opens its kind, and follows the changes to it. */
export function DocumentPanel({ open, isMobile, docked, sessionId, document: doc, plugin, tick, onAsk, onClose, onStartChat, onToast, onPalette, onError }: Props) {
  const [version, setVersion] = useState('');
  useEffect(() => {
    if (!open) return;
    let current = true;
    // Commands change files without saying so, so the file itself is asked.
    const timer = setTimeout(() => {
      api.fileVersion(sessionId, doc.path).then((v) => { if (current) setVersion(v); }).catch(() => { /* the page says what is wrong */ });
    }, 250);
    return () => { current = false; clearTimeout(timer); };
  }, [open, sessionId, doc.path, tick]);

  return (
    <SidePanel open={open} isMobile={isMobile} docked={docked} label={`Document ${doc.name}`} wide onClose={onClose}>
      <Suspense fallback={<Box sx={{ flex: 1, display: 'grid', placeItems: 'center' }}><Loader label="Loading document" /></Box>}>
        <PluginView
          key={`${plugin.id} ${sessionId} ${doc.path}`}
          pluginId={plugin.id}
          plugin={plugin}
          embedded
          file={{ sessionId, path: doc.path, name: doc.name, version }}
          onAsk={onAsk}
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
