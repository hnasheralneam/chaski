import { useCallback, useEffect, useState } from 'react';
import {
  Alert, Box, Button, Card, CardActions, CardContent, Chip, Grid,
  IconButton, Stack, Tooltip, Typography,
} from '@mui/material';
import ChatIcon from '@mui/icons-material/ChatBubbleOutline';
import ContentCopyIcon from '@mui/icons-material/ContentCopyOutlined';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import RefreshIcon from '@mui/icons-material/Refresh';
import ShareIcon from '@mui/icons-material/ShareOutlined';
import WebAssetIcon from '@mui/icons-material/WebAssetOutlined';
import { api } from '../api';
import { copyText } from '../lib/clipboard';
import { m3Tokens } from '../theme/m3';
import type { Site } from '../types';
import { Loader } from './Shapes';
import { ShareSiteDialog } from './SitePanel';

interface Props {
  onOpenChat: (sessionId: string, siteId: string) => void;
  onToast: (msg: string) => void;
  onError: (e: unknown) => void;
}

export function SitesView({ onOpenChat, onToast, onError }: Props) {
  const [sites, setSites] = useState<Site[]>([]);
  const [cloudEnabled, setCloudEnabled] = useState(false);
  const [loading, setLoading] = useState(true);
  const [sharing, setSharing] = useState<Site | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api.sites();
      setSites(res.sites ?? []);
      setCloudEnabled(res.cloud_sharing_enabled);
    } catch (e) {
      onError(e);
    } finally {
      setLoading(false);
    }
  }, [onError]);

  useEffect(() => { void load(); }, [load]);

  const remove = async (site: Site) => {
    try {
      await api.deleteSite(site.id);
      setSites((prev) => prev.filter((s) => s.id !== site.id));
      onToast(`Removed ${site.title}`);
    } catch (e) {
      onError(e);
    }
  };

  return (
    <Stack sx={{ flex: 1, minHeight: 0, overflow: 'auto', p: { xs: 2, md: 3 } }} spacing={2.5}>
      <Stack direction="row" alignItems="center" spacing={1.5}>
        <WebAssetIcon color="primary" />
        <Box sx={{ flex: 1 }}>
          <Typography variant="h5" fontWeight={700}>Sites</Typography>
          <Typography variant="body2" color="text.secondary">
            Web apps and interactive artifacts built in this workspace.
          </Typography>
        </Box>
        <Tooltip title="Refresh">
          <IconButton onClick={() => void load()}><RefreshIcon /></IconButton>
        </Tooltip>
      </Stack>

      {!cloudEnabled && !loading && (
        <Alert severity="info">
          Local preview works everywhere. Public hosting on <strong>sites.mychaski.dev</strong> is enabled on the <strong>Hosted</strong> plan in Chaski Cloud.
        </Alert>
      )}

      {loading ? (
        <Box sx={{ py: 8, display: 'grid', placeItems: 'center' }}><Loader label="Loading sites" /></Box>
      ) : sites.length === 0 ? (
        <Box sx={{ py: 8, textAlign: 'center', border: `1px dashed ${m3Tokens.outlineVariant}`, borderRadius: 4 }}>
          <Typography variant="subtitle1" fontWeight={600}>No sites yet</Typography>
          <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5 }}>
            Ask Chaski in a chat to build a web app and publish it with <code>site_publish</code>.
          </Typography>
        </Box>
      ) : (
        <Grid container spacing={2}>
          {sites.map((site) => (
            <Grid key={site.id} size={{ xs: 12, sm: 6, lg: 4 }}>
              <Card variant="outlined" sx={{ height: '100%', display: 'flex', flexDirection: 'column', borderRadius: 3 }}>
                <CardContent sx={{ flex: 1 }}>
                  <Stack direction="row" alignItems="center" spacing={1} sx={{ mb: 1 }}>
                    <Typography variant="subtitle1" fontWeight={700} sx={{ flex: 1 }} noWrap>{site.title}</Typography>
                    <Chip
                      size="small"
                      color={site.status === 'ready' || site.status === 'running' ? 'success' : 'warning'}
                      variant="outlined"
                      label={site.kind === 'server' ? `:${site.port}` : 'static'}
                    />
                    <Chip size="small" label={site.visibility === 'public' ? 'Public' : 'Private'} />
                  </Stack>
                  <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
                    {site.description || `/${site.id}/`}
                  </Typography>
                  {site.public_url && (
                    <Stack direction="row" alignItems="center" spacing={0.5}>
                      <Typography variant="caption" color="primary" noWrap sx={{ flex: 1 }}>{site.public_url}</Typography>
                      <Tooltip title="Copy public link">
                        <IconButton size="small" onClick={() => void copyText(site.public_url!).then((ok) => ok && onToast('Copied link'))}>
                          <ContentCopyIcon sx={{ fontSize: 16 }} />
                        </IconButton>
                      </Tooltip>
                    </Stack>
                  )}
                </CardContent>
                <CardActions sx={{ px: 2, pb: 1.5, pt: 0, justifyContent: 'space-between' }}>
                  <Stack direction="row" spacing={0.5}>
                    {site.session_id && (
                      <Button size="small" startIcon={<ChatIcon />} onClick={() => onOpenChat(site.session_id!, site.id)}>
                        Chat
                      </Button>
                    )}
                    <Button size="small" startIcon={<OpenInNewIcon />} onClick={() => window.open(site.public_url || site.preview_url, '_blank', 'noopener,noreferrer')}>
                      Open
                    </Button>
                  </Stack>
                  <Stack direction="row">
                    <Tooltip title="Share">
                      <IconButton size="small" onClick={() => setSharing(site)}><ShareIcon fontSize="small" /></IconButton>
                    </Tooltip>
                    <Tooltip title="Delete registration">
                      <IconButton size="small" onClick={() => void remove(site)}><DeleteIcon fontSize="small" /></IconButton>
                    </Tooltip>
                  </Stack>
                </CardActions>
              </Card>
            </Grid>
          ))}
        </Grid>
      )}

      {sharing && (
        <ShareSiteDialog
          open={Boolean(sharing)}
          site={sharing}
          onClose={() => setSharing(null)}
          onUpdated={(next) => {
            setSharing(next);
            setSites((prev) => prev.map((s) => (s.id === next.id ? next : s)));
          }}
          onToast={onToast}
          onError={onError}
        />
      )}
    </Stack>
  );
}
