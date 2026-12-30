import { memo, useContext, useEffect, useState, type ReactNode } from 'react';
import { Box, ButtonBase, Collapse, IconButton, Stack, Tooltip, Typography } from '@mui/material';
import ChevronIcon from '@mui/icons-material/ChevronRight';
import InspectIcon from '@mui/icons-material/DataObject';
import OpenIcon from '@mui/icons-material/OpenInFull';
import ViewIcon from '@mui/icons-material/VisibilityOutlined';
import { baseName, calledFile } from '../lib/documents';
import { useExperience } from '../lib/experience';
import { duration, summarizeArgs } from '../lib/format';
import { toolIcon } from '../lib/toolIcons';
import type { ToolStep } from '../lib/turns';
import { m3Tokens, mono, motion } from '../theme/m3';
import type { FileChange, SessionEvent } from '../types';
import { Attachments } from './Attachments';
import { DiffView } from './DiffView';
import { DocumentContext } from './DocumentPanel';
import { ChangeCount } from './FilesPanel';
import { Loader } from './Shapes';

export interface ToolStepProps {
  step: ToolStep;
  running: boolean;
  live?: string;
  workspace: string;
  onInspect: (ev: SessionEvent) => void;
  onOpenSession: (id: string) => void;
  onPreloadSession: (id: string) => void;
}

/** A step shows its output by itself once it has run on for this long; opening for a moment only makes the page jump. */
const AUTO_OPEN_MS = 1000;

const blockSx = {
  m: 0, px: 2, py: 1.5, fontFamily: mono, fontSize: 12.5, lineHeight: 1.55,
  whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', maxHeight: 320, overflow: 'auto', tabSize: 4,
} as const;

function StepInput({ step }: { step: ToolStep }) {
  const { args, name } = step;
  let body: ReactNode;
  if (name === 'execute' && args.command) {
    body = <><Box component="span" sx={{ color: m3Tokens.primary, userSelect: 'none' }}>$ </Box>{args.command}</>;
  } else if (typeof args.old_string === 'string' && typeof args.new_string === 'string') {
    body = (
      <>
        <Box component="span" sx={{ color: m3Tokens.onSurfaceVariant }}>{args.path || args.slug}{'\n'}</Box>
        <Box component="span" sx={{ color: m3Tokens.error }}>{args.old_string.split('\n').map((l: string) => `- ${l}\n`)}</Box>
        <Box component="span" sx={{ color: m3Tokens.tertiary }}>{args.new_string.split('\n').map((l: string) => `+ ${l}\n`)}</Box>
      </>
    );
  } else if (Object.keys(args).length > 0) {
    body = JSON.stringify(args, null, 2);
  } else {
    return null;
  }
  return <Box component="pre" sx={{ ...blockSx, maxHeight: 200, borderBottom: `1px solid ${m3Tokens.outlineVariant}` }}>{body}</Box>;
}

const FRIENDLY_TOOL_NAMES: Record<string, string> = {
  read: 'Read file',
  read_file: 'Read file',
  write: 'Wrote file',
  write_file: 'Wrote file',
  edit: 'Edited file',
  edit_file: 'Edited file',
  execute: 'Ran a command',
  search: 'Searched files',
  grep: 'Searched text',
  glob: 'Found files',
  list: 'Listed folder',
  list_dir: 'Listed folder',
  web_search: 'Searched the web',
  web_read: 'Read a web page',
  question: 'Asked a question',
  todo: 'Updated plan',
  subagent: 'Delegated task',
  coding_agent: 'Used coding helper',
  wiki_read: 'Read notes',
  wiki_write: 'Saved notes',
  request_credential: 'Requested login',
  office_read: 'Read document',
  sheet_edit: 'Edited spreadsheet',
  word_edit: 'Edited Word document',
  slides_edit: 'Edited slides',
  pdf_edit: 'Edited PDF',
  office_export: 'Converted document',
};

