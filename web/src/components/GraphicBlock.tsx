import { memo, useContext, useEffect, useId, useMemo, useRef, useState } from 'react';
import { Box, Button, Dialog, DialogContent, DialogTitle, IconButton, Stack, Tooltip, Typography } from '@mui/material';
import CheckIcon from '@mui/icons-material/Check';
import CloseIcon from '@mui/icons-material/Close';
import CodeIcon from '@mui/icons-material/Code';
import CopyIcon from '@mui/icons-material/ContentCopyOutlined';
import FullscreenIcon from '@mui/icons-material/OpenInFull';
import PreviewIcon from '@mui/icons-material/VisibilityOutlined';
import { embedImages, imagePaths, loadImage } from '../lib/graphicImages';
import { useColors } from '../theme/appearance';
import { m3Tokens, mono, useScheme, type Scheme, type Tokens } from '../theme/m3';
import { MarkdownSession, resolveImage } from './MarkdownImage';

export type GraphicKind = 'html' | 'svg';

const MIN_HEIGHT = 120;
const MAX_HEIGHT = 760;
const DEFAULT_HEIGHT = 280;

// Self-contained CSP: blocks outbound network requests and form submits from model-generated graphics.
const CSP =
  "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; connect-src 'none'; frame-src 'none'; form-action 'none'; base-uri 'none'";

const themeCss = (scheme: Scheme, c: Tokens) => { return `:root{color-scheme:${scheme};--bg:${c.surfaceContainerLow};--surface:${c.surfaceContainerHigh};--fg:${c.onSurface};--muted:${c.onSurfaceVariant};--primary:${c.primary};--accent:${c.tertiary};--error:${c.error};--border:${c.outlineVariant};--outline:${c.outline};}
*{box-sizing:border-box;}
html,body{margin:0;padding:0;background:var(--bg);color:var(--fg);font-family:"Google Sans Flex","Roboto",system-ui,sans-serif;font-size:14px;line-height:1.5;}
#__chaski_root{padding:16px;}`; };

const SVG_CSS = `#__chaski_root{display:flex;justify-content:center;align-items:center;}
#__chaski_root>svg{max-width:100%;height:auto;display:block;}`;

function heightReporter(id: string): string {
  return `<script>(function(){var id=${JSON.stringify(id)},last=0,root=document.getElementById('__chaski_root')||document.body;function send(){var h=Math.ceil(Math.max(root.scrollHeight,root.getBoundingClientRect().height));if(Math.abs(h-last)>2){last=h;parent.postMessage({type:'chaski-graphic-height',id:id,height:h},'*');}}if(typeof ResizeObserver!=='undefined'){new ResizeObserver(send).observe(root);}window.addEventListener('load',send);document.addEventListener('DOMContentLoaded',send);setTimeout(send,60);})();</script>`;
}

function buildSrcDoc(code: string, kind: GraphicKind, id: string, scheme: Scheme, colors: Tokens): string {
  const css = themeCss(scheme, colors);
  const cspMeta = `<meta http-equiv="Content-Security-Policy" content="${CSP}">`;
  const reporter = heightReporter(id);

  if (kind === 'svg') {
    return `<!doctype html><html><head><meta charset="utf-8">${cspMeta}<style>${css}
${SVG_CSS}</style></head><body><div id="__chaski_root">${code}</div>${reporter}</body></html>`;
  }

  if (/^\s*(<!doctype\s+html|<html[\s>])/i.test(code)) {
    const headInject = `<meta charset="utf-8">${cspMeta}<style>${css}</style>`;
    let doc = /<head[\s>]/i.test(code)
      ? code.replace(/<head([^>]*)>/i, `<head$1>${headInject}`)
      : code.replace(/<html([^>]*)>/i, `<html$1><head>${headInject}</head>`);
    doc = /<\/body>/i.test(doc) ? doc.replace(/<\/body>/i, `${reporter}</body>`) : `${doc}${reporter}`;
    return doc;
  }

  return `<!doctype html><html><head><meta charset="utf-8">${cspMeta}<style>${css}</style></head><body><div id="__chaski_root">${code}</div>${reporter}</body></html>`;
}

/** The code with its workspace images embedded, or null while they load, and the paths that could not be loaded. */
function useEmbedded(code: string, active: boolean): { code: string | null; missing: string[] } {
  const sessionId = useContext(MarkdownSession);
  const paths = useMemo(() => (active && sessionId ? imagePaths(code) : []), [active, sessionId, code]);
  const [loaded, setLoaded] = useState<{ paths: string[]; images: Map<string, string> } | null>(null);

  useEffect(() => {
    if (!paths.length) return;
    const abort = new AbortController();
    const images = new Map<string, string>();
    void Promise.allSettled(
      paths.map(async (p) => images.set(p, await loadImage(resolveImage(p, sessionId), abort.signal))),
    ).then(() => { if (!abort.signal.aborted) setLoaded({ paths, images }); });
    return () => abort.abort();
  }, [paths, sessionId]);

  return useMemo(() => {
    if (!paths.length) return { code, missing: [] };
    if (loaded?.paths !== paths) return { code: null, missing: [] };
    return { code: embedImages(code, loaded.images), missing: paths.filter((p) => !loaded.images.has(p)) };
  }, [code, paths, loaded]);
}

