import { useCallback, useContext, useEffect, useRef, useState } from 'react';
import { Box, ButtonBase, Collapse, Drawer, IconButton, Stack, Tooltip, Typography } from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import ChevronIcon from '@mui/icons-material/ChevronRight';
import OpenIcon from '@mui/icons-material/VisibilityOutlined';
import DownloadIcon from '@mui/icons-material/DownloadOutlined';
import UndoIcon from '@mui/icons-material/Undo';
import { api, fileURL } from '../api';
import { clock, shortPath } from '../lib/format';
import { m3Tokens, mono, motion, segmented } from '../theme/m3';
import type { FileChange, Session } from '../types';
import { DiffView } from './DiffView';
import { DocumentContext } from './DocumentPanel';

export function ChangeCount({ added, removed }: { added: number; removed: number }) {
  return (
    <Typography component="span" sx={{ flexShrink: 0, fontFamily: mono, fontSize: 12 }}>
      <Box component="span" sx={{ color: m3Tokens.tertiary }}>+{added}</Box> <Box component="span" sx={{ color: m3Tokens.error }}>−{removed}</Box>
    </Typography>
  );
}

function FileRow({ path, changes, session, onUndo }: { path: string; changes: FileChange[]; session: Session; onUndo: (c: FileChange) => void }) {
  const [open, setOpen] = useState(false);
  const documents = useContext(DocumentContext);
  const live = changes.filter((c) => !c.undone);
  return (
    <Box>
      <Stack direction="row" alignItems="center" sx={{ pr: 1 }}>
        <ButtonBase onClick={() => setOpen(!open)} aria-expanded={open} sx={{ flex: 1, minWidth: 0, gap: 1, px: 1.5, minHeight: 44, justifyContent: 'flex-start' }}>
          <ChevronIcon sx={{ fontSize: 18, color: 'text.secondary', transform: open ? 'rotate(90deg)' : 'none', transition: `transform ${motion.fast}` }} />
          <Typography title={path} sx={{ flex: 1, minWidth: 0, textAlign: 'left', fontFamily: mono, fontSize: 13, overflowWrap: 'anywhere', opacity: live.length ? 1 : 0.6 }}>{shortPath(path, session.workspace_path)}</Typography>
          {live.length > 0 && live.every((c) => c.diff === '(too large or not text)') && live.reduce((n, c) => n + c.added + c.removed, 0) === 0 ? (
            <Typography component="span" variant="caption" color="text.secondary" sx={{ flexShrink: 0, fontFamily: mono }}>
              {live.some((c) => !c.before) ? 'new file' : 'updated'}
            </Typography>
          ) : (
            <ChangeCount added={live.reduce((n, c) => n + c.added, 0)} removed={live.reduce((n, c) => n + c.removed, 0)} />
          )}
        </ButtonBase>
        {documents.canOpen(path) && <Tooltip title="Open beside the chat"><IconButton size="small" aria-label={`Open ${shortPath(path, session.workspace_path)}`} onClick={() => documents.open(path)}><OpenIcon sx={{ fontSize: 18 }} /></IconButton></Tooltip>}
        <Tooltip title="Download"><IconButton size="small" component="a" href={fileURL(session.id, path)} download aria-label={`Download ${shortPath(path, session.workspace_path)}`}><DownloadIcon sx={{ fontSize: 18 }} /></IconButton></Tooltip>
      </Stack>
      <Collapse in={open} unmountOnExit>
        {[...changes].reverse().map((c, i) => (
          <Box key={`${c.session_id}-${c.seq}`} sx={{ mx: 1.5, mb: 1.5, borderRadius: 4, overflow: 'hidden', bgcolor: m3Tokens.surface, opacity: c.undone ? 0.55 : 1 }}>
            <Stack direction="row" alignItems="center" spacing={1} sx={{ pl: 1.5, pr: 0.5, minHeight: 36 }}>
              <Typography variant="caption" color="text.secondary" sx={{ flex: 1 }}>{clock(c.created_at)}{c.session_id !== session.id && ', by a subagent'}{c.undone && ', undone'}</Typography>
              {!c.undone && changes.slice(changes.length - i).every((later) => later.undone) && (
                <Tooltip title={c.before ? 'Put the earlier version back' : 'Remove this new file'}>
                  <IconButton size="small" aria-label="Undo this change" onClick={() => onUndo(c)}><UndoIcon sx={{ fontSize: 18 }} /></IconButton>
                </Tooltip>
              )}
            </Stack>
            <DiffView diff={c.diff} maxHeight={320} />
          </Box>
        ))}
      </Collapse>
    </Box>
  );
}

interface Props {
  open: boolean;
  session: Session;
  onClose: () => void;
  onError: (e: unknown) => void;
}

/** Files the agent and its subagents changed with the write and edit tools. */
export function FilesPanel({ open, session, onClose, onError }: Props) {
  const [changes, setChanges] = useState<FileChange[] | null>(null);
  const reqRef = useRef(0);
  const load = useCallback(() => {
    const req = ++reqRef.current;
    return api.changes(session.id).then((r) => {
      if (req === reqRef.current) setChanges(r.changes);
    }).catch((e) => {
      if (req === reqRef.current) onError(e);
    });
  }, [session.id, onError]);
  useEffect(() => { if (open) void load(); }, [open, load, session.last_seq]);

  const files = new Map<string, FileChange[]>();
  for (const c of changes ?? []) files.set(c.path, [...(files.get(c.path) ?? []), c]);
  const undo = (c: FileChange) => { api.undoChange(c).catch(onError).then(load); };

  return (
    <Drawer anchor="right" open={open} onClose={onClose} slotProps={{ paper: { 'aria-label': 'Changed files', sx: { width: { xs: '100%', sm: 620 }, bgcolor: m3Tokens.surface } } }}>
      <Stack direction="row" alignItems="center" sx={{ pl: 3, pr: 1.5, height: 76, flexShrink: 0 }}>
        <Typography variant="h5" sx={{ flex: 1 }}>Changed files</Typography>
        <IconButton aria-label="Close" onClick={onClose}><CloseIcon /></IconButton>
      </Stack>
      <Box sx={{ overflow: 'auto', flex: 1, px: 1.5, pb: 1.5 }}>
        {changes && files.size === 0 && <Typography variant="body2" color="text.secondary" sx={{ px: 2 }}>No file changes recorded in this session yet.</Typography>}
        <Box sx={segmented}>{[...files].map(([path, list]) => <FileRow key={path} path={path} changes={list} session={session} onUndo={undo} />)}</Box>
      </Box>
    </Drawer>
  );
}
