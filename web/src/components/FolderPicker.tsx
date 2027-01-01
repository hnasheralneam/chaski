import { useEffect, useState } from 'react';
import { Button, Dialog, DialogActions, DialogContent, DialogTitle, List, ListItemButton, ListItemIcon, ListItemText, TextField, Typography } from '@mui/material';
import FolderIcon from '@mui/icons-material/FolderOutlined';
import UpIcon from '@mui/icons-material/ArrowUpward';
import { api, type Folders } from '../api';

interface Props {
  open: boolean;
  initial: string;
  onPick: (path: string) => void;
  onClose: () => void;
}

/** Browses folders on the machine that runs Chaski. */
export function FolderPicker({ open, initial, onPick, onClose }: Props) {
  const [at, setAt] = useState<Folders | null>(null);
  const [typed, setTyped] = useState('');
  const [error, setError] = useState('');

  const go = (path: string) => api.folders(path).then((f) => { setAt(f); setTyped(f.path); setError(''); }, (e) => setError(e.message));
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => { if (open) go(initial); }, [open, initial]);

  const row = (name: string, path: string, Icon = FolderIcon) => (
    <ListItemButton key={path} onClick={() => go(path)}><ListItemIcon sx={{ minWidth: 34 }}><Icon fontSize="small" /></ListItemIcon><ListItemText primary={name} slotProps={{ primary: { noWrap: true } }} /></ListItemButton>
  );
  const join = (name: string) => (at!.path === '/' ? `/${name}` : `${at!.path}/${name}`);
  const moved = Boolean(at) && typed !== at!.path;

  return (
    <Dialog open={open} onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle>Choose a server folder</DialogTitle>
      <DialogContent sx={{ pb: 0 }}>
        <TextField
          fullWidth size="small" value={typed} error={Boolean(error)} helperText={error || 'On the Chaski server, not this computer. Commands start here.'} sx={{ mt: 0.5 }}
          slotProps={{ htmlInput: { 'aria-label': 'Folder path' } }} onChange={(e) => setTyped(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && go(typed)}
        />
        <List dense sx={{ height: 280, overflow: 'auto', my: 1 }}>
          {at && at.parent !== at.path && row('Parent folder', at.parent, UpIcon)}
          {at?.folders.map((name) => row(name, join(name)))}
          {at?.folders.length === 0 && <Typography variant="body2" color="text.secondary" sx={{ px: 2, py: 1 }}>No folders in here.</Typography>}
        </List>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose}>Cancel</Button>
        {moved ? <Button variant="contained" onClick={() => go(typed)}>Open</Button> : <Button variant="contained" disabled={!at} onClick={() => at && onPick(at.path)}>Use this folder</Button>}
      </DialogActions>
    </Dialog>
  );
}