export const ToolStepRow = memo(function ToolStepRow({ step, running, live, workspace, onInspect, onOpenSession, onPreloadSession }: ToolStepProps) {
  const { isDeveloper } = useExperience();
  const [toggled, setToggled] = useState<boolean | null>(null);
  const pending = !step.result && running;
  const lost = !step.result && !running;
  const asking = pending && step.approval === 'waiting';
  const change: FileChange | undefined = step.result?.payload?.change;
  const documents = useContext(DocumentContext);
  const file = calledFile(step.args, step.failed ? undefined : step.result);
  const child: string | undefined = step.activity.find((a) => a.payload?.session_id)?.payload.session_id;
  const activity = step.activity.filter((a) => !a.payload?.session_id);
  const reporting = pending && Boolean(live || activity.length);
  const [lasting, setLasting] = useState(false);
  useEffect(() => {
    setLasting(false);
    if (!reporting) return;
    const timer = setTimeout(() => setLasting(true), AUTO_OPEN_MS);
    return () => clearTimeout(timer);
  }, [reporting]);
  const open = toggled ?? (reporting && lasting);
  const output: string = step.result ? step.result.payload?.content ?? '' : live || '';
  const elapsed = step.result ? Date.parse(step.result.created_at) - Date.parse(step.call.created_at) : 0;
  const declined = step.approval === 'deny';
  const bad = (step.failed && !declined) || lost;
  const Icon = toolIcon(step.name);
  const badge = bad ? [m3Tokens.errorContainer, m3Tokens.onErrorContainer] : asking ? [m3Tokens.accent, m3Tokens.onAccent] : [m3Tokens.surfaceContainerHigh, m3Tokens.onSurfaceVariant];
  const state = asking ? (step.name === 'question' ? 'waiting for answer' : step.name === 'request_credential' ? 'waiting for you' : 'needs approval') : pending ? 'running' : lost ? 'no result' : step.approval === 'deny' ? 'declined' : step.failed ? 'failed' : step.stopped ? 'stopped' : elapsed >= 100 ? duration(elapsed) : '';

  return (
    <Box sx={{ position: 'relative', pl: 4 }}>
      <Box aria-hidden sx={{ position: 'absolute', left: 0, top: 6, width: 26, height: 26, display: 'grid', placeItems: 'center', bgcolor: m3Tokens.surface }}>
        {pending && !asking ? <Loader size={26} /> : (
          <Box sx={{ display: 'grid', placeItems: 'center', width: 26, height: 26, borderRadius: bad ? '9px' : '13px', bgcolor: badge[0], color: badge[1] }}><Icon sx={{ fontSize: 15 }} /></Box>
        )}
      </Box>
      <Stack direction="row" alignItems="center">
        <ButtonBase
          onClick={() => setToggled(!open)}
          aria-expanded={open}
          sx={{ flex: 1, minWidth: 0, justifyContent: 'flex-start', gap: 1, px: 1.25, height: 38, borderRadius: '19px', transition: `border-radius ${motion.fast}`, '&:hover, &.Mui-focusVisible': { bgcolor: m3Tokens.surfaceContainerLow }, '&:active': { borderRadius: '10px' } }}
        >
          <Typography variant="body2" fontWeight={600} sx={{ flexShrink: 0 }}>
            {isDeveloper
              ? step.name
              : step.name === 'execute' && asking
                ? 'Wants to run a command'
                : step.name === 'execute' && pending
                  ? 'Running a command'
                  : (FRIENDLY_TOOL_NAMES[step.name] ?? step.name.replace(/_/g, ' '))}
          </Typography>
          <Typography noWrap sx={{ flex: 1, minWidth: 0, textAlign: 'left', fontFamily: mono, fontSize: 12.5, color: 'text.secondary' }}>
            {summarizeArgs(step.args, workspace)}
          </Typography>
          {change && (change.added > 0 || change.removed > 0) && <ChangeCount added={change.added} removed={change.removed} />}
          <Typography variant="caption" sx={{ flexShrink: 0, fontVariantNumeric: 'tabular-nums', color: bad ? 'error.main' : asking ? 'primary.main' : pending ? m3Tokens.tertiary : 'text.secondary' }}>
            {state}
          </Typography>
          <ChevronIcon sx={{ fontSize: 18, color: 'text.secondary', transform: open ? 'rotate(90deg)' : 'none', transition: `transform ${motion.fast}` }} />
        </ButtonBase>
        {file && documents.canOpen(file) && (
          <Tooltip title={`Open ${baseName(file)} beside the chat`}>
            <IconButton size="small" aria-label={`Open ${baseName(file)}`} onClick={() => documents.open(file)} sx={{ color: 'text.secondary' }}>
              <ViewIcon sx={{ fontSize: 17 }} />
            </IconButton>
          </Tooltip>
        )}
        {child && (
          <Tooltip title="Open the subagent's transcript">
            <IconButton size="small" aria-label="Open the subagent's transcript" onPointerEnter={() => onPreloadSession(child)} onFocus={() => onPreloadSession(child)} onClick={() => onOpenSession(child)} sx={{ color: 'text.secondary' }}>
              <OpenIcon sx={{ fontSize: 15 }} />
            </IconButton>
          </Tooltip>
        )}
        {isDeveloper && (
          <Tooltip title="Inspect raw event">
            <IconButton size="small" aria-label={`Inspect ${step.name}`} onClick={() => onInspect(step.result ?? step.call)} sx={{ color: 'text.secondary' }}>
              <InspectIcon sx={{ fontSize: 16 }} />
            </IconButton>
          </Tooltip>
        )}
      </Stack>
      <Collapse in={open} unmountOnExit>
        <Box sx={{ my: 0.75, borderRadius: 5, bgcolor: m3Tokens.surfaceContainerLow, overflow: 'hidden' }}>
          {change ? <DiffView diff={change.diff} /> : <StepInput step={step} />}
          {activity.length > 0 && (
            <Box component="pre" sx={{ ...blockSx, color: 'text.secondary', maxHeight: 180, borderBottom: `1px solid ${m3Tokens.outlineVariant}` }}>
              {activity.map((a) => [a.payload?.harness, a.payload?.status || a.payload?.type, a.payload?.detail || a.payload?.tool || a.payload?.text].filter(Boolean).join('  ')).join('\n')}
            </Box>
          )}
          {step.result?.payload?.images?.length > 0 && <Box sx={{ p: 1.5, pb: 0 }}><Attachments items={step.result!.payload.images} size={200} /></Box>}
          {!change && <Box component="pre" sx={{ ...blockSx, color: bad ? m3Tokens.error : m3Tokens.onSurface }}>
            {output || (asking ? (step.name === 'question' ? 'Waiting for your answer.' : step.name === 'request_credential' ? 'Waiting for you to enter it.' : 'Waiting for your approval.') : pending ? 'Waiting for output…' : lost ? 'This call ended without a saved result.' : '(no output)')}
          </Box>}
          {step.result?.payload?.spilled && (
            <Typography variant="caption" color="text.secondary" sx={{ display: 'block', px: 1.5, pb: 1.25 }}>
              Shortened. Full output ({(step.result.payload.orig_bytes / 1024).toFixed(0)} KB) is saved at {step.result.payload.spill_path}
            </Typography>
          )}
        </Box>
      </Collapse>
    </Box>
  );
});
