import { useCallback, useEffect, useState, type ReactNode } from 'react';
import { Box, CircularProgress, IconButton, Link, Stack, Tooltip, Typography } from '@mui/material';
import ShuffleIcon from '@mui/icons-material/Shuffle';
import { api } from '../api';
import { setAppearance, useAppearance, type BackdropSource, type Picture } from '../theme/appearance';
import { m3Tokens, motion } from '../theme/m3';
import { pictureColor } from '../theme/palettes';

const KEY = 'chaski-picture';
const today = () => new Date().toDateString();

interface Kept { source: BackdropSource; day: string; picture: Picture }

function kept(): Kept | null {
  try { return JSON.parse(localStorage.getItem(KEY) ?? 'null'); } catch { return null; }
}

const load = (id: string) => new Promise<HTMLImageElement>((resolve, reject) => {
  const img = new Image();
  img.onload = () => resolve(img);
  img.onerror = () => reject(new Error('Could not load the picture'));
  img.src = api.backdropImage(id);
});

/** Fills the start page with a random picture behind its content. */
export function Backdrop({ source, children }: { source: Exclude<BackdropSource, 'off'>; children: ReactNode }) {
  const { daily } = useAppearance();
  const [picture, setPicture] = useState<Picture | null>(null);
  const [state, setState] = useState<'busy' | 'done' | 'failed'>('busy');
  const [turn, setTurn] = useState(0);

  useEffect(() => {
    let live = true;
    setState('busy');
    (async () => {
      const last = kept();
      let next: Picture | null = null;
      let img: HTMLImageElement | null = null;
      if (daily && turn === 0 && last?.source === source && last.day === today()) {
        // The server forgets pictures when it restarts; then a new one takes over.
        img = await load(last.picture.id).catch(() => null);
        if (img) next = last.picture;
      }
      if (!next || !img) {
        if (!live) return;
        next = await api.backdrop(source, last?.picture.id);
        img = await load(next.id);
      }
      if (!live) return;
      setPicture(next);
      setState('done');
      setAppearance({ pictureColor: await pictureColor(img) }, false);
      try { localStorage.setItem(KEY, JSON.stringify({ source, day: today(), picture: next } satisfies Kept)); } catch { /* a new one next time */ }
    })().catch(() => { if (live) setState('failed'); });
    return () => { live = false; };
  }, [source, daily, turn]);

  const shuffle = useCallback(() => setTurn((t) => t + 1), []);
  const caption = state === 'failed' ? 'Could not load a picture' : picture?.title;

  return (
    <Box sx={{ position: 'relative', flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column', isolation: 'isolate', overflow: 'hidden', mx: { xs: 1, md: 1.5 }, mb: { xs: 1, md: 1.5 }, borderRadius: '24px', bgcolor: m3Tokens.surfaceContainerLow, ...(picture && { color: '#fff' }) }}>
      {picture && (
        <Box key={picture.id} component="img" alt="" src={api.backdropImage(picture.id)} sx={{ position: 'absolute', inset: 0, zIndex: -2, width: '100%', height: '100%', objectFit: 'cover', animation: `reveal ${motion.spatial}`, '@keyframes reveal': { from: { opacity: 0, transform: 'scale(1.04)' } } }} />
      )}
      {/* Darkens the middle enough for white text, even over snow. */}
      {picture && <Box aria-hidden sx={{ position: 'absolute', inset: 0, zIndex: -1, background: 'radial-gradient(ellipse at 50% 42%, rgba(0,0,0,.5) 0%, rgba(0,0,0,.46) 45%, rgba(0,0,0,.12) 100%)' }} />}
      <Box sx={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>{children}</Box>
      <Stack direction="row" alignItems="center" spacing={0.5} sx={{ flexShrink: 0, alignSelf: 'flex-end', mr: 1.5, mb: 1.25, mt: 0.5, maxWidth: 'calc(100% - 24px)', minHeight: 36, pl: caption ? 2 : 0.5, pr: 0.5, borderRadius: '18px', bgcolor: m3Tokens.surfaceContainerHigh, color: m3Tokens.onSurfaceVariant }}>
        {caption && (
          <Typography variant="caption" noWrap role={state === 'failed' ? 'status' : undefined} title={picture && state !== 'failed' ? `${picture.title}\n${picture.credit}` : undefined} sx={{ minWidth: 0 }}>
            {picture?.link && state !== 'failed' ? <Link href={picture.link} target="_blank" rel="noreferrer" color="inherit" underline="hover">{caption}</Link> : caption}
            {picture && state !== 'failed' && ` · ${picture.credit}`}
          </Typography>
        )}
        <Tooltip title={state === 'failed' ? 'Try again' : 'Another picture'}>
          <IconButton size="small" aria-busy={state === 'busy'} onClick={shuffle}>
            {state === 'busy' ? <CircularProgress size={18} color="inherit" aria-label="Loading a picture" /> : <ShuffleIcon sx={{ fontSize: 18 }} />}
          </IconButton>
        </Tooltip>
      </Stack>
    </Box>
  );
}
