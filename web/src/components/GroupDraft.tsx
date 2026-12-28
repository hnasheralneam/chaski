import { useMemo, useState } from 'react';
import { Alert, Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, MenuItem, Stack, TextField, Typography } from '@mui/material';
import ArrowBackIcon from '@mui/icons-material/ArrowBack';
import SendIcon from '@mui/icons-material/Send';
import BookIcon from '@mui/icons-material/MenuBookOutlined';
import EditNoteIcon from '@mui/icons-material/EditNoteOutlined';
import { api } from '../api';
import type { SessionEvent, SharedSpace } from '../types';
import { m3Tokens } from '../theme/m3';

export function GroupDraft({ events, managed, ask }: {
  events: SessionEvent[];
  managed: boolean;
  ask: () => void;
}) {
  const first = useMemo(() => events.find((e) => e.kind === 'user/message')?.payload.content, [events]);
  const match = useMemo(() => (typeof first === 'string' ? /^(#\/groups\/([\w-]+)\/([\w%.-]+)\/\d+)\n\nFrom ([^\n]+)/.exec(first) : null), [first]);
  const answer = useMemo(() => {
    for (let i = events.length - 1; i >= 0; i--) {
      const e = events[i];
      if (e.kind === 'assistant/message' && e.payload.content && !e.payload.tool_calls?.length) return e;
    }
    return undefined;
  }, [events]);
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
  const [, source, fingerprint, remote, label] = match;
  const pages = spaces.find((s) => s.slug === space)?.pages ?? [];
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
      const server = (await api.peerServers()).servers.find((s) => s.fingerprint === fingerprint);
      const target = server && (await api.peerChannels(server.id)).channels.find((c) => encodeURIComponent(c.remote_id) === remote);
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

  return (
    <Box
      sx={{
        px: { xs: 1.5, md: 3 },
        py: 1,
        bgcolor: m3Tokens.surfaceContainerLow,
        borderBottom: `1px solid ${m3Tokens.outlineVariant}`,
        flexShrink: 0,
      }}
    >
      <Stack direction="row" alignItems="center" spacing={1} useFlexGap flexWrap="wrap">
        <Button size="small" variant="text" startIcon={<ArrowBackIcon sx={{ fontSize: 16 }} />} href={source}>
          {label}
        </Button>
        <Button size="small" variant="outlined" startIcon={<SendIcon sx={{ fontSize: 15 }} />} disabled={busy || !answer} onClick={() => open(false)}>
          Share reply
        </Button>
        {managed && (
          <>
            <Button size="small" variant="text" startIcon={<EditNoteIcon sx={{ fontSize: 16 }} />} disabled={busy} onClick={ask}>
              Draft decision
            </Button>
            <Button size="small" variant="outlined" startIcon={<BookIcon sx={{ fontSize: 15 }} />} disabled={busy || !answer} onClick={() => open(true)}>
              Save to team wiki
            </Button>
          </>
        )}
      </Stack>
      {notice && <Alert severity="success" onClose={() => setNotice('')} sx={{ mt: 1, py: 0.25 }}>{notice}</Alert>}
      {!mode && error && <Alert severity="error" onClose={() => setError('')} sx={{ mt: 1, py: 0.25 }}>{error}</Alert>}

      <Dialog fullWidth maxWidth="sm" open={!!mode} onClose={() => !busy && setMode(undefined)}>
        <DialogTitle>{mode === 'wiki' ? 'Save to team wiki' : 'Post as you · ' + destination}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ pt: 1 }}>
            {mode === 'wiki' && (
              <>
                <TextField
                  select
                  label="Shared space"
                  disabled={busy}
                  value={space}
                  onChange={(e) => { setSpace(e.target.value); resetPage(''); }}
                >
                  {spaces.map((s) => <MenuItem key={s.slug} value={s.slug}>{s.name}</MenuItem>)}
                </TextField>
                <TextField
                  label="Page slug"
                  helperText={pages.length ? 'Existing pages: ' + pages.join(', ') : 'Use lowercase letters, numbers, dashes or underscores.'}
                  disabled={busy}
                  value={page}
                  onChange={(e) => resetPage(e.target.value)}
                />
                {pages.includes(page) && !version && (
                  <Button
                    variant="outlined"
                    size="small"
                    disabled={busy}
                    onClick={() => run(async () => {
                      const current = await api.wikiRead(slug);
                      if (!current.version) throw new Error('Missing shared page version');
                      setVersion(current.version);
                      setOriginal(current.content);
                      setDraft(current.content + '\n\n' + draft);
                    })}
                  >
                    Review addition to {slug}
                  </Button>
                )}
              </>
            )}
            <TextField multiline minRows={4} maxRows={12} disabled={busy} label="Draft" value={draft} onChange={(e) => setDraft(e.target.value)} />
            {mode === 'wiki' && (
              <Box sx={{ p: 1.5, borderRadius: 2, bgcolor: m3Tokens.surfaceContainerLow, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', fontSize: 13 }}>
                <Typography variant="caption" fontWeight={700} color="text.secondary" sx={{ display: 'block', mb: 0.5 }}>Preview · {slug}</Typography>
                {version > 0 && original !== content && !content.startsWith(original) && (
                  <Typography variant="body2" color="error.main" component="del">{original}</Typography>
                )}
                {version > 0 && content.startsWith(original) && <Typography variant="body2">{original}</Typography>}
                <Typography variant="body2" color="success.main" component="ins">
                  {version && content.startsWith(original) ? content.slice(original.length) : content}
                </Typography>
              </Box>
            )}
            {error && <Alert severity="error">{error}</Alert>}
          </Stack>
        </DialogContent>
        <DialogActions sx={{ px: 3, pb: 2 }}>
          <Button disabled={busy} onClick={() => setMode(undefined)}>Cancel</Button>
          <Button
            variant="contained"
            disabled={busy || !draft.trim() || (mode === 'wiki' && (!/^[a-z0-9][a-z0-9_-]{0,99}$/.test(page) || (pages.includes(page) && !version)))}
            onClick={save}
          >
            {mode === 'wiki' ? 'Publish to ' + slug : 'Send as you'}
          </Button>
        </DialogActions>
      </Dialog>
    </Box>
  );
}
