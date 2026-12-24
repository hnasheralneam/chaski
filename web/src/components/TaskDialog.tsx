import { useState } from 'react';
import { Button, Dialog, DialogActions, DialogContent, DialogTitle, MenuItem, Stack, TextField, Typography } from '@mui/material';
import type { ScheduleInput } from '../api';
import { DAYS, parseTiming, toCron, type Repeat, type Timing } from '../lib/timing';
import type { Schedule } from '../types';

const REPEATS: [Repeat, string][] = [
  ['once', 'Once'], ['hourly', 'Every hour'], ['daily', 'Every day'], ['weekdays', 'Weekdays'], ['weekly', 'Every week'], ['monthly', 'Every month'], ['custom', 'Custom (cron)'],
];

interface Props {
  /** The task to edit, or null to create one. */
  task: Schedule | null;
  models: string[];
  modelLabels?: Record<string, string>;
  onSave: (input: ScheduleInput) => Promise<unknown>;
  onClose: () => void;
}

export function TaskDialog({ task, models, modelLabels = {}, onSave, onClose }: Props) {
  const [title, setTitle] = useState(task?.title ?? '');
  const [prompt, setPrompt] = useState(task?.prompt ?? '');
  const [model, setModel] = useState(task?.model_alias ?? '');
  const [timing, setTiming] = useState<Timing>(() => parseTiming(task?.cron ?? '', task?.next_run));
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const set = (change: Partial<Timing>) => setTiming((t) => ({ ...t, ...change }));
  const { repeat } = timing;
  // The task's own model may have been removed since, or share its name with another alias.
  const choices = model && !models.includes(model) ? [...models, model] : models;

  const save = async () => {
    setSaving(true);
    try {
      await onSave({
        title, prompt, model_alias: model, cron: toCron(timing), enabled: task && task.cron ? task.enabled : true,
        ...(repeat === 'once' && { at: new Date(timing.at).toISOString() }),
      });
      onClose();
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not save the task');
      setSaving(false);
    }
  };

  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle>{task ? 'Edit task' : 'New task'}</DialogTitle>
      <DialogContent>
        <Stack spacing={2.5} sx={{ pt: 1 }}>
          <TextField autoFocus fullWidth size="small" label="Name" value={title} onChange={(e) => setTitle(e.target.value)} />
          <TextField fullWidth multiline minRows={3} maxRows={10} size="small" label="What should Chaski do?" value={prompt} onChange={(e) => setPrompt(e.target.value)} />
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
            <TextField select fullWidth size="small" label="Repeat" value={repeat} onChange={(e) => set({ repeat: e.target.value as Repeat, cron: timing.cron || toCron({ ...timing, repeat: 'daily' }) })}>
              {REPEATS.map(([value, label]) => <MenuItem key={value} value={value}>{label}</MenuItem>)}
            </TextField>
            {repeat === 'weekly' && (
              <TextField select fullWidth size="small" label="Day" value={timing.weekday} onChange={(e) => set({ weekday: Number(e.target.value) })}>
                {DAYS.map((d, i) => <MenuItem key={d} value={i}>{d}</MenuItem>)}
              </TextField>
            )}
            {repeat === 'monthly' && (
              <TextField select fullWidth size="small" label="Day of month" value={timing.monthday} helperText={timing.monthday > 28 ? 'Skipped in shorter months.' : undefined} onChange={(e) => set({ monthday: Number(e.target.value) })}>
                {Array.from({ length: 31 }, (_, i) => <MenuItem key={i} value={i + 1}>{i + 1}</MenuItem>)}
              </TextField>
            )}
            {repeat === 'once' && <TextField fullWidth size="small" type="datetime-local" label="When" value={timing.at} onChange={(e) => set({ at: e.target.value })} slotProps={{ inputLabel: { shrink: true } }} />}
            {repeat === 'hourly' && <TextField fullWidth size="small" type="number" label="Minute" value={Number(timing.time.slice(3))} onChange={(e) => set({ time: `00:${String(Math.min(59, Math.max(0, Number(e.target.value) || 0))).padStart(2, '0')}` })} />}
            {repeat === 'custom' && <TextField fullWidth size="small" label="Cron schedule" value={timing.cron} helperText="Minute, hour, day, month, weekday." onChange={(e) => set({ cron: e.target.value })} />}
            {['daily', 'weekdays', 'weekly', 'monthly'].includes(repeat) && <TextField fullWidth size="small" type="time" label="Time" value={timing.time} onChange={(e) => e.target.value && set({ time: e.target.value })} slotProps={{ inputLabel: { shrink: true } }} />}
          </Stack>
          <TextField select fullWidth size="small" label="Model" value={model} onChange={(e) => setModel(e.target.value)} slotProps={{ select: { displayEmpty: true }, inputLabel: { shrink: true } }}>
            <MenuItem value="">Default model</MenuItem>
            {choices.map((m) => <MenuItem key={m} value={m}>{modelLabels[m] ?? m}</MenuItem>)}
          </TextField>
          {error && <Typography role="alert" variant="body2" color="error">{error}</Typography>}
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" disabled={saving || !prompt.trim() || (repeat === 'once' && !timing.at)} onClick={save}>{task ? 'Save' : 'Create'}</Button>
      </DialogActions>
    </Dialog>
  );
}
