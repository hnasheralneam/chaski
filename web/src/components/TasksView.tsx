import { useCallback, useEffect, useState } from 'react';
import { Box, Button, ButtonBase, Collapse, IconButton, Stack, Switch, Tooltip, Typography } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import ChevronIcon from '@mui/icons-material/ChevronRight';
import RunIcon from '@mui/icons-material/PlayArrow';
import EditIcon from '@mui/icons-material/EditOutlined';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import TasksIcon from '@mui/icons-material/Schedule';
import { api } from '../api';
import { clock, duration } from '../lib/format';
import { describeCron } from '../lib/timing';
import { m3Tokens, motion, segmented } from '../theme/m3';
import type { Schedule, ScheduleRun } from '../types';
import { ConfirmDialog } from './ConfirmDialog';
import { EmptyState } from './EmptyState';
import { Page } from './Page';
import { TaskDialog } from './TaskDialog';

const RESULTS: Record<string, string> = { running: 'Running', ok: 'Finished', failed: 'Failed', stopped: 'Stopped', paused: 'Paused early', skipped: 'Skipped' };

function Runs({ task, version, onOpen }: { task: Schedule; version: number; onOpen: (id: string) => void }) {
  const [runs, setRuns] = useState<ScheduleRun[] | null>(null);
  useEffect(() => { api.scheduleRuns(task.id).then((r) => setRuns(r.runs ?? []), () => setRuns([])); }, [task.id, version]);
  if (!runs) return null;
  return (
    <Box sx={{ px: 2, pb: 2 }}>
      <Typography variant="body2" sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', mb: 1.5, ...(task.kind === 'command' && { fontFamily: 'monospace' }) }}>
        {task.kind === 'command' ? task.command : task.prompt}
      </Typography>
      <Typography variant="subtitle2" sx={{ mb: 0.5 }}>History</Typography>
      {runs.length === 0 && <Typography variant="body2" color="text.secondary">This task has not run yet.</Typography>}
      {runs.map((r) => (
        <ButtonBase key={r.id} disabled={!r.session_id} onClick={() => r.session_id && onOpen(r.session_id)} sx={{ display: 'flex', width: '100%', gap: 1.5, px: 1, mx: -1, py: 0.75, borderRadius: 2, textAlign: 'left', justifyContent: 'flex-start', '&:hover, &.Mui-focusVisible': { bgcolor: m3Tokens.surfaceContainerHigh } }}>
          <Typography variant="body2" noWrap sx={{ width: 128, flexShrink: 0 }}>{clock(r.started_at)}</Typography>
          <Typography variant="body2" color={r.status === 'failed' ? 'error' : r.status === 'running' ? 'secondary' : 'text.secondary'} sx={{ width: 84, flexShrink: 0 }}>{RESULTS[r.status] ?? r.status}</Typography>
          <Typography variant="body2" color="text.secondary" noWrap sx={{ flex: 1, minWidth: 0 }}>{r.summary.split('\n')[0]}</Typography>
          {r.finished_at && r.status !== 'skipped' && <Typography variant="caption" color="text.secondary">{duration(Date.parse(r.finished_at) - Date.parse(r.started_at))}</Typography>}
        </ButtonBase>
      ))}
    </Box>
  );
}

interface Props {
  models: string[];
  modelLabels?: Record<string, string>;
  /** Changes when a run starts or ends. */
  version: number;
  onOpen: (sessionId: string) => void;
  attempt: (fn: () => Promise<unknown>) => Promise<boolean>;
  onError: (e: unknown) => void;
}

