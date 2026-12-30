import { useState } from 'react';
import {
  Box, IconButton, List, ListItem, ListItemButton, ListItemText, ListSubheader, Stack, ToggleButton, Tooltip, Typography,
} from '@mui/material';
import MoreVertIcon from '@mui/icons-material/MoreVert';
import ForumIcon from '@mui/icons-material/ForumOutlined';
import ApprovalIcon from '@mui/icons-material/FrontHandOutlined';
import FolderIcon from '@mui/icons-material/FolderOutlined';
import ArchiveIcon from '@mui/icons-material/ArchiveOutlined';
import UnarchiveIcon from '@mui/icons-material/UnarchiveOutlined';
import CheckCircleIcon from '@mui/icons-material/CheckCircleOutline';
import ErrorOutlineIcon from '@mui/icons-material/ErrorOutline';
import { groupSessions, isFailed, isUnread, isWorking, waitingOnUser, type Grouping } from '../lib/projects';
import { m3Tokens, rounded } from '../theme/m3';
import type { PendingApproval, Session } from '../types';
import { Loader } from './Shapes';
import { SessionMenu, type SessionActions } from './SessionMenu';

interface Props {
  sessions: Session[];
  approvals: PendingApproval[];
  loaded: boolean;
  activeId: string | null;
  showArchived: boolean;
  onToggleArchived: () => void;
  onSelect: (id: string) => void;
  actions: SessionActions;
  /** Custom pixel width when docked on desktop. */
  width?: number;
  /** Render inside a floating rounded container (desktop). */
  docked?: boolean;
}

const toggle = { minHeight: 36, width: 36, p: 0, borderRadius: '18px', '&:not(.Mui-selected)': { bgcolor: 'transparent' } };

const GROUPING = 'chaski-grouping';

function savedGrouping(): Grouping {
  try { return localStorage.getItem(GROUPING) === 'project' ? 'project' : 'day'; } catch { return 'day'; }
}

