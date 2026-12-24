import { useState } from 'react';
import {
  Box, IconButton, List, ListItem, ListItemButton, ListItemText, ListSubheader, Stack, ToggleButton, Tooltip, Typography,
} from '@mui/material';
import MoreVertIcon from '@mui/icons-material/MoreVert';
import ForumIcon from '@mui/icons-material/ForumOutlined';
import ArchiveIcon from '@mui/icons-material/ArchiveOutlined';
import { dayGroup } from '../lib/format';
import { m3Tokens } from '../theme/m3';
import type { Session } from '../types';
import { SessionMenu, type SessionActions } from './SessionMenu';

interface Props {
  sessions: Session[];
  loaded: boolean;
  activeId: string | null;
  showArchived: boolean;
  onToggleArchived: () => void;
  onSelect: (id: string) => void;
  actions: SessionActions;
}

export function SessionList({ sessions, loaded, activeId, showArchived, onToggleArchived, onSelect, actions }: Props) {
  const [menu, setMenu] = useState<{ anchor: HTMLElement; session: Session } | null>(null);

  const groups: { label: string; items: Session[] }[] = [];
  for (const s of sessions) {
    const label = dayGroup(s.updated_at);
    const last = groups[groups.length - 1];
    if (last?.label === label) last.items.push(s);
    else groups.push({ label, items: [s] });
  }

  return (
    <Stack sx={{ width: 272, height: '100%', minHeight: 0, flexShrink: { xs: 1, md: 0 }, bgcolor: m3Tokens.surfaceContainerLow }}>
      <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ pl: 2.5, pr: 1.5, height: 60, flexShrink: 0 }}>
        <Typography variant="h6">Chaski</Typography>
        <Tooltip title={showArchived ? 'Hide archived' : 'Show archived'}>
          <ToggleButton value="archived" size="small" selected={showArchived} onChange={onToggleArchived} aria-label="Show archived sessions" sx={{ border: 0, borderRadius: 99, p: 0.75 }}>
            <ArchiveIcon sx={{ fontSize: 18 }} />
          </ToggleButton>
        </Tooltip>
      </Stack>

      <List dense sx={{ flex: 1, overflow: 'auto', px: 1.25, pt: 0 }}>
        {loaded && sessions.length === 0 && (
          <Typography variant="body2" color="text.secondary" sx={{ px: 1.5 }}>
            No sessions yet. Send a message to start one.
          </Typography>
        )}
        {groups.map((g) => (
          <Box component="li" key={g.label} sx={{ listStyle: 'none', pb: 1 }}>
            <Box component="ul" sx={{ p: 0 }}>
              <ListSubheader sx={{ bgcolor: m3Tokens.surfaceContainerLow, lineHeight: '32px', px: 1.5, fontSize: 12, fontWeight: 600 }}>
                {g.label}
              </ListSubheader>
              {g.items.map((s) => (
                <ListItem
                  key={s.id}
                  disablePadding
                  secondaryAction={
                    <IconButton edge="end" size="small" aria-label={`Actions for ${s.title}`} onClick={(e) => setMenu({ anchor: e.currentTarget, session: s })}>
                      <MoreVertIcon sx={{ fontSize: 18 }} />
                    </IconButton>
                  }
                  sx={{
                    '& .MuiListItemSecondaryAction-root': { right: 12, opacity: s.id === activeId ? 1 : 0 },
                    '&:hover .MuiListItemSecondaryAction-root, &:focus-within .MuiListItemSecondaryAction-root': { opacity: 1 },
                    '@media (hover: none)': { '& .MuiListItemSecondaryAction-root': { opacity: 1 } },
                  }}
                >
                  <ListItemButton selected={s.id === activeId} onClick={() => onSelect(s.id)} sx={{ minHeight: 38, px: 1.5, gap: 1 }}>
                    {s.status !== 'idle' && (
                      <Box role="img" aria-label={s.status} sx={{ width: 8, height: 8, flexShrink: 0, borderRadius: 9, bgcolor: m3Tokens.tertiary, animation: 'pulse 1.4s ease-in-out infinite', '@keyframes pulse': { '50%': { opacity: 0.35 } } }} />
                    )}
                    <ListItemText
                      primary={s.title}
                      slotProps={{ primary: { noWrap: true, variant: 'body2', sx: { opacity: s.archived_at ? 0.6 : 1 } } }}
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
