import { BottomNavigation, BottomNavigationAction, Box, ButtonBase, Fab, Stack, Tooltip, Typography } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import SearchIcon from '@mui/icons-material/Search';
import ChatIcon from '@mui/icons-material/ChatBubbleOutline';
import BookIcon from '@mui/icons-material/MenuBookOutlined';
import TuneIcon from '@mui/icons-material/Tune';
import { m3Tokens } from '../theme/m3';

export type View = 'chat' | 'wiki' | 'tools';

const DESTINATIONS = [
  { view: 'chat' as const, label: 'Sessions', Icon: ChatIcon },
  { view: 'wiki' as const, label: 'Wiki', Icon: BookIcon },
  { view: 'tools' as const, label: 'Tools', Icon: TuneIcon },
];

interface RailProps {
  view: View;
  onNavigate: (view: View) => void;
  onNew: () => void;
  onSearch: () => void;
}

function RailItem({ label, Icon, selected, onClick }: { label: string; Icon: typeof ChatIcon; selected?: boolean; onClick: () => void }) {
  return (
    <ButtonBase
      onClick={onClick}
      aria-current={selected ? 'page' : undefined}
      sx={{
        flexDirection: 'column', gap: 0.5, width: 72, py: 0.5, borderRadius: 3,
        color: selected ? m3Tokens.onSurface : m3Tokens.onSurfaceVariant,
        '&:hover .pill, &.Mui-focusVisible .pill': { bgcolor: selected ? m3Tokens.primaryContainer : m3Tokens.surfaceContainerHigh },
      }}
    >
      <Box className="pill" sx={{ display: 'grid', placeItems: 'center', width: 56, height: 32, borderRadius: 99, bgcolor: selected ? m3Tokens.primaryContainer : 'transparent', color: selected ? m3Tokens.onPrimaryContainer : 'inherit' }}>
        <Icon sx={{ fontSize: 22 }} />
      </Box>
      <Typography variant="caption" fontWeight={selected ? 600 : 500}>{label}</Typography>
    </ButtonBase>
  );
}

export function NavRail({ view, onNavigate, onNew, onSearch }: RailProps) {
  return (
    <Stack component="nav" alignItems="center" sx={{ width: 84, flexShrink: 0, py: 2, gap: 1.5, bgcolor: m3Tokens.surface }}>
      <Tooltip title="New session" placement="right">
        <Fab color="primary" size="medium" aria-label="New session" onClick={onNew} sx={{ borderRadius: 4, boxShadow: 'none', mb: 1.5 }}>
          <AddIcon />
        </Fab>
      </Tooltip>
      {DESTINATIONS.map((d) => (
        <RailItem key={d.view} label={d.label} Icon={d.Icon} selected={view === d.view} onClick={() => onNavigate(d.view)} />
      ))}
      <Box sx={{ flex: 1 }} />
      <Tooltip title="Search all sessions (Ctrl+K)" placement="right">
        <span><RailItem label="Search" Icon={SearchIcon} onClick={onSearch} /></span>
      </Tooltip>
    </Stack>
  );
}

export function BottomBar({ view, onNavigate }: Pick<RailProps, 'view' | 'onNavigate'>) {
  return (
    <BottomNavigation value={view} showLabels onChange={(_, v) => onNavigate(v)} sx={{ flexShrink: 0, bgcolor: m3Tokens.surfaceContainerLow }}>
      {DESTINATIONS.map(({ view: v, label, Icon }) => (
        <BottomNavigationAction key={v} value={v} label={label} icon={<Icon />} />
      ))}
    </BottomNavigation>
  );
}
