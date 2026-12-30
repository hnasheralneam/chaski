import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Box, Chip, IconButton, Menu, MenuItem, Stack, Tooltip, Typography } from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import DownloadIcon from '@mui/icons-material/DownloadOutlined';
import OpenInFullIcon from '@mui/icons-material/OpenInFull';
import RefreshIcon from '@mui/icons-material/Refresh';
import UndoIcon from '@mui/icons-material/Undo';
import { api, fileURL, UnauthorizedError } from '../api';
import { pluginFonts } from '../lib/pluginFonts';
import { pluginDoc, themeVars, type PluginFile, type PluginPanel } from '../lib/pluginDoc';
import { useColors } from '../theme/appearance';
import { m3Tokens, useScheme } from '../theme/m3';
import type { FileChange, PluginSummary } from '../types';
import { Loader } from './Shapes';

interface Props {
  pluginId: string;
  plugin?: PluginSummary;
  onStartChat: (prompt: string, title?: string) => void;
  /** Opens a new chat with text from the page in its message, which the user completes and sends. */
  onDraft?: (text: string) => void;
  onToast: (msg: string) => void;
  /** The frame has the keyboard while it is focused, so it passes on the palette shortcut. */
  onPalette: () => void;
  onError: (e: unknown) => void;
  /** Tighter header chrome for side panels and bottom sheets. */
  embedded?: boolean;
  /** Opens the plugin's full page when shown embedded. */
  onExpand?: () => void;
  /** The file to show. The page can read it, and its actions work on it alone. Use the file in the key. */
  file?: PluginFile & { sessionId: string };
  /** The chat the page is open beside. The page can read the files of that chat, and its actions run in its folder. */
  panel?: PluginPanel;
  /** Changes with everything that happens in the chat beside the page. */
  tick?: number;
  /** Puts text from the page in the message being written. */
  onAsk?: (text: string) => void;
  /** Closes the embedded panel. */
  onClose?: () => void;
}

interface Frame { id: string; doc: string }

const pageFile = (f: PluginFile | undefined): PluginFile | null => (f ? { name: f.name, path: f.path, version: f.version } : null);

/** Identifies one load of the page, and cannot be guessed by a page that takes its place in the frame. */
const newFrameId = () => Array.from(crypto.getRandomValues(new Uint32Array(4)), (n) => n.toString(36)).join('');

