import { useState } from 'react';
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, MenuItem, Stack, TextField, Typography } from '@mui/material';
import { api } from '../api';
import type { SessionEvent, SharedSpace } from '../types';

export function GroupDraft({ events, managed, ask }: {
  events: SessionEvent[];
  managed: boolean;
  ask: () => void;
}) {
  const first = events.find(e => e.kind === 'user/message')?.payload.content;
  const match = typeof first === 'string' && /^(#\/groups\/([\w-]+)\/([\w%.-]+)\/\d+)\n\nFrom ([^\n]+)/.exec(first);
  const answer = events.slice().reverse().find(e => e.kind === 'assistant/message' && e.payload.content && !e.payload.tool_calls?.length);
  const [mode, setMode] = useState<'reply' | 'wiki'>();
  const [draft, setDraft] = useState('');
  const [channel, setChannel] = useState('');
  const [destination, setDestination] = useState('');
  const [spaces, setSpaces] = useState<SharedSpace[]>([]);
  const [space, setSpace] = useState('');
  const [page, setPage] = useState('');
  const [original, setOriginal] = useState('');
  const [version, setVersion] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  if (!match) return null;
  const [ , source, fingerprint, remote, label] = match;
  const pages = spaces.find(s => s.slug === space)?.pages ?? [];
  const slug = space + '/' + page;
  const run = async (action: () => Promise<void>) => {
    setBusy(true);
    setError('');
    setNotice('');
    try { await action(); }
    catch (e) { setError(e instanceof Error ? e.message : 'Could not complete action'); }
    finally { setBusy(false); }
  };
  const open = (wiki: boolean) => run(async () => {
    setDraft(answer?.payload.content || '');
    if (wiki) {
      const list = await api.wikiList();
      if (!list.shared?.length) throw new Error(list.shared_error || 'Ask your administrator for access to a shared space.');
      setSpaces(list.shared);
      setSpace(list.shared[0].slug);
      setPage('');
      setOriginal('');
      setVersion(0);
      setMode('wiki');
    } else {
      const server = (await api.peerServers()).servers.find(s => s.fingerprint === fingerprint);
      const target = server && (await api.peerChannels(server.id)).channels.find(c => encodeURIComponent(c.remote_id) === remote);
      if (!target) throw new Error('Source channel unavailable');
      setChannel(target.id);
      const name = target.kind === 'dm' ? '@' + (target.peer_name || target.name) : '#' + target.name;
      setDestination(server.name + ' · ' + name);
      setMode('reply');
    }
  });
  const content = draft.trim() + '\n\n[Source conversation](' + source + ')';
  const save = () => run(async () => {
    if (mode === 'reply') {
      await api.peerSendMessage(channel, draft.trim(), 'human');
      setNotice('Sent as you to ' + destination);
    } else {
      await api.wikiWrite(slug, content, version);
      setNotice('Saved to ' + slug);
    }
    setMode(undefined);
  });
  const resetPage = (name: string) => {
    if (version && draft.startsWith(original + '\n\n')) setDraft(draft.slice(original.length + 2));
    setPage(name);
    setOriginal('');
    setVersion(0);
  };
  return <Stack sx={{ px: 2, maxHeight: '32vh', overflow: 'auto' }}>
    <Stack direction="row" useFlexGap flexWrap="wrap">
      <Button href={source}>View {label}</Button>
      <Button disabled={busy || !answer} onClick={() => open(false)}>Share draft back to {label}</Button>
      {managed && <>
        <Button disabled={busy} onClick={ask}>Draft decision</Button>
        <Button disabled={busy || !answer} onClick={() => open(true)}>Save to team wiki</Button>
      </>}
    </Stack>
    {notice && <Typography role="status">{notice}</Typography>}
    {!mode && error && <Alert severity="error">{error}</Alert>}
    <Dialog fullWidth open={!!mode} onClose={() => !busy && setMode(undefined)}>
      <DialogTitle>{mode === 'wiki' ? 'Save to team wiki' : 'Post as you · ' + destination}</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          {mode === 'wiki' && <>
            <TextField select label="Shared space" disabled={busy} value={space}
              onChange={e => { setSpace(e.target.value); resetPage(''); }}>
              {spaces.map(s => <MenuItem key={s.slug} value={s.slug}>{s.name}</MenuItem>)}
            </TextField>
            <TextField label="Page slug" helperText={pages.length ? "Existing pages: " + pages.join(", ") : "Use lowercase letters, numbers, dashes or underscores."} disabled={busy} value={page} onChange={e => resetPage(e.target.value)} />
            {pages.includes(page) && !version && <Button disabled={busy} onClick={() => run(async () => {
              const current = await api.wikiRead(slug);
              if (!current.version) throw new Error('Missing shared page version');
              setVersion(current.version);
              setOriginal(current.content);
              setDraft(current.content + '\n\n' + draft);
            })}>Review addition to {slug}</Button>}
          </>}
          <TextField multiline minRows={4} disabled={busy} label="Draft" value={draft} onChange={e => setDraft(e.target.value)} />
          {mode === 'wiki' && <Stack sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>
            <Typography>Preview · {slug}</Typography>
            {version > 0 && original !== content && !content.startsWith(original) &&
              <Typography color="error.main" component="del">{original}</Typography>}
            {version > 0 && content.startsWith(original) && <Typography>{original}</Typography>}
            <Typography color="success.main" component="ins">{version && content.startsWith(original) ? content.slice(original.length) : content}</Typography>
          </Stack>}
          {error && <Alert severity="error">{error}</Alert>}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button disabled={busy} onClick={() => setMode(undefined)}>Cancel</Button>
        <Button disabled={busy || !draft.trim() || (mode === 'wiki' && (!/^[a-z0-9][a-z0-9_-]{0,99}$/.test(page) || (pages.includes(page) && !version)))}
          onClick={save}>{mode === 'wiki' ? 'Publish to ' + slug : 'Send as you'}</Button>
      </DialogActions>
    </Dialog>
  </Stack>;
}
