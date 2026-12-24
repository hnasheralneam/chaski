import type { ReactNode } from 'react';
import { Divider, ListItemIcon, ListItemText, Menu, MenuItem } from '@mui/material';
import EditIcon from '@mui/icons-material/DriveFileRenameOutline';
import CompressIcon from '@mui/icons-material/Compress';
import DownloadIcon from '@mui/icons-material/DownloadOutlined';
import RefreshIcon from '@mui/icons-material/Refresh';
import ArchiveIcon from '@mui/icons-material/ArchiveOutlined';
import UnarchiveIcon from '@mui/icons-material/UnarchiveOutlined';
import PinIcon from '@mui/icons-material/PushPinOutlined';
import UnpinIcon from '@mui/icons-material/PushPin';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import { exportURL } from '../api';
import type { Session } from '../types';

export interface SessionActions {
  rename: (s: Session) => void;
  compact: (s: Session) => void;
  reloadTools: (s: Session) => void;
  toggleArchive: (s: Session) => void;
  togglePin: (s: Session) => void;
  remove: (s: Session) => void;
}

interface Props {
  anchor: HTMLElement | null;
  session: Session | null;
  actions: SessionActions;
  /** Shown first, where the header has no room for them. */
  extra?: ReactNode;
  onClose: () => void;
}

export function SessionMenu({ anchor, session, actions, extra, onClose }: Props) {
  const run = (fn: (s: Session) => void) => () => {
    onClose();
    if (session) fn(session);
  };
  const busy = session?.status !== 'idle';

  return (
    <Menu anchorEl={anchor} open={Boolean(anchor && session)} onClose={onClose}>
      {extra}
      <MenuItem onClick={run(actions.togglePin)}>
        <ListItemIcon>{session?.pinned_at ? <UnpinIcon fontSize="small" /> : <PinIcon fontSize="small" />}</ListItemIcon>
        <ListItemText>{session?.pinned_at ? 'Unpin' : 'Pin to top'}</ListItemText>
      </MenuItem>
      <MenuItem onClick={run(actions.rename)}>
        <ListItemIcon><EditIcon fontSize="small" /></ListItemIcon>
        <ListItemText>Rename</ListItemText>
      </MenuItem>
      <MenuItem onClick={run(actions.compact)} disabled={busy}>
        <ListItemIcon><CompressIcon fontSize="small" /></ListItemIcon>
        <ListItemText>Compact context</ListItemText>
      </MenuItem>
      <MenuItem onClick={run(actions.reloadTools)}>
        <ListItemIcon><RefreshIcon fontSize="small" /></ListItemIcon>
        <ListItemText>Reload prompt and tools</ListItemText>
      </MenuItem>
      <MenuItem component="a" href={session ? exportURL(session.id, 'md') : undefined} download onClick={onClose}>
        <ListItemIcon><DownloadIcon fontSize="small" /></ListItemIcon>
        <ListItemText>Export as Markdown</ListItemText>
      </MenuItem>
      <MenuItem component="a" href={session ? exportURL(session.id, 'json') : undefined} download onClick={onClose}>
        <ListItemIcon><DownloadIcon fontSize="small" /></ListItemIcon>
        <ListItemText>Export as JSON</ListItemText>
      </MenuItem>
      <MenuItem onClick={run(actions.toggleArchive)}>
        <ListItemIcon>{session?.archived_at ? <UnarchiveIcon fontSize="small" /> : <ArchiveIcon fontSize="small" />}</ListItemIcon>
        <ListItemText>{session?.archived_at ? 'Unarchive' : 'Archive'}</ListItemText>
      </MenuItem>
      <Divider />
      <MenuItem onClick={run(actions.remove)} sx={{ color: 'error.main' }}>
        <ListItemIcon><DeleteIcon fontSize="small" color="error" /></ListItemIcon>
        <ListItemText>Delete</ListItemText>
      </MenuItem>
    </Menu>
  );
}
