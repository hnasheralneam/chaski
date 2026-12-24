import { useState } from 'react';
import { Box, Chip, IconButton, Stack, Tooltip, Typography } from '@mui/material';
import MenuIcon from '@mui/icons-material/Menu';
import MoreVertIcon from '@mui/icons-material/MoreVert';
import SearchIcon from '@mui/icons-material/Search';
import { compactNumber } from '../lib/format';
import { m3Tokens } from '../theme/m3';
import type { SessionDetail } from '../types';
import { SessionMenu, type SessionActions } from './SessionMenu';

interface Props {
  detail: SessionDetail | null;
  isMobile: boolean;
  actions: SessionActions;
  onOpenDrawer: () => void;
  onSearch: () => void;
}

export function SessionHeader({ detail, isMobile, actions, onOpenDrawer, onSearch }: Props) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const session = detail?.session ?? null;
  const used = detail?.token_stats.total_tokens ?? 0;
  const limit = detail?.context_limit ?? 0;
  const pct = limit > 0 ? Math.min(100, (used / limit) * 100) : 0;
  const cache = detail?.token_stats.cache_hit_pct ?? 0;
  const barColor = pct > 90 ? m3Tokens.error : pct > 70 ? m3Tokens.primary : m3Tokens.tertiary;

  return (
    <Stack component="header" direction="row" alignItems="center" sx={{ height: 60, flexShrink: 0, px: { xs: 1, md: 3 }, gap: { xs: 1, md: 2 } }}>
      {isMobile && <IconButton aria-label="Open sessions" onClick={onOpenDrawer}><MenuIcon /></IconButton>}
      <Typography component="h1" variant="subtitle1" noWrap sx={{ flex: 1, minWidth: 0 }}>
        {session?.title ?? 'New session'}
      </Typography>
      {session?.archived_at && <Chip size="small" label="Archived" variant="outlined" />}
      {detail && used > 0 && (
        <Tooltip title={`${used.toLocaleString()} of ${limit.toLocaleString()} context tokens (${pct.toFixed(1)}%). ${cache.toFixed(0)}% of all prompt tokens in this session came from cache.`}>
          <Stack direction="row" alignItems="center" spacing={1} sx={{ flexShrink: 0 }}>
            {!isMobile && (
              <Typography variant="caption" color="text.secondary" sx={{ fontVariantNumeric: 'tabular-nums' }}>
                {cache.toFixed(0)}% cached
              </Typography>
            )}
            <Box sx={{ width: { xs: 32, md: 88 }, height: 6, borderRadius: 3, bgcolor: m3Tokens.surfaceContainerHighest, overflow: 'hidden' }}>
              <Box sx={{ width: `${Math.max(pct, 3)}%`, height: '100%', borderRadius: 3, bgcolor: barColor }} />
            </Box>
            <Typography variant="caption" color="text.secondary" sx={{ fontVariantNumeric: 'tabular-nums' }}>
              {compactNumber(used)}{isMobile ? '' : ` / ${compactNumber(limit)}`}
            </Typography>
          </Stack>
        </Tooltip>
      )}
      {isMobile && <IconButton aria-label="Search all sessions" onClick={onSearch}><SearchIcon /></IconButton>}
      {session && (
        <IconButton aria-label="Session actions" edge="end" onClick={(e) => setAnchor(e.currentTarget)}><MoreVertIcon /></IconButton>
      )}
      <SessionMenu anchor={anchor} session={session} actions={actions} onClose={() => setAnchor(null)} />
    </Stack>
  );
}