export function TasksView({ models, modelLabels, version, onOpen, attempt, onError }: Props) {
  const [tasks, setTasks] = useState<Schedule[] | null>(null);
  const [open, setOpen] = useState('');
  const [editing, setEditing] = useState<Schedule | 'new' | null>(null);
  const [deleting, setDeleting] = useState<Schedule | null>(null);
  const load = useCallback(() => api.schedules().then((r) => setTasks(r.schedules ?? [])).catch(onError), [onError]);
  useEffect(() => { load(); }, [load, version]);
  const act = (fn: () => Promise<unknown>) => attempt(async () => { await fn(); await load(); });

  const when = (t: Schedule) => {
    const prefix = t.kind === 'command' ? 'Command · ' : '';
    if (t.enabled && t.next_run) return `${prefix}${t.cron ? `${describeCron(t.cron)}, next` : 'Once,'} ${clock(t.next_run)}`;
    return `${prefix}${t.cron ? `${describeCron(t.cron)}, paused` : 'Done'}`;
  };

  return (
    <Page title="Tasks" actions={<Button variant="contained" startIcon={<AddIcon />} onClick={() => setEditing('new')}>New task</Button>}>
      {tasks?.length === 0 && (
        <EmptyState icon={<TasksIcon />} title="No tasks yet">Nothing is scheduled. Create a task here, or tell Chaski in a chat: “every weekday at 9, summarize what I need to focus on today.”</EmptyState>
      )}
      <Box sx={segmented}>
        {tasks?.map((t) => (
          <Box key={t.id}>
            <Stack direction="row" alignItems="center" flexWrap="wrap" sx={{ pr: 1 }}>
              <ButtonBase onClick={() => setOpen(open === t.id ? '' : t.id)} aria-expanded={open === t.id} sx={{ flex: '1 1 240px', minWidth: 0, gap: 1, px: 2, pt: 1.75, pb: { xs: 0.5, md: 1.75 }, justifyContent: 'flex-start', textAlign: 'left' }}>
                <ChevronIcon sx={{ fontSize: 18, color: 'text.secondary', transform: open === t.id ? 'rotate(90deg)' : 'none', transition: `transform ${motion.fast}` }} />
                <Box sx={{ minWidth: 0 }}>
                  <Typography variant="subtitle1" noWrap sx={{ opacity: t.enabled ? 1 : 0.65 }}>{t.title}</Typography>
                  <Typography variant="caption" color="text.secondary" sx={{ display: 'block' }}>
                    {when(t)}{t.last_status === 'failed' && <Box component="span" sx={{ color: 'error.main' }}>. Last run failed</Box>}{t.last_status === 'running' && <Box component="span" sx={{ color: 'secondary.main' }}>. Running now</Box>}
                  </Typography>
                </Box>
              </ButtonBase>
              <Stack direction="row" alignItems="center" sx={{ ml: 'auto' }}>
                <Tooltip title="Run now"><span><IconButton size="small" aria-label={`Run ${t.title} now`} disabled={t.last_status === 'running'} onClick={() => act(() => api.runSchedule(t.id))}><RunIcon fontSize="small" /></IconButton></span></Tooltip>
                <Tooltip title="Edit"><IconButton size="small" aria-label={`Edit ${t.title}`} onClick={() => setEditing(t)}><EditIcon fontSize="small" /></IconButton></Tooltip>
                <Tooltip title="Delete"><IconButton size="small" aria-label={`Delete ${t.title}`} onClick={() => setDeleting(t)}><DeleteIcon fontSize="small" /></IconButton></Tooltip>
                {t.cron && <Switch checked={t.enabled} slotProps={{ input: { 'aria-label': `${t.title} is on` } }} onChange={(e) => act(() => api.saveSchedule({ enabled: e.target.checked }, t.id))} />}
              </Stack>
            </Stack>
            <Collapse in={open === t.id} unmountOnExit><Runs task={t} version={version} onOpen={onOpen} /></Collapse>
          </Box>
        ))}
      </Box>
      {editing && <TaskDialog task={editing === 'new' ? null : editing} models={models} modelLabels={modelLabels} onClose={() => setEditing(null)} onSave={async (input) => { await api.saveSchedule(input, editing === 'new' ? undefined : editing.id); await load(); }} />}
      <ConfirmDialog open={Boolean(deleting)} title="Delete this task?" body={`“${deleting?.title}” stops running and its history is removed. Sessions it created stay available through search.`} confirmLabel="Delete" onClose={() => setDeleting(null)} onConfirm={() => { const t = deleting; setDeleting(null); if (t) act(() => api.deleteSchedule(t.id)); }} />
    </Page>
  );
}
