import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Box, Chip, IconButton, Stack, Tooltip, Typography } from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import OpenInFullIcon from '@mui/icons-material/OpenInFull';
import RefreshIcon from '@mui/icons-material/Refresh';
import { api, UnauthorizedError } from '../api';
import { pluginDoc, themeVars } from '../lib/pluginDoc';
import { useColors } from '../theme/appearance';
import { m3Tokens, useScheme } from '../theme/m3';
import type { PluginSummary } from '../types';
import { Loader } from './Shapes';

interface Props {
  pluginId: string;
  plugin?: PluginSummary;
  onStartChat: (prompt: string, title?: string) => void;
  onToast: (msg: string) => void;
  /** The frame has the keyboard while it is focused, so it passes on the palette shortcut. */
  onPalette: () => void;
  onError: (e: unknown) => void;
  /** Tighter header chrome for side panels and bottom sheets. */
  embedded?: boolean;
  /** Opens the plugin's full page when shown embedded. */
  onExpand?: () => void;
  /** Closes the embedded panel. */
  onClose?: () => void;
}

interface Frame { id: string; doc: string }

/** Identifies one load of the page, and cannot be guessed by a page that takes its place in the frame. */
const newFrameId = () => Array.from(crypto.getRandomValues(new Uint32Array(4)), (n) => n.toString(36)).join('');

