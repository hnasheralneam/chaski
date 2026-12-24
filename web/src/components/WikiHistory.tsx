import { useEffect, useState } from 'react';
import { Box, Drawer, IconButton, List, ListItemButton, ListItemText, Stack, Typography } from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import { api } from '../api';
import { m3Tokens, mono } from '../theme/m3';

interface Props {
  slug: string;
  open: boolean;
  onClose: () => void;
  onError: (e: unknown) => void;
}

const lineColor = (l: string) =>
  l.startsWith('@@') ? m3Tokens.outline
    : l.startsWith('+') ? m3Tokens.tertiary
      : l.startsWith('-') ? m3Tokens.error
        : m3Tokens.onSurfaceVariant;

export function WikiHistory({ slug, open, onClose, onError }: Props) {
  const [commits, setCommits] = useState<{ hash: string; date: string; message: string }[]>([]);
  const [selected, setSelected] = useState('');
  const [diff, setDiff] = useState('');

  const show = async (hash: string) => {
    setSelected(hash);
    try {
      const raw = (await api.wikiDiff(hash)).diff || '';
      const start = raw.indexOf('@@');
      setDiff(start >= 0 ? raw.slice(start) : raw);
    } catch (e) {
      onError(e);
    }
  };

  useEffect(() => {
    if (!open || !slug) return;
    setCommits([]);
    setDiff('');
    api.wikiHistory(slug).then((r) => {
      setCommits(r.commits || []);
      if (r.commits?.[0]) show(r.commits[0].hash);
    }).catch(onError);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, slug]);

  return (
    <Drawer anchor="right" open={open} onClose={onClose} slotProps={{ paper: { sx: { width: { xs: '100%', sm: 520 }, bgcolor: m3Tokens.surfaceContainer } } }}>
      <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ px: 2.5, height: 60, flexShrink: 0 }}>
        <Typography variant="subtitle1" noWrap>History of {slug}</Typography>
        <IconButton aria-label="Close history" onClick={onClose}><CloseIcon /></IconButton>
      </Stack>
      <List dense sx={{ maxHeight: 260, overflow: 'auto', px: 1.5, flexShrink: 0 }}>
        {commits.map((c) => (
          <ListItemButton key={c.hash} selected={c.hash === selected} onClick={() => show(c.hash)} sx={{ borderRadius: 3 }}>
            <ListItemText primary={c.message.replace(/^wiki: /, '')} secondary={`${new Date(c.date).toLocaleString()} (${c.hash.slice(0, 8)})`} />
          </ListItemButton>
        ))}
      </List>
      <Box component="pre" sx={{ m: 2, p: 2, borderRadius: 3, flex: 1, overflow: 'auto', bgcolor: m3Tokens.surface, fontFamily: mono, fontSize: 12.5, lineHeight: 1.6, whiteSpace: 'pre-wrap' }}>
        {diff.split('\n').map((l, i) => <Box key={i} component="span" sx={{ display: 'block', minHeight: '1.6em', color: lineColor(l) }}>{l}</Box>)}
      </Box>
    </Drawer>
  );
}
