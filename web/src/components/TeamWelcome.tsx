import { useEffect, useState } from 'react';
import { Button, Stack, Typography } from '@mui/material';
import { api } from '../api';
import type { TeamStatus } from '../lib/settings';

export function TeamWelcome({ team, model }: { team?: TeamStatus; model?: string }) {
  const key = 'welcome:' + team?.username;
  const [closed, setClosed] = useState(() => localStorage.getItem(key) === 'done');
  const [channels, setChannels] = useState<{ name: string; href: string }[]>([]);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (closed || !team?.chat_url) return;
    let stopped = false;
    let timer: number;
    let tries = 0;
    async function refresh() {
      try {
        const { servers } = await api.peerServers();
        const groups = await Promise.all((servers || []).filter(s => s.url === team?.chat_url?.replace(/^http/, 'ws').replace(/\/$/, '')).map(async server =>
          (await api.peerChannels(server.id)).channels.filter(c => c.kind === 'channel').map(c => ({
            name: c.name, href: '#/groups/' + server.fingerprint + '/' + encodeURIComponent(c.remote_id),
          }))));
        if (stopped) return;
        setChannels(groups.flat());
        setFailed(++tries >= 4);
        if (groups.flat().length || tries >= 12) return;
      } catch { if (!stopped) setFailed(true); }
      if (!stopped) timer = window.setTimeout(refresh, 5000);
    }
    refresh();
    return () => { stopped = true; clearTimeout(timer); };
  }, [closed, team?.chat_url]);
  if (closed) return null;
  return <Stack sx={{ p: 2, maxHeight: '30vh', overflow: 'auto', bgcolor: 'action.hover' }}>
    <Typography variant="h6">Welcome{team ? ', ' + (team.display_name || team.username) : ''}</Typography>
    <Typography>{model ? 'Model · ' + model : 'Ask your administrator to enable a model for your role.'}</Typography>
    {!channels.length && <Typography>{failed ? 'Team chat is taking longer than expected. Check Groups or contact your administrator.' : 'Syncing team channels…'}</Typography>}
    <Stack direction="row" useFlexGap flexWrap="wrap">
      {channels.map(c => <Button key={c.href} href={c.href}>Open #{c.name}</Button>)}
      {team?.spaces?.map(s => <Button key={s.slug} href={'#/wiki/' + s.slug}>{s.name}</Button>)}
      <Button onClick={() => { localStorage.setItem(key, 'done'); setClosed(true); }}>Dismiss</Button>
    </Stack>
  </Stack>;
}
