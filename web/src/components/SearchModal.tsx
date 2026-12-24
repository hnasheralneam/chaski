import { useEffect, useState } from 'react';
import { Box, Chip, Dialog, InputBase, List, ListItemButton, Stack, Typography } from '@mui/material';
import SearchIcon from '@mui/icons-material/Search';
import { api } from '../api';
import { m3Tokens } from '../theme/m3';
import type { SearchHit } from '../types';

interface Props {
  open: boolean;
  onClose: () => void;
  onSelect: (sessionId: string, seq: number) => void;
}

const KIND_LABEL: Record<string, string> = {
  'user/message': 'You', 'assistant/message': 'Chaski', 'tool/call': 'Tool call', 'tool/result': 'Tool output', 'compaction/summary': 'Summary',
};

/** Renders ts_headline output as text: only its <b> markers become elements, everything else stays escaped. */
function Snippet({ text }: { text: string }) {
  return (
    <>
      {text.split(/<b>(.*?)<\/b>/gs).map((part, i) =>
        i % 2 ? <Box key={i} component="mark" sx={{ bgcolor: 'transparent', color: m3Tokens.primary, fontWeight: 600 }}>{part}</Box> : part)}
    </>
  );
}

export function SearchModal({ open, onClose, onSelect }: Props) {
  const [q, setQ] = useState('');
  const [result, setResult] = useState<{ q: string; hits: SearchHit[]; error?: string } | null>(null);
  const [cursor, setCursor] = useState(0);
  const query = q.trim();

  useEffect(() => {
    if (!open || !query) {
      setResult(null);
      return;
    }
    let stale = false;
    const t = setTimeout(async () => {
      try {
        const r = await api.search(query);
        if (!stale) setResult({ q: query, hits: r.hits || [] });
      } catch (e: any) {
        if (!stale) setResult({ q: query, hits: [], error: e.message });
      }
      if (!stale) setCursor(0);
    }, 180);
    return () => {
      stale = true;
      clearTimeout(t);
    };
  }, [open, query]);

  const hits = result?.hits ?? [];
  const pick = (h?: SearchHit) => {
    if (!h) return;
    onSelect(h.session_id, h.seq);
    onClose();
  };

  return (
    <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth sx={{ '& .MuiDialog-container': { alignItems: 'flex-start' } }}>
      <Stack direction="row" alignItems="center" spacing={1.5} sx={{ px: 2.5, py: 1.75 }}>
        <SearchIcon sx={{ color: 'text.secondary' }} />
        <InputBase
          autoFocus
          fullWidth
          placeholder="Search all sessions"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          inputProps={{ 'aria-label': 'Search all sessions' }}
          onKeyDown={(e) => {
            if (e.key === 'ArrowDown') { e.preventDefault(); setCursor((c) => Math.min(c + 1, hits.length - 1)); }
            if (e.key === 'ArrowUp') { e.preventDefault(); setCursor((c) => Math.max(c - 1, 0)); }
            if (e.key === 'Enter') pick(hits[cursor]);
          }}
          sx={{ fontSize: 16 }}
        />
      </Stack>
      {result && (
        <List sx={{ borderTop: `1px solid ${m3Tokens.outlineVariant}`, maxHeight: '60vh', overflow: 'auto', p: 1 }}>
          {hits.map((h, i) => (
            <ListItemButton
              key={`${h.session_id}-${h.seq}`}
              selected={i === cursor}
              ref={(el: HTMLDivElement | null) => { if (i === cursor) el?.scrollIntoView({ block: 'nearest' }); }}
              onClick={() => pick(h)}
              sx={{ display: 'block', borderRadius: 3, px: 2, '&.Mui-selected, &.Mui-selected:hover': { bgcolor: m3Tokens.surfaceContainerHighest, color: 'text.primary' } }}
            >
              <Stack direction="row" alignItems="center" spacing={1}>
                <Typography variant="body2" fontWeight={600} noWrap>{h.title}</Typography>
                {h.archived && <Chip size="small" label="Archived" variant="outlined" sx={{ height: 20 }} />}
                <Box sx={{ flex: 1 }} />
                <Typography variant="caption" color="text.secondary" sx={{ flexShrink: 0 }}>
                  {KIND_LABEL[h.kind] ?? h.kind}, {new Date(h.created_at).toLocaleDateString(undefined, { month: 'short', day: 'numeric' })}
                </Typography>
              </Stack>
              <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: 'anywhere', display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden' }}>
                <Snippet text={h.snippet} />
              </Typography>
            </ListItemButton>
          ))}
          {hits.length === 0 && (
            <Typography variant="body2" color="text.secondary" sx={{ p: 2 }}>
              {result.error ? `Search failed: ${result.error}` : `Nothing matches “${result.q}”.`}
            </Typography>
          )}
        </List>
      )}
    </Dialog>
  );
}