/** Shows one plugin's page. Give it the plugin as its key, so that a page never talks to another plugin's actions. */
export function PluginView({ pluginId, plugin, onStartChat, onToast, onPalette, onError, embedded, onExpand, onClose }: Props) {
  const scheme = useScheme();
  const colors = useColors()[scheme];
  const theme = useRef({ scheme, colors });
  theme.current = { scheme, colors };
  const frameRef = useRef<HTMLIFrameElement>(null);
  const loadRef = useRef(0);

  const [frame, setFrame] = useState<Frame | null>(null);
  const [title, setTitle] = useState('');
  const [problem, setProblem] = useState('');
  const off = plugin?.enabled === false;
  const reach = plugin?.access?.approved.network?.join(' ') ?? '';

  const load = useCallback(async () => {
    const turn = ++loadRef.current;
    setFrame(null);
    setProblem('');
    try {
      const ui = await api.pluginUI(pluginId);
      if (turn !== loadRef.current) return;
      const id = newFrameId();
      setTitle(ui.name);
      const wsOrigin = `${window.location.protocol === 'https:' ? 'wss:' : 'ws:'}//${window.location.host}`;
      const vncProxy = pluginId === 'desktop' ? `${wsOrigin}/api/plugins/desktop/vnc` : '';
      setFrame({ id, doc: pluginDoc(ui.html, id, theme.current.scheme, theme.current.colors, ui.network, vncProxy) });
    } catch (e) {
      if (turn !== loadRef.current) return;
      if (e instanceof UnauthorizedError) onError(e);
      setProblem(e instanceof Error ? e.message : 'The page could not be loaded');
    }
  }, [pluginId, onError]);

  // Turning the plugin off or on elsewhere closes or opens its page. A policy cannot change while a page is open, so
  // other approved addresses load it again.
  useEffect(() => {
    void load();
    return () => { loadRef.current++; };
  }, [load, off, reach]);

  const sendTheme = useCallback(() => {
    if (frame) frameRef.current?.contentWindow?.postMessage({ type: 'chaski-plugin-theme', frameId: frame.id, scheme, vars: themeVars(colors) }, '*');
  }, [frame, scheme, colors]);
  useEffect(sendTheme, [sendTheme]);

  // A layout effect listens before the new frame can run, so a call made while the page loads is not missed.
  useLayoutEffect(() => {
    if (!frame) return;
    const onMessage = async (e: MessageEvent) => {
      const source = frameRef.current?.contentWindow;
      const d = e.data;
      if (!source || e.source !== source || d?.frameId !== frame.id) return;
      switch (d.type) {
        case 'chaski-plugin-toast':
          onToast(String(d.message));
          return;
        case 'chaski-plugin-reload':
          void load();
          return;
        case 'chaski-plugin-palette':
          onPalette();
          return;
        case 'chaski-plugin-chat':
          onStartChat(String(d.prompt), String(d.title));
          return;
        case 'chaski-plugin-link':
          // The browser's popup blocker requires that the user clicked.
          if (/^https?:/i.test(String(d.url))) window.open(String(d.url), '_blank', 'noopener,noreferrer');
          return;
        case 'chaski-plugin-call': {
          const reply = (result: object) => source.postMessage({ type: 'chaski-plugin-result', frameId: frame.id, reqId: d.reqId, ...result }, '*');
          try {
            const r = await api.callPlugin(pluginId, String(d.action), d.args);
            reply({ result: r.json !== undefined ? r.json : r.text });
          } catch (err) {
            if (err instanceof UnauthorizedError) onError(err);
            reply({ error: err instanceof Error ? err.message : 'Action failed' });
          }
        }
      }
    };
    window.addEventListener('message', onMessage);
    return () => window.removeEventListener('message', onMessage);
  }, [frame, pluginId, load, onStartChat, onToast, onPalette, onError]);

  const missing = plugin?.missing_env ?? [];

  return (
    <Stack sx={{ flex: 1, minHeight: 0, overflow: 'hidden' }}>
      <Stack direction="row" alignItems="center" spacing={embedded ? 0.75 : 1.5} sx={{ px: embedded ? 1.5 : 2.5, py: embedded ? 0.75 : 1.25, borderBottom: `1px solid ${m3Tokens.outlineVariant}`, flexShrink: 0 }}>
        <Typography component={embedded ? 'h2' : 'h1'} variant={embedded ? 'subtitle2' : 'subtitle1'} fontWeight={600} sx={{ flex: 1, minWidth: 0 }} noWrap>{plugin?.name || title || pluginId}</Typography>
        {missing.length > 0 && (
          <Tooltip title={`Set ${missing.join(', ')} in .env`}>
            <Chip size="small" color="warning" variant="outlined" label={`Missing env: ${missing.join(', ')}`} sx={{ maxWidth: '55%' }} />
          </Tooltip>
        )}
        {plugin?.access?.pending && (
          <Tooltip title="Some of this plugin stays off until you approve it on the Tools page">
            <Chip component="a" href="#/tools" clickable size="small" color="warning" variant="outlined" label="Needs approval" />
          </Tooltip>
        )}
        {onExpand && (
          <Tooltip title="Open full view">
            <IconButton size="small" aria-label="Open full view" onClick={onExpand}>
              <OpenInFullIcon sx={{ fontSize: 18 }} />
            </IconButton>
          </Tooltip>
        )}
        <Tooltip title="Reload plugin">
          <IconButton size="small" aria-label="Reload plugin" onClick={() => void load()}>
            <RefreshIcon fontSize="small" />
          </IconButton>
        </Tooltip>
        {onClose && (
          <Tooltip title="Close">
            <IconButton size="small" aria-label="Close" onClick={onClose}>
              <CloseIcon fontSize="small" />
            </IconButton>
          </Tooltip>
        )}
      </Stack>

      {problem ? (
        <Stack alignItems="center" justifyContent="center" spacing={1} sx={{ flex: 1, p: 3, textAlign: 'center' }}>
          <Typography variant="subtitle2">This plugin has no page to show</Typography>
          <Typography variant="body2" color="text.secondary" sx={{ maxWidth: 560, overflowWrap: 'anywhere' }}>{problem}</Typography>
        </Stack>
      ) : !frame ? (
        <Box sx={{ flex: 1, display: 'grid', placeItems: 'center' }}><Loader label="Loading plugin" /></Box>
      ) : (
        // Forms only run the page's own submit handlers: its policy has form-action 'none'.
        <Box
          component="iframe"
          key={frame.id}
          ref={frameRef}
          title={title}
          sandbox="allow-scripts allow-forms"
          allow="clipboard-write"
          srcDoc={frame.doc}
          onLoad={sendTheme}
          sx={{ flex: 1, width: '100%', minHeight: 0, border: 0, bgcolor: m3Tokens.surface }}
        />
      )}
    </Stack>
  );
}
