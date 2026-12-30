import { useEffect, useState } from 'react';
import { Box, Button, Checkbox, Dialog, DialogActions, DialogContent, DialogTitle, List, ListItemButton, ListItemText, Typography } from '@mui/material';
import { api } from '../api';
import { contextLabel, matchesQuery, type DiscoveredModel } from '../lib/models';
import type { Endpoint } from '../lib/settings';
import { SearchField } from './SearchField';
import { Loader } from './Shapes';

/** More rows than this are slow to draw, and nobody reads them. */
const SHOWN = 200;

interface Props {
  endpoint: Endpoint;
  /** What the endpoint offers, when that was just asked. */
  initial?: DiscoveredModel[];
  /** Names of its models that are already set up. */
  used: string[];
  onAdd: (picked: DiscoveredModel[], all: DiscoveredModel[]) => void;
  onClose: () => void;
}

/** Chooses which of an endpoint's models Chaski offers. */
export function ModelBrowser({ endpoint, initial, used, onAdd, onClose }: Props) {
  const [models, setModels] = useState<DiscoveredModel[] | null>(initial ?? null);
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [query, setQuery] = useState('');
  const [error, setError] = useState('');

  useEffect(() => {
    if (initial) return;
    let current = true;
    api.discoverModels(endpoint.id).then((r) => { if (current) setModels(r.models ?? []); }, (e) => { if (current) setError(e.message); });
    return () => { current = false; };
  }, [endpoint.id, initial]);

  const shown = models?.filter((m) => matchesQuery(query, m.id)) ?? [];
  const toggle = (id: string) => setPicked((old) => {
    const next = new Set(old);
    if (!next.delete(id)) next.add(id);
    return next;
  });
  const about = (m: DiscoveredModel) => {
    const context = m.context_window || m.listed_context;
    return [context && `${contextLabel(context)} context`, m.supports_vision && 'sees images', m.supports_audio && 'hears audio', used.includes(m.id) && 'already added'].filter(Boolean).join(' · ');
  };

  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle>Add models from {endpoint.name}</DialogTitle>
      <DialogContent sx={{ pb: 0 }}>
        <Box sx={{ pt: 0.5 }}><SearchField label="Search models" value={query} onChange={setQuery} /></Box>
        {error && <Typography role="alert" variant="body2" color="error" sx={{ mt: 1.5, overflowWrap: 'anywhere' }}>{error}</Typography>}
        <List dense sx={{ height: 'min(420px, 50dvh)', overflow: 'auto', my: 1 }}>
          {!models && !error && <Box sx={{ display: 'grid', placeItems: 'center', py: 6 }}><Loader label="Loading models" /></Box>}
          {shown.slice(0, SHOWN).map((m) => (
            <ListItemButton key={m.id} role="checkbox" aria-checked={used.includes(m.id) || picked.has(m.id)} disabled={used.includes(m.id)} onClick={() => toggle(m.id)}>
              <Checkbox edge="start" size="small" tabIndex={-1} disableRipple checked={used.includes(m.id) || picked.has(m.id)} slotProps={{ input: { 'aria-hidden': true } }} />
              <ListItemText primary={m.id} secondary={about(m)} slotProps={{ primary: { sx: { overflowWrap: 'anywhere' } } }} />
            </ListItemButton>
          ))}
          {shown.length > SHOWN && <Typography variant="body2" color="text.secondary" sx={{ px: 2, py: 1 }}>{shown.length - SHOWN} more. Search to narrow them down.</Typography>}
          {models && !shown.length && <Typography variant="body2" color="text.secondary" sx={{ px: 2, py: 1 }}>{models.length ? 'No model matches.' : 'This endpoint does not list its models. Add them by name instead.'}</Typography>}
        </List>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" disabled={!picked.size} onClick={() => onAdd(models!.filter((m) => picked.has(m.id)), models!)}>Add{picked.size > 0 && ` ${picked.size}`}</Button>
      </DialogActions>
    </Dialog>
  );
}