function SandboxFrame({
  srcDoc,
  id,
  title,
  height,
  onHeight,
  fill,
}: {
  srcDoc: string;
  id: string;
  title: string;
  height?: number;
  onHeight?: (h: number) => void;
  fill?: boolean;
}) {
  const ref = useRef<HTMLIFrameElement>(null);

  useEffect(() => {
    if (!onHeight) return;
    const handle = (e: MessageEvent) => {
      if (e.source !== ref.current?.contentWindow) return;
      const d = e.data;
      if (d?.type !== 'chaski-graphic-height' || d?.id !== id || typeof d.height !== 'number' || !Number.isFinite(d.height)) return;
      onHeight(Math.max(MIN_HEIGHT, Math.min(MAX_HEIGHT, Math.ceil(d.height))));
    };
    window.addEventListener('message', handle);
    return () => window.removeEventListener('message', handle);
  }, [id, onHeight]);

  return (
    <Box
      component="iframe"
      ref={ref}
      title={title}
      sandbox="allow-scripts"
      srcDoc={srcDoc}
      sx={{
        display: 'block',
        width: '100%',
        height: fill ? '100%' : height,
        border: 0,
        bgcolor: m3Tokens.surfaceContainerLow,
      }}
    />
  );
}

interface Props {
  code: string;
  kind: GraphicKind;
  streaming?: boolean;
}

export const GraphicBlock = memo(function GraphicBlock({ code, kind, streaming = false }: Props) {
  const id = useId();
  const scheme = useScheme();
  const colors = useColors()[scheme];
  const [view, setView] = useState<'preview' | 'code'>('preview');
  const [height, setHeight] = useState(DEFAULT_HEIGHT);
  const [expanded, setExpanded] = useState(false);
  const [copied, setCopied] = useState(false);

  const showPreview = !streaming && view === 'preview';
  const embedded = useEmbedded(code, !streaming);
  const srcDoc = useMemo(
    () => ((showPreview || expanded) && embedded.code !== null ? buildSrcDoc(embedded.code, kind, id, scheme, colors) : ''),
    [showPreview, expanded, embedded.code, kind, id, scheme, colors],
  );

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(code);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      // Clipboard access needs a secure context; the text stays selectable.
    }
  };

  const label = kind === 'svg' ? 'SVG' : 'HTML';

  return (
    <Box sx={{ my: 1.5, borderRadius: 5, overflow: 'hidden', bgcolor: m3Tokens.surfaceContainerLow }}>
      <Stack
        direction="row"
        alignItems="center"
        spacing={0.5}
        sx={{ px: 1.5, height: 44, bgcolor: m3Tokens.surfaceContainer }}
      >
        <Typography variant="caption" fontWeight={600} color="text.secondary" sx={{ letterSpacing: 0.4 }}>
          {label}
        </Typography>
        {streaming && (
          <Typography variant="caption" color="text.secondary" sx={{ pl: 0.75 }}>
            · Preview ready when complete
          </Typography>
        )}
        <Box sx={{ flex: 1 }} />
        <Button
          size="small"
          disabled={streaming}
          startIcon={<PreviewIcon sx={{ fontSize: 15 }} />}
          onClick={() => setView('preview')}
          color={showPreview ? 'primary' : 'inherit'}
          sx={{ minWidth: 0, px: 1.25, py: 0.25, fontSize: 12, color: showPreview ? m3Tokens.tertiary : 'text.secondary' }}
        >
          Preview
        </Button>
        <Button
          size="small"
          startIcon={<CodeIcon sx={{ fontSize: 15 }} />}
          onClick={() => setView('code')}
          color={!showPreview ? 'primary' : 'inherit'}
          sx={{ minWidth: 0, px: 1.25, py: 0.25, fontSize: 12, color: !showPreview ? m3Tokens.tertiary : 'text.secondary' }}
        >
          Code
        </Button>
        <Tooltip title="Expand">
          <span>
            <IconButton size="small" aria-label={`Expand ${label} graphic`} disabled={streaming} onClick={() => setExpanded(true)} sx={{ color: 'text.secondary' }}>
              <FullscreenIcon sx={{ fontSize: 15 }} />
            </IconButton>
          </span>
        </Tooltip>
        <Tooltip title={copied ? 'Copied' : 'Copy'}>
          <IconButton size="small" aria-label="Copy code" onClick={copy} sx={{ color: 'text.secondary' }}>
            {copied ? <CheckIcon sx={{ fontSize: 15 }} /> : <CopyIcon sx={{ fontSize: 15 }} />}
          </IconButton>
        </Tooltip>
      </Stack>

      {showPreview ? (
        <SandboxFrame srcDoc={srcDoc} id={id} title={`${label} graphic preview`} height={height} onHeight={setHeight} />
      ) : (
        <Box
          component="pre"
          sx={{ m: 0, p: 1.75, overflow: 'auto', maxHeight: 420, fontFamily: mono, fontSize: 13, lineHeight: 1.55, tabSize: 4 }}
        >
          <code>{code}</code>
        </Box>
      )}
      {showPreview && embedded.missing.length > 0 && (
        <Typography variant="caption" color="text.secondary" sx={{ display: 'block', px: 1.75, py: 1, overflowWrap: 'anywhere' }}>
          Images could not be loaded: {embedded.missing.join(', ')}
        </Typography>
      )}

      <Dialog open={expanded} onClose={() => setExpanded(false)} fullWidth maxWidth="lg">
        <DialogTitle sx={{ display: 'flex', alignItems: 'center', py: 1.5, pr: 1.5 }}>
          <Typography variant="subtitle1" sx={{ flex: 1 }}>{label} graphic</Typography>
          <IconButton size="small" aria-label="Close expanded graphic" onClick={() => setExpanded(false)}>
            <CloseIcon fontSize="small" />
          </IconButton>
        </DialogTitle>
        <DialogContent sx={{ p: 0, height: '78vh', overflow: 'hidden', borderTop: `1px solid ${m3Tokens.outlineVariant}` }}>
          {expanded && <SandboxFrame srcDoc={srcDoc} id={`${id}-full`} title={`${label} graphic fullscreen preview`} fill />}
        </DialogContent>
      </Dialog>
    </Box>
  );
});
