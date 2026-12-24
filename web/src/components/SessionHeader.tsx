import { useState } from 'react';
import { Box, Button, Chip, IconButton, Stack, Tooltip, Typography } from '@mui/material';
import BackIcon from '@mui/icons-material/ArrowBack';
import FilesIcon from '@mui/icons-material/DifferenceOutlined';
import MenuIcon from '@mui/icons-material/Menu';
import MoreVertIcon from '@mui/icons-material/MoreVert';
import { compactNumber } from '../lib/format';
import { m3Tokens } from '../theme/m3';
import type { SessionDetail } from '../types';
import { WavyMeter } from './Shapes';
import { SessionMenu, type SessionActions } from './SessionMenu';

interface Props {
  detail: SessionDetail | null;
  isMobile: boolean;
  actions: SessionActions;
  onOpenDrawer: () => void;
  onOpenFiles: () => void;
  onOpenParent: (id: string) => void;
}

export function SessionHeader({ detail, isMobile, actions, onOpenDrawer, onOpenFiles, onOpenParent }: Props) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const session = detail?.session ?? null;
  const used = detail?.token_stats.total_tokens ?? 0;
  const limit = detail?.context_limit ?? 0;
  const pct = limit > 0 ? Math.min(100, (used / limit) * 100) : 0;
  const cache = detail?.token_stats.cache_hit_pct ?? 0;
  const barColor = pct > 90 ? m3Tokens.error : pct > 70 ? m3Tokens.primary : m3Tokens.tertiary;

  return (
    <Stack component="header" direction="row" alignItems="center" sx={{ height: { xs: 64, md: 76 }, flexShrink: 0, px: { xs: 1, md: 3 }, gap: { xs: 1, md: 2 } }}>
      {isMobile && <IconButton aria-label="Open sessions" onClick={onOpenDrawer}><MenuIcon /></IconButton>}
      {session?.parent_id && <Button size="small" color="inherit" startIcon={<BackIcon />} onClick={() => onOpenParent(session.parent_id!)} sx={{ flexShrink: 0, color: 'text.secondary' }}>{isMobile ? 'Back' : 'Main session'}</Button>}
      <Box sx={{ flex: 1, minWidth: 0 }}>
        <Typography component="h1" variant="h6" noWrap sx={{ fontSize: { xs: 17, md: 20 }, lineHeight: 1.3 }}>{session?.title ?? 'New session'}</Typography>
        {session && <Typography variant="caption" color="text.secondary" noWrap title={session.workspace_path} sx={{ display: 'block', lineHeight: 1.2 }}>{session.parent_id ? 'Subagent in ' : ''}{session.workspace_path.split('/').slice(-2).join('/')}</Typography>}
      </Box>
      {session?.archived_at && <Chip size="small" label="Archived" variant="outlined" />}
      {detail && used > 0 && (
        <Tooltip title={`${used.toLocaleString()} of ${limit.toLocaleString()} context tokens (${pct.toFixed(1)}%). ${cache.toFixed(0)}% of all prompt tokens in this session came from cache.`}>
          <Stack direction="row" alignItems="center" spacing={1} sx={{ flexShrink: 0 }}>
            {!isMobile && (
              <Typography variant="caption" color="text.secondary" sx={{ fontVariantNumeric: 'tabular-nums' }}>
                {cache.toFixed(0)}% cached
              </Typography>
            )}
            <WavyMeter percent={pct} width={isMobile ? 40 : 112} color={barColor} />
            <Typography variant="caption" color="text.secondary" sx={{ fontVariantNumeric: 'tabular-nums' }}>
              {compactNumber(used)}{isMobile ? '' : ` / ${compactNumber(limit)}`}
            </Typography>
          </Stack>
        </Tooltip>
      )}
      {session && <Tooltip title="Changed files"><IconButton aria-label="Changed files" onClick={onOpenFiles}><FilesIcon sx={{ fontSize: 21 }} /></IconButton></Tooltip>}
      {session && !session.parent_id && (
        <IconButton aria-label="Session actions" edge="end" onClick={(e) => setAnchor(e.currentTarget)}><MoreVertIcon /></IconButton>
      )}
      <SessionMenu anchor={anchor} session={session} actions={actions} onClose={() => setAnchor(null)} />
    </Stack>
  );
}