/** Shows one plugin's page. Give it the plugin as its key, so that a page never talks to another plugin's actions. */
export function PluginView({ pluginId, plugin, onStartChat, onDraft, onToast, onPalette, onError, embedded, onExpand, file, panel, tick, onAsk, onClose }: Props) {
  const scheme = useScheme();
  const colors = useColors()[scheme];
  const theme = useRef({ scheme, colors });
  theme.current = { scheme, colors };
  const frameRef = useRef<HTMLIFrameElement>(null);
  const loadRef = useRef(0);
  const fileRef = useRef(file);
  fileRef.current = file;
  const panelRef = useRef(panel);
  panelRef.current = panel;
  // What the page shows, which is what its changes start from.
  const readVersion = useRef('');

  const [frame, setFrame] = useState<Frame | null>(null);
  const [title, setTitle] = useState('');
  const [problem, setProblem] = useState('');
  const [undoable, setUndoable] = useState<FileChange | null>(null);
  const [undoing, setUndoing] = useState(false);
  const [exportAnchor, setExportAnchor] = useState<HTMLElement | null>(null);
  const [exporting, setExporting] = useState(false);
  const off = plugin?.enabled === false;
  const reach = plugin?.access?.approved.network?.join(' ') ?? '';

  const load = useCallback(async () => {
    const turn = ++loadRef.current;
    setFrame(null);
    setProblem('');
    try {
      const [ui, fonts] = await Promise.all([api.pluginUI(pluginId), pluginFonts()]);
      if (turn !== loadRef.current) return;
      const id = newFrameId();
      setTitle(ui.name);
      const wsOrigin = `${window.location.protocol === 'https:' ? 'wss:' : 'ws:'}//${window.location.host}`;
      const vncProxy = pluginId === 'desktop' ? `${wsOrigin}/api/plugins/desktop/vnc` : '';
      setFrame({ id, doc: pluginDoc(ui.html, id, theme.current.scheme, theme.current.colors, ui.network, vncProxy, pageFile(fileRef.current), fonts, panelRef.current ?? null, pluginId === 'office') });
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

  const sendPanel = useCallback(() => {
    // The page ignores a call it already knows.
    if (frame && panelRef.current) frameRef.current?.contentWindow?.postMessage({ type: 'chaski-plugin-panel', frameId: frame.id, panel: panelRef.current }, '*');
  }, [frame]);
  useEffect(sendPanel, [sendPanel, panel?.seq]);

  const beside = panel?.session;
  useEffect(() => {
    if (!frame || !beside) return;
    const timer = setTimeout(() => frameRef.current?.contentWindow?.postMessage({ type: 'chaski-plugin-activity', frameId: frame.id }, '*'), 250);
    return () => clearTimeout(timer);
  }, [frame, beside, tick]);

  const version = file?.version;
  useEffect(() => {
    if (!frame || !version || version === readVersion.current) return;
    frameRef.current?.contentWindow?.postMessage({ type: 'chaski-plugin-file', frameId: frame.id, file: pageFile(fileRef.current) }, '*');
  }, [frame, version]);

  const fileSession = file?.sessionId;
  const filePath = file?.path;
  useEffect(() => {
    if (!fileSession || !filePath) { setUndoable(null); return; }
    let active = true;
    const norm = (p: string) => p.replace(/\\/g, '/').replace(/^\.\//, '');
    const target = norm(filePath);
    api.changes(fileSession).then(({ changes }) => {
      if (!active) return;
      const latest = [...changes].reverse().find((c) => !c.undone && (norm(c.path) === target || norm(c.path).endsWith(`/${target}`) || target.endsWith(`/${norm(c.path)}`)));
      setUndoable(latest ?? null);
    }).catch(() => { if (active) setUndoable(null); });
    return () => { active = false; };
  }, [fileSession, filePath, version, tick]);

  const handleUndo = async () => {
    if (!undoable || undoing) return;
    setUndoing(true);
    try {
      await api.undoChange(undoable);
      setUndoable(null);
      onToast(`Undid last change to ${file?.name ?? 'file'}`);
    } catch (e) {
      onError(e);
    } finally {
      setUndoing(false);
    }
  };

  const lowerName = file?.name?.toLowerCase() ?? '';
  const isDeckHtml = lowerName.endsWith('.deck.html');
  const fileExt = file?.name ? lowerName.slice(lowerName.lastIndexOf('.') + 1) : '';
  const exportOptions = pluginId === 'office' && file
    ? (isDeckHtml
      ? [{ label: 'Save copy as PDF', format: 'pdf' }, { label: 'Save copy as PowerPoint (.pptx)', format: 'pptx' }]
      : ['xlsx', 'xlsm', 'xls', 'ods', 'csv', 'tsv'].includes(fileExt)
        ? [{ label: 'Save copy as CSV', format: 'csv' }, { label: 'Save copy as PDF', format: 'pdf' }]
        : ['docx', 'doc', 'odt', 'rtf', 'pptx', 'ppt', 'odp'].includes(fileExt)
          ? [{ label: 'Save copy as PDF', format: 'pdf' }]
          : [])
    : [];

  const handleExport = async (format: string) => {
    setExportAnchor(null);
    if (!file || exporting) return;
    setExporting(true);
    onToast(`Exporting ${format.toUpperCase()}…`);
    try {
      const r = await api.callPlugin(pluginId, 'office_export_copy', { format }, { session: file.sessionId, path: file.path, version: readVersion.current });
      const data = r.json as { name?: string; mime?: string; data?: string } | undefined;
      if (!data?.data || !data.name) throw new Error('Export returned no file');
      const bin = Uint8Array.from(atob(data.data), (c) => c.charCodeAt(0));
      const url = URL.createObjectURL(new Blob([bin], { type: data.mime || 'application/octet-stream' }));
      const a = document.createElement('a');
      a.href = url;
      a.download = data.name;
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      onToast(`Saved ${data.name}`);
    } catch (e) {
      onError(e);
    } finally {
      setExporting(false);
    }
  };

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
        case 'chaski-plugin-draft':
          onDraft?.(String(d.text).slice(0, 4000));
          return;
        case 'chaski-plugin-link':
          // The browser's popup blocker requires that the user clicked.
          if (/^https?:/i.test(String(d.url))) window.open(String(d.url), '_blank', 'noopener,noreferrer');
          return;
        case 'chaski-plugin-ask':
          onAsk?.(String(d.text).slice(0, 4000));
          return;
        case 'chaski-plugin-read':
        case 'chaski-plugin-call': {
          const shown = fileRef.current, chat = panelRef.current?.session;
          const reply = (result: object, transfer: Transferable[] = []) => source.postMessage({ type: 'chaski-plugin-result', frameId: frame.id, reqId: d.reqId, ...result }, '*', transfer);
          try {
            if (d.type === 'chaski-plugin-read') {
              // A page that shows a file reads that file alone; a document may have taken the page over.
              if (!shown && chat && d.path) {
                const { data } = await api.readFile(chat, String(d.path));
                reply({ result: data }, [data]);
                return;
              }
              if (!shown) throw new Error('No file is open');
              const got = await api.readFile(shown.sessionId, shown.path);
              readVersion.current = got.version;
              reply({ result: got.data }, [got.data]);
              return;
            }
            const r = await api.callPlugin(pluginId, String(d.action), d.args, shown ? { session: shown.sessionId, path: shown.path, version: readVersion.current } : chat ? { chat } : undefined);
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
  }, [frame, pluginId, load, onStartChat, onDraft, onToast, onPalette, onAsk, onError]);

  const missing = plugin?.missing_env ?? [];

  return (
    <Stack sx={{ flex: 1, minHeight: 0, overflow: 'hidden' }}>
      <Stack direction="row" alignItems="center" spacing={embedded ? 0.75 : 1.5} sx={{ pl: embedded ? 2 : 3, pr: embedded ? 1 : 2, minHeight: embedded ? 56 : 72, flexShrink: 0 }}>
        <Typography component={embedded ? 'h2' : 'h1'} variant={embedded ? 'subtitle1' : 'h5'} sx={{ flex: 1, minWidth: 0 }} noWrap title={file?.path}>{file?.name || plugin?.name || title || pluginId}</Typography>
        {missing.length > 0 && (
          <Tooltip title={`Add ${missing.join(', ')} in your Chaski configuration (.env) to finish setting up this plugin.`}>
            <Chip size="small" color="warning" variant="outlined" label={`Needs setup: ${missing.join(', ')}`} sx={{ maxWidth: '55%' }} />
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
        {file && undoable && (
          <Tooltip title="Undo last change">
            <IconButton size="small" aria-label="Undo last change" disabled={undoing} onClick={() => void handleUndo()}>
              <UndoIcon sx={{ fontSize: 18 }} />
            </IconButton>
          </Tooltip>
        )}
        {file && (
          exportOptions.length > 0 ? (
            <>
              <Tooltip title="Download or export">
                <IconButton size="small" aria-label={`Download ${file.name}`} disabled={exporting} onClick={(e) => setExportAnchor(e.currentTarget)}>
                  <DownloadIcon sx={{ fontSize: 18 }} />
                </IconButton>
              </Tooltip>
              <Menu anchorEl={exportAnchor} open={Boolean(exportAnchor)} onClose={() => setExportAnchor(null)}>
                <MenuItem component="a" href={fileURL(file.sessionId, file.path)} download onClick={() => setExportAnchor(null)}>
                  Download {file.name}
                </MenuItem>
                {exportOptions.map((opt) => (
                  <MenuItem key={opt.format} onClick={() => void handleExport(opt.format)}>{opt.label}</MenuItem>
                ))}
              </Menu>
            </>
          ) : (
            <Tooltip title="Download">
              <IconButton size="small" component="a" href={fileURL(file.sessionId, file.path)} download aria-label={`Download ${file.name}`}>
                <DownloadIcon sx={{ fontSize: 18 }} />
              </IconButton>
            </Tooltip>
          )
        )}
        <Tooltip title={file ? 'Reload document' : 'Reload plugin'}>
          <IconButton size="small" aria-label={file ? 'Reload document' : 'Reload plugin'} onClick={() => void load()}>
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
          allow="clipboard-write; fullscreen"
          allowFullScreen
          srcDoc={frame.doc}
          onLoad={() => { sendTheme(); sendPanel(); }}
          sx={{ flex: 1, width: '100%', minHeight: 0, border: 0, bgcolor: m3Tokens.surface }}
        />
      )}
    </Stack>
  );
}
