import { useEffect, useRef, useState } from 'react';
import { Box, Button, Drawer, IconButton, List, ListItemButton, ListItemText, Stack, Typography } from '@mui/material';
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
  const [showTech, setShowTech] = useState(false);
  const historyReqRef = useRef(0);
  const diffReqRef = useRef(0);

  const show = async (hash: string) => {
    const req = ++diffReqRef.current;
    setSelected(hash);
    try {
      const raw = (await api.wikiDiff(hash)).diff || '';
      if (req !== diffReqRef.current) return;
      const start = raw.indexOf('@@');
      setDiff(start >= 0 ? raw.slice(start) : raw);
    } catch (e) {
      if (req !== diffReqRef.current) return;
      onError(e);
    }
  };

  useEffect(() => {
    if (!open || !slug) return;
    const req = ++historyReqRef.current;
    diffReqRef.current++;
    setCommits([]);
    setSelected('');
    setDiff('');
    api.wikiHistory(slug).then((r) => {
      if (req !== historyReqRef.current) return;
      setCommits(r.commits || []);
      if (r.commits?.[0]) void show(r.commits[0].hash);
    }).catch((e) => {
      if (req !== historyReqRef.current) return;
      onError(e);
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, slug]);

  return (
    <Drawer anchor="right" open={open} onClose={onClose} slotProps={{ paper: { 'aria-label': `History of ${slug}`, sx: { width: { xs: '100%', sm: 520 } } } }}>
      <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ px: 2.5, height: 76, flexShrink: 0 }}>
        <Typography variant="h5" noWrap>History of {slug}</Typography>
        <IconButton aria-label="Close history" onClick={onClose}><CloseIcon /></IconButton>
      </Stack>
      <List dense sx={{ maxHeight: 260, overflow: 'auto', px: 1.5, flexShrink: 0 }}>
        {commits.map((c) => (
          <ListItemButton key={c.hash} selected={c.hash === selected} onClick={() => show(c.hash)} sx={{ borderRadius: 4 }}>
            <ListItemText primary={c.message.replace(/^wiki: /, '')} secondary={showTech ? `${new Date(c.date).toLocaleString()} (${c.hash.slice(0, 8)})` : new Date(c.date).toLocaleString()} />
          </ListItemButton>
        ))}
      </List>
      <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ px: 2, pt: 1 }}>
        <Typography variant="caption" color="text.secondary">Changes</Typography>
        <Button size="small" onClick={() => setShowTech((v) => !v)} sx={{ textTransform: 'none', minWidth: 0 }}>
          {showTech ? 'Hide technical details' : 'Show technical details'}
        </Button>
      </Stack>
      <Box component="pre" sx={{ m: 2, mt: 0.5, p: 2, borderRadius: 4, flex: 1, overflow: 'auto', bgcolor: m3Tokens.surface, fontFamily: mono, fontSize: 12.5, lineHeight: 1.6, whiteSpace: 'pre-wrap' }}>
        {diff
          .split('\n')
          .filter((l) => showTech || !l.startsWith('@@'))
          .map((l, i) => <Box key={i} component="span" sx={{ display: 'block', minHeight: '1.6em', color: lineColor(l) }}>{l}</Box>)}
      </Box>
    </Drawer>
  );
}
