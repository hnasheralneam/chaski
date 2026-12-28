import { useEffect, useState } from 'react';
import { Box, Button, Chip, IconButton, Stack, Tooltip, Typography } from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import TagIcon from '@mui/icons-material/Tag';
import BookIcon from '@mui/icons-material/MenuBookOutlined';
import { api } from '../api';
import type { TeamStatus } from '../lib/settings';
import { m3Tokens } from '../theme/m3';

export function TeamWelcome({ team, model }: { team?: TeamStatus; model?: string }) {
  const key = 'welcome:' + team?.username;
  const [closed, setClosed] = useState(() => {
    try { return localStorage.getItem(key) === 'done'; } catch { return false; }
  });
  const [channels, setChannels] = useState<{ name: string; href: string }[]>([]);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    if (closed || !team?.chat_url) return;
    let stopped = false;
    let timer: number;
    let tries = 0;
    async function refresh() {
      let done = false;
      try {
        const res = await api.peerServers();
        const managedUrl = res.managed_chat_url || team?.chat_url?.replace(/^http/, 'ws').replace(/\/$/, '');
        const matching = (res.servers || []).filter((s) => s.url === managedUrl);
        const groups = await Promise.all(matching.map(async (server) =>
          (await api.peerChannels(server.id)).channels
            .filter((c) => c.kind === 'channel')
            .map((c) => ({
              name: c.name,
              href: '#/groups/' + server.fingerprint + '/' + encodeURIComponent(c.remote_id),
            }))));
        if (stopped) return;
        const flat = groups.flat();
        setChannels(flat);
        setFailed(flat.length === 0 && ++tries >= 4);
        if (flat.length || tries >= 12) done = true;
      } catch {
        tries += 1;
        if (!stopped) setFailed(true);
        if (tries >= 12) done = true;
      }
      if (!stopped && !done) timer = window.setTimeout(refresh, 5000);
    }
    refresh();
    return () => { stopped = true; clearTimeout(timer); };
  }, [closed, team?.chat_url]);

  if (closed) return null;

  return (
    <Box
      sx={{
        mx: { xs: 1.5, md: 3 },
        mt: 1.5,
        p: 2,
        borderRadius: 4,
        bgcolor: m3Tokens.surfaceContainerLow,
        border: `1px solid ${m3Tokens.outlineVariant}`,
        flexShrink: 0,
      }}
    >
      <Stack direction="row" alignItems="flex-start" justifyContent="space-between" spacing={1}>
        <Box sx={{ minWidth: 0 }}>
          <Typography variant="subtitle1" fontWeight={700}>
            Welcome{team ? ', ' + (team.display_name || team.username) : ''}
          </Typography>
          <Typography variant="body2" color="text.secondary">
            {model ? 'Default model: ' + model : 'Ask your administrator to enable a model for your role.'}
          </Typography>
        </Box>
        <Tooltip title="Dismiss">
          <IconButton size="small" aria-label="Dismiss" onClick={() => { try { localStorage.setItem(key, 'done'); } catch { /* ignore */ } setClosed(true); }}>
            <CloseIcon fontSize="small" />
          </IconButton>
        </Tooltip>
      </Stack>

      {!channels.length && team?.chat_url && (
        <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 1 }}>
          {failed ? 'Team chat is taking longer than expected. Check Groups or contact your administrator.' : 'Syncing team channels…'}
        </Typography>
      )}

      {(channels.length > 0 || (team?.spaces && team.spaces.length > 0)) && (
        <Stack direction="row" spacing={0.75} useFlexGap flexWrap="wrap" sx={{ mt: 1.25 }}>
          {channels.map((c) => (
            <Chip key={c.href} component="a" href={c.href} clickable size="small" icon={<TagIcon sx={{ fontSize: 15 }} />} label={c.name} variant="outlined" />
          ))}
          {team?.spaces?.map((s) => (
            <Chip key={s.slug} component="a" href={'#/wiki/' + s.slug} clickable size="small" icon={<BookIcon sx={{ fontSize: 15 }} />} label={s.name} variant="outlined" />
          ))}
        </Stack>
      )}
    </Box>
  );
}