export function SessionList({ sessions, approvals, loaded, activeId, showArchived, onToggleArchived, onSelect, actions, width, docked }: Props) {
  const [menu, setMenu] = useState<{ anchor: HTMLElement; session: Session } | null>(null);

  const [grouping, setGrouping] = useState(savedGrouping);
  const regroup = () => {
    const next = grouping === 'day' ? 'project' : 'day';
    setGrouping(next);
    try { localStorage.setItem(GROUPING, next); } catch { /* applies until the page closes */ }
  };
  const groups = groupSessions(sessions, grouping);
  const waits = waitingOnUser(approvals);

  return (
    <Stack
      component="aside"
      aria-label="Sessions"
      sx={{
        width: width ?? 280,
        maxWidth: width !== undefined ? 'min(520px, calc(100vw - 420px))' : undefined,
        height: docked ? 'calc(100% - 24px)' : '100%',
        minHeight: 0,
        flexShrink: { xs: 1, md: 0 },
        ...(docked && {
          my: 1.5,
          borderRadius: '28px',
          bgcolor: m3Tokens.surfaceContainerLow,
          overflow: 'hidden',
        }),
      }}
    >
      <Stack direction="row" alignItems="center" spacing={0.5} sx={{ pl: 2.5, pr: 1.5, height: 76, flexShrink: 0 }}>
        <Typography variant="h5">Chaski</Typography>
        <Box sx={{ flex: 1 }} />
        <Tooltip title={grouping === 'project' ? 'Group by day' : 'Group by project'}>
          <ToggleButton value="project" size="small" selected={grouping === 'project'} onChange={regroup} aria-label="Group by project" sx={toggle}>
            <FolderIcon sx={{ fontSize: 18 }} />
          </ToggleButton>
        </Tooltip>
        <Tooltip title={showArchived ? 'Hide archived' : 'Show archived'}>
          <ToggleButton value="archived" size="small" selected={showArchived} onChange={onToggleArchived} aria-label="Show archived sessions" sx={toggle}>
            <ArchiveIcon sx={{ fontSize: 18 }} />
          </ToggleButton>
        </Tooltip>
      </Stack>

      <List dense sx={{ flex: 1, overflow: 'auto', px: 1.25, pt: 0 }}>
        {loaded && sessions.length === 0 && (
          <Typography component="li" variant="body2" color="text.secondary" sx={{ listStyle: 'none', px: 1.5 }}>
            No sessions yet. Send a message to start one.
          </Typography>
        )}
        {groups.map((g) => (
          <Box component="li" key={g.key} sx={{ listStyle: 'none', pb: 1 }}>
            <Box component="ul" sx={{ p: 0 }}>
              <ListSubheader title={g.hint} sx={{ bgcolor: m3Tokens.surfaceContainerLow, color: 'text.secondary', lineHeight: '32px', px: 1.5, fontSize: 13, fontWeight: 600, ...rounded }}>
                {g.label}
              </ListSubheader>
              {g.items.map((s) => (
                <ListItem
                  key={s.id}
                  disablePadding
                  secondaryAction={
                    <>
                      <Tooltip title={s.archived_at ? 'Unarchive' : 'Archive'}>
                        <IconButton className="quick-archive" size="small" aria-label={`${s.archived_at ? 'Unarchive' : 'Archive'} ${s.title}`} onClick={() => actions.toggleArchive(s)}>
                          {s.archived_at ? <UnarchiveIcon sx={{ fontSize: 18 }} /> : <ArchiveIcon sx={{ fontSize: 18 }} />}
                        </IconButton>
                      </Tooltip>
                      <IconButton edge="end" size="small" aria-label={`Actions for ${s.title}`} onClick={(e) => setMenu({ anchor: e.currentTarget, session: s })}>
                        <MoreVertIcon sx={{ fontSize: 18 }} />
                      </IconButton>
                    </>
                  }
                  sx={{
                    '& .MuiListItemSecondaryAction-root': { right: 12, opacity: s.id === activeId ? 1 : 0 },
                    '&:hover .MuiListItemSecondaryAction-root, &:focus-within .MuiListItemSecondaryAction-root': { opacity: 1 },
                    // The active row keeps its menu button in view, but archive only appears on hover or keyboard focus.
                    '& .quick-archive': { opacity: 0 },
                    '&:hover .quick-archive, &:has(:focus-visible) .quick-archive': { opacity: 1 },
                    // Room for both buttons is always reserved, so titles do not rewrap on hover.
                    '& > .MuiListItemButton-root': { pr: '76px' },
                    '@media (hover: none)': {
                      '& .MuiListItemSecondaryAction-root': { opacity: 1 },
                      '& .quick-archive': { display: 'none' },
                      '& > .MuiListItemButton-root': { pr: '48px' },
                    },
                  }}
                >
                  <ListItemButton selected={s.id === activeId} onClick={() => onSelect(s.id)} sx={{ minHeight: 42, py: 0.75, px: 1.75, gap: 1.25 }}>
                    {waits(s) && <ApprovalIcon titleAccess="Needs your approval" color="primary" sx={{ fontSize: 18 }} />}
                    {isWorking(s) && !waits(s) && (
                      <Loader size={18} label={s.status === 'idle' ? 'subagents working' : s.status} />
                    )}
                    {isFailed(s) && !waits(s) && (
                      <ErrorOutlineIcon
                        titleAccess={isUnread(s) ? 'Failed (unread)' : 'Failed'}
                        sx={{ fontSize: 18, color: m3Tokens.error, flexShrink: 0 }}
                      />
                    )}
                    {!isWorking(s) && !isFailed(s) && !waits(s) && isUnread(s) && (
                      s.last_outcome === 'ok' ? (
                        <CheckCircleIcon
                          titleAccess="Completed (unread)"
                          sx={{ fontSize: 18, color: m3Tokens.tertiary, flexShrink: 0 }}
                        />
                      ) : (
                        <Box role="img" aria-label="Unread" title="Unread" sx={{ mx: '4px', width: 10, height: 10, flexShrink: 0, borderRadius: 9, bgcolor: m3Tokens.primary }} />
                      )
                    )}
                    <ListItemText
                      primary={s.title}
                      title={s.title}
                      slotProps={{ primary: { variant: 'body2', fontWeight: s.id === activeId || (!isWorking(s) && isUnread(s)) ? 600 : 450, sx: { opacity: s.archived_at ? 0.6 : 1, lineHeight: 1.35, display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden', overflowWrap: 'anywhere' } } }}
                    />
                    {s.discord_thread_id && <ForumIcon titleAccess="Linked to Discord" sx={{ fontSize: 15, opacity: 0.7 }} />}
                    {s.archived_at && <ArchiveIcon titleAccess="Archived" sx={{ fontSize: 15, opacity: 0.7 }} />}
                  </ListItemButton>
                </ListItem>
              ))}
            </Box>
          </Box>
        ))}
      </List>
      <SessionMenu anchor={menu?.anchor ?? null} session={menu?.session ?? null} actions={actions} onClose={() => setMenu(null)} />
    </Stack>
  );
}
