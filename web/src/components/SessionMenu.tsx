import { useState, type ReactNode } from 'react';
import { Collapse, Divider, ListItemIcon, ListItemText, Menu, MenuItem } from '@mui/material';
import EditIcon from '@mui/icons-material/DriveFileRenameOutline';
import CompressIcon from '@mui/icons-material/Compress';
import DownloadIcon from '@mui/icons-material/DownloadOutlined';
import ExpandIcon from '@mui/icons-material/ExpandMore';
import RefreshIcon from '@mui/icons-material/Refresh';
import ArchiveIcon from '@mui/icons-material/ArchiveOutlined';
import UnarchiveIcon from '@mui/icons-material/UnarchiveOutlined';
import PinIcon from '@mui/icons-material/PushPinOutlined';
import UnpinIcon from '@mui/icons-material/PushPin';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import { exportURL } from '../api';
import { useExperience } from '../lib/experience';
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
  const { isDeveloper } = useExperience();
  const [showAdvanced, setShowAdvanced] = useState(false);
  const close = () => {
    setShowAdvanced(false);
    onClose();
  };
  const run = (fn: (s: Session) => void) => () => {
    close();
    if (session) fn(session);
  };
  const busy = session?.status !== 'idle';

  return (
    <Menu anchorEl={anchor} open={Boolean(anchor && session)} onClose={close}>
      {extra}
      <MenuItem onClick={run(actions.togglePin)}>
        <ListItemIcon>{session?.pinned_at ? <UnpinIcon fontSize="small" /> : <PinIcon fontSize="small" />}</ListItemIcon>
        <ListItemText>{session?.pinned_at ? 'Unpin' : 'Pin to top'}</ListItemText>
      </MenuItem>
      <MenuItem onClick={run(actions.rename)}>
        <ListItemIcon><EditIcon fontSize="small" /></ListItemIcon>
        <ListItemText>Rename</ListItemText>
      </MenuItem>
      <MenuItem component="a" href={session ? exportURL(session.id, 'md') : undefined} download onClick={close}>
        <ListItemIcon><DownloadIcon fontSize="small" /></ListItemIcon>
        <ListItemText>Export</ListItemText>
      </MenuItem>
      <MenuItem onClick={run(actions.toggleArchive)}>
        <ListItemIcon>{session?.archived_at ? <UnarchiveIcon fontSize="small" /> : <ArchiveIcon fontSize="small" />}</ListItemIcon>
        <ListItemText>{session?.archived_at ? 'Unarchive' : 'Archive'}</ListItemText>
      </MenuItem>
      <Divider />
      <MenuItem onClick={() => setShowAdvanced((v) => !v)} aria-expanded={showAdvanced}>
        <ListItemIcon><ExpandIcon fontSize="small" sx={{ transform: showAdvanced || isDeveloper ? 'rotate(180deg)' : 'none', transition: 'transform 150ms' }} /></ListItemIcon>
        <ListItemText>Advanced</ListItemText>
      </MenuItem>
      <Collapse in={showAdvanced || isDeveloper} unmountOnExit>
        <MenuItem onClick={run(actions.compact)} disabled={busy}>
          <ListItemIcon><CompressIcon fontSize="small" /></ListItemIcon>
          <ListItemText>Compact context</ListItemText>
        </MenuItem>
        <MenuItem onClick={run(actions.reloadTools)}>
          <ListItemIcon><RefreshIcon fontSize="small" /></ListItemIcon>
          <ListItemText>Reload prompt and tools</ListItemText>
        </MenuItem>
        <MenuItem component="a" href={session ? exportURL(session.id, 'json') : undefined} download onClick={close}>
          <ListItemIcon><DownloadIcon fontSize="small" /></ListItemIcon>
          <ListItemText>Export as JSON</ListItemText>
        </MenuItem>
      </Collapse>
      <Divider />
      <MenuItem onClick={run(actions.remove)} sx={{ color: 'error.main' }}>
        <ListItemIcon><DeleteIcon fontSize="small" color="error" /></ListItemIcon>
        <ListItemText>Delete</ListItemText>
      </MenuItem>
    </Menu>
  );
}
