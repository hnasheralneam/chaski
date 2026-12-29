import { useEffect, useState } from 'react';
import { Box, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, IconButton, Stack, Tooltip, Typography } from '@mui/material';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import { api } from '../api';
import { ago } from '../lib/format';
import { m3Tokens, segmented } from '../theme/m3';
import type { Site, SiteVersion } from '../types';
import { ConfirmDialog } from './ConfirmDialog';
import { Loader } from './Shapes';

interface Props {
  site: Site;
  /** Changes when any site does, so that a publish shows here too. */
  version: number;
  onClose: () => void;
  onUpdated: (s: Site) => void;
  onToast: (msg: string) => void;
  onError: (e: unknown) => void;
}

/** The saved versions of a static site, to look at or go back to. */
export function SiteVersionsDialog({ site, version, onClose, onUpdated, onToast, onError }: Props) {
  const [list, setList] = useState<{ versions: SiteVersion[]; current: number } | null>(null);
  const [failed, setFailed] = useState(false);
  const [chosen, setChosen] = useState<SiteVersion | null>(null);
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const [loads, setLoads] = useState(0);

  useEffect(() => {
    let live = true;
    api.siteVersions(site.id).then(
      (next) => { if (live) { setList(next); setFailed(false); } },
      () => { if (live) setFailed(true); },
    );
    return () => { live = false; };
  }, [site.id, version, loads]);

  const restore = async () => {
    setConfirming(false);
    if (!chosen) return;
    setBusy(true);
    try {
      onUpdated(await api.restoreSiteVersion(site.id, chosen.number));
      onToast(`Went back to version ${chosen.number}`);
    } catch (e) {
      onError(e);
    } finally {
      setBusy(false);
      setLoads((n) => n + 1);
    }
  };

  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle sx={{ overflowWrap: 'anywhere' }}>Versions of {site.title}</DialogTitle>
      <DialogContent>
        {!list && !failed && <Box sx={{ py: 6, display: 'grid', placeItems: 'center' }}><Loader label="Loading versions" /></Box>}
        {failed && (
          <Stack alignItems="center" spacing={2} sx={{ py: 3 }}>
            <Typography color="text.secondary">The versions could not be loaded.</Typography>
            <Button variant="outlined" onClick={() => setLoads((n) => n + 1)}>Retry</Button>
          </Stack>
        )}
        {list && !failed && (
          <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
            {list.versions.length === 0
              ? 'No versions yet. One is saved each time the site is published.'
              : list.current || site.status === 'missing'
                ? 'A version is saved each time the site is published. The newest 50 are kept.'
                : 'The files have changed since the last saved version. Going back saves them first.'}
          </Typography>
        )}
        {list && !failed && list.versions.length > 0 && (
          <Box component="ul" aria-label="Versions" sx={{ ...segmented, listStyle: 'none', p: 0, m: 0, '& > *': { ...segmented['& > *'], bgcolor: m3Tokens.surfaceContainerLow } }}>
            {list.versions.map((v) => (
              <Stack component="li" key={v.number} direction="row" alignItems="center" spacing={1} sx={{ pl: 2, pr: 1, py: 1, minHeight: 64 }}>
                <Box sx={{ flex: 1, minWidth: 0 }}>
                  <Typography variant="body2" fontWeight={550} sx={{ overflowWrap: 'anywhere' }}>{v.note || `Version ${v.number}`}</Typography>
                  <Typography variant="caption" color="text.secondary" component="p" title={new Date(v.created_at).toLocaleString()}>
                    {v.note && `Version ${v.number}, `}{ago(v.created_at)}, {v.file_count} {v.file_count === 1 ? 'file' : 'files'}
                  </Typography>
                </Box>
                <Tooltip title="View in new tab">
                  <IconButton aria-label={`View version ${v.number}`} component="a" href={`/s/${site.id}@${v.number}/`} target="_blank" rel="noopener noreferrer"><OpenInNewIcon fontSize="small" /></IconButton>
                </Tooltip>
                {v.number === list.current
                  ? <Chip size="small" label="Current" />
                  : <Button size="small" disabled={busy} aria-label={`Go back to version ${v.number}`} onClick={() => { setChosen(v); setConfirming(true); }}>Go back</Button>}
              </Stack>
            ))}
          </Box>
        )}
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}><Button onClick={onClose}>Done</Button></DialogActions>
      <ConfirmDialog
        open={confirming} destructive={false} title={`Go back to version ${chosen?.number}?`} confirmLabel="Go back"
        body={`This changes the files in ${site.root_dir}${site.public_url ? ' and the public site' : ''}. The present files are saved as a version first, so you can return to them.`}
        onConfirm={() => void restore()} onClose={() => setConfirming(false)}
      />
    </Dialog>
  );
}
