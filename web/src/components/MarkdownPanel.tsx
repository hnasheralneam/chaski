import { useCallback, useEffect, useState } from 'react';
import {
  Close as CloseIcon,
  ContentCopy as CopyIcon,
  Download as DownloadIcon,
  Refresh as RefreshIcon,
} from '@mui/icons-material';
import { Box, IconButton, Stack, Tooltip, Typography } from '@mui/material';
import { api, fileURL } from '../api';
import type { OpenDocument } from '../lib/documents';
import { m3Tokens } from '../theme/m3';
import { Markdown } from './Markdown';
import { MarkdownSession } from './MarkdownImage';
import { Loader } from './Shapes';
import { SidePanel } from './SidePanel';

interface Props {
  open: boolean;
  isMobile: boolean;
  docked: boolean;
  sessionId: string;
  document: OpenDocument;
  /** Changes with everything that happens in the session, which may have changed the file. */
  tick: number;
  onClose: () => void;
  onToast: (msg: string) => void;
}

/** Built-in sidebar viewer for Markdown files, independent of the Office plugin. */
export function MarkdownPanel({ open, isMobile, docked, sessionId, document: doc, tick, onClose, onToast }: Props) {
  const [text, setText] = useState<string | null>(null);
  const [version, setVersion] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);

  const load = useCallback(async () => {
    setLoading((prev) => (text === null ? true : prev));
    try {
      const res = await api.readFile(sessionId, doc.path);
      setText(new TextDecoder('utf-8').decode(res.data));
      setVersion(res.version);
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not read this Markdown file.');
    } finally {
      setLoading(false);
    }
  }, [sessionId, doc.path, text]);

  // Initial load when opening a new file.
  useEffect(() => {
    if (!open) return;
    let active = true;
    setText(null);
    setError(null);
    setLoading(true);
    api.readFile(sessionId, doc.path)
      .then((res) => {
        if (!active) return;
        setText(new TextDecoder('utf-8').decode(res.data));
        setVersion(res.version);
      })
      .catch((e) => {
        if (!active) return;
        setError(e instanceof Error ? e.message : 'Could not read this Markdown file.');
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => { active = false; };
  }, [open, sessionId, doc.path]);

  // Poll file version after session activity so agent edits appear automatically.
  useEffect(() => {
    if (!open) return;
    let active = true;
    const timer = setTimeout(() => {
      api.fileVersion(sessionId, doc.path)
        .then((next) => {
          if (active && version && next !== version) {
            void api.readFile(sessionId, doc.path).then((res) => {
              if (!active) return;
              setText(new TextDecoder('utf-8').decode(res.data));
              setVersion(res.version);
              setError(null);
            }).catch(() => {});
          }
        })
        .catch(() => {});
    }, 250);
    return () => { active = false; clearTimeout(timer); };
  }, [open, sessionId, doc.path, tick, version]);

  const copy = async () => {
    if (text === null) return;
    try {
      await navigator.clipboard.writeText(text);
      onToast('Copied Markdown source.');
    } catch {
      onToast('Could not copy Markdown.');
    }
  };

  return (
    <SidePanel open={open} isMobile={isMobile} docked={docked} label={`Document ${doc.name}`} wide onClose={onClose}>
      <Stack direction="row" alignItems="center" gap={0.5} sx={{ px: 2, py: 1.25, borderBottom: `1px solid ${m3Tokens.outlineVariant}`, flexShrink: 0 }}>
        <Typography variant="subtitle2" noWrap sx={{ flex: 1, fontWeight: 650 }} title={doc.path}>
          {doc.name}
        </Typography>
        <Tooltip title="Copy Markdown">
          <span>
            <IconButton size="small" aria-label="Copy Markdown" onClick={copy} disabled={text === null}>
              <CopyIcon sx={{ fontSize: 18 }} />
            </IconButton>
          </span>
        </Tooltip>
        <Tooltip title="Download">
          <IconButton
            size="small"
            component="a"
            href={fileURL(sessionId, doc.path)}
            download={doc.name}
            aria-label={`Download ${doc.name}`}
          >
            <DownloadIcon sx={{ fontSize: 18 }} />
          </IconButton>
        </Tooltip>
        <Tooltip title="Reload">
          <IconButton size="small" aria-label="Reload document" onClick={() => void load()}>
            <RefreshIcon sx={{ fontSize: 18 }} />
          </IconButton>
        </Tooltip>
        <Tooltip title="Close">
          <IconButton size="small" aria-label="Close document" onClick={onClose}>
            <CloseIcon sx={{ fontSize: 18 }} />
          </IconButton>
        </Tooltip>
      </Stack>
      <Box sx={{ flex: 1, minHeight: 0, overflow: 'auto', px: { xs: 2, sm: 3.5 }, py: 3, bgcolor: m3Tokens.surfaceContainerLow }}>
        {loading && text === null ? (
          <Box sx={{ height: '100%', display: 'grid', placeItems: 'center' }}><Loader label="Loading Markdown" /></Box>
        ) : error ? (
          <Typography color="error" variant="body2">{error}</Typography>
        ) : (
          <Box sx={{ maxWidth: 760, mx: 'auto' }}>
            <MarkdownSession value={sessionId}>
              <Markdown text={text ?? ''} />
            </MarkdownSession>
          </Box>
        )}
      </Box>
    </SidePanel>
  );
}
