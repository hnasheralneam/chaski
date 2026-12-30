import { Fragment, useEffect, useId, useState, type ReactNode } from 'react';
import { Box, Chip, Dialog, IconButton, InputBase, List, ListItemButton, ListSubheader, Stack, Typography } from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import SearchIcon from '@mui/icons-material/Search';
import ChatIcon from '@mui/icons-material/ChatBubbleOutline';
import { api } from '../api';
import { m3Tokens, rounded } from '../theme/m3';
import type { SearchHit, Session } from '../types';

export interface Command {
  id: string;
  group: string;
  label: string;
  /** Other words that find this command. */
  keywords?: string;
  /** Hide when the search box is empty so secondary items only appear while searching. */
  searchOnly?: boolean;
  Icon: typeof SearchIcon;
  run: () => void;
}

interface Props {
  open: boolean;
  commands: Command[];
  sessions: Session[];
  /** The session on screen, left out of the recent ones. */
  currentId: string | null;
  onClose: () => void;
  onSelect: (sessionId: string, seq?: number) => void;
}

interface Item {
  id: string;
  group: string;
  content: ReactNode;
  run: () => void;
}

const RECENT = 5;

const KIND_LABEL: Record<string, string> = {
  'user/message': 'You', 'assistant/message': 'Chaski', 'tool/call': 'Tool call', 'tool/result': 'Tool output', 'compaction/summary': 'Summary',
};

function cleanSnippet(part: string): string {
  return part
    .replace(/\|?[\s:]*-{3,}[\s:]*(\|[\s:]*-{3,}[\s:]*)*\|?/g, ' ')
    .replace(/\s*\|\s*/g, ' · ')
    .replace(/\*\*|__|~~|`/g, '')
    .replace(/(^|\s)#{1,6}\s+/g, '$1')
    .replace(/(?:\s*·\s*){2,}/g, ' · ')
    .replace(/^\s*·\s*|\s*·\s*$/g, '')
    .trim();
}

/** Renders ts_headline output as text: only its <b> markers become elements, everything else stays escaped. */
function Snippet({ text }: { text: string }) {
  return (
    <>
      {text.split(/<b>(.*?)<\/b>/gs).map((part, i) =>
        i % 2 ? <Box key={i} component="mark" sx={{ color: m3Tokens.onAccent, bgcolor: m3Tokens.accent, borderRadius: 1, px: 0.25 }}>{cleanSnippet(part)}</Box> : cleanSnippet(part))}
    </>
  );
}

function Row({ Icon, label }: { Icon: typeof SearchIcon; label: string }) {
  return (
    <Stack direction="row" alignItems="center" spacing={1.75}>
      <Icon sx={{ fontSize: 20, color: 'text.secondary' }} />
      <Typography variant="body2" fontWeight={500} noWrap>{label}</Typography>
    </Stack>
  );
}

function Hit({ hit }: { hit: SearchHit }) {
  return (
    <>
      <Stack direction="row" alignItems="center" spacing={1}>
        <Typography variant="body2" fontWeight={600} noWrap>{hit.title}</Typography>
        {hit.archived && <Chip size="small" label="Archived" variant="outlined" sx={{ height: 20 }} />}
        <Box sx={{ flex: 1 }} />
        <Typography variant="caption" color="text.secondary" sx={{ flexShrink: 0 }}>
          {KIND_LABEL[hit.kind] ?? hit.kind}, {new Date(hit.created_at).toLocaleDateString(undefined, { month: 'short', day: 'numeric' })}
        </Typography>
      </Stack>
      <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: 'anywhere', display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden' }}>
        <Snippet text={hit.snippet} />
      </Typography>
    </>
  );
}

/** Whether every typed word starts a word of the text. */
function matches(text: string, query: string) {
  const words = text.toLowerCase().split(/[^\p{L}\p{N}]+/u);
  return query.toLowerCase().split(/[^\p{L}\p{N}]+/u).filter(Boolean).every((q) => words.some((w) => w.startsWith(q)));
}

/** The dialog's content. It unmounts on close, so the palette always opens empty. */
function Palette({ commands, sessions, currentId, onClose, onSelect }: Omit<Props, 'open'>) {
  const listId = useId();
  const [q, setQ] = useState('');
  const [result, setResult] = useState<{ q: string; hits: SearchHit[]; error?: string } | null>(null);
  const [cursor, setCursor] = useState(0);
  const query = q.trim();

  useEffect(() => {
    if (!query) {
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
    }, 180);
    return () => {
      stale = true;
      clearTimeout(t);
    };
  }, [query]);

  const matchedCommands = commands.filter((c) => (query ? matches(`${c.label} ${c.keywords ?? ''}`, query) : !c.searchOnly));
  const commandItems: Item[] = matchedCommands
    .filter((c) => !c.searchOnly)
    .map((c) => ({ id: c.id, group: query ? 'Commands' : c.group, content: <Row Icon={c.Icon} label={c.label} />, run: c.run }));
  const settingItems: Item[] = query
    ? matchedCommands
      .filter((c) => c.searchOnly)
      .map((c) => ({ id: c.id, group: c.group, content: <Row Icon={c.Icon} label={c.label} />, run: c.run }))
    : [];
  const sessionItems: Item[] = sessions
    .filter((s) => (query ? matches(s.title, query) : s.id !== currentId))
    .slice(0, RECENT)
    .map((s) => ({ id: `session-${s.id}`, group: query ? 'Sessions' : 'Recent sessions', content: <Row Icon={ChatIcon} label={s.title} />, run: () => onSelect(s.id) }));
  // Message results arrive last and stay below the rest, so the highlighted row never moves under the user.
  const fresh = result?.q === query ? result : null;
  const hitItems: Item[] = (fresh?.hits ?? [])
    .filter((h) => h.kind !== 'tool/call')
    .map((h) => ({ id: `hit-${h.session_id}-${h.seq}`, group: 'Messages', content: <Hit hit={h} />, run: () => onSelect(h.session_id, h.seq) }));
  const items = query ? [...commandItems, ...settingItems, ...sessionItems, ...hitItems] : [...sessionItems, ...commandItems];
  const active = Math.min(cursor, items.length - 1);

  const pick = (item?: Item) => {
    if (!item) return;
    onClose();
    item.run();
  };

  return (
    <>
      <Stack direction="row" alignItems="center" spacing={1.5} sx={{ pl: { xs: 2, md: 3 }, pr: { xs: 1, md: 1.5 }, py: 1.5, flexShrink: 0 }}>
        <SearchIcon sx={{ color: 'text.secondary' }} />
        <InputBase
          autoFocus
          fullWidth
          placeholder="Search or run a command"
          value={q}
          onChange={(e) => { setQ(e.target.value); setCursor(0); }}
          inputProps={{
            role: 'combobox', 'aria-label': 'Search or run a command', 'aria-expanded': true, 'aria-controls': listId, 'aria-autocomplete': 'list',
            'aria-activedescendant': items[active] ? `${listId}-${active}` : undefined, autoComplete: 'off', enterKeyHint: 'go',
          }}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing) return;
            if (e.key === 'ArrowDown') { e.preventDefault(); setCursor(Math.max(0, Math.min(active + 1, items.length - 1))); }
            if (e.key === 'ArrowUp') { e.preventDefault(); setCursor(Math.max(active - 1, 0)); }
            if (e.key === 'Enter') { e.preventDefault(); pick(items[active]); }
          }}
          sx={{ fontSize: { xs: 16, md: 18 } }}
        />
        <IconButton aria-label="Close" onClick={onClose}><CloseIcon /></IconButton>
      </Stack>
      <List id={listId} role="listbox" aria-label="Results" component="div" sx={{ overflow: 'auto', px: 1.5, pt: 0, pb: 1.5 }}>
        {items.map((item, i) => (
          <Fragment key={item.id}>
            {item.group !== items[i - 1]?.group && (
              <ListSubheader component="div" role="presentation" disableSticky sx={{ bgcolor: 'transparent', color: 'text.secondary', lineHeight: '32px', px: 2, fontSize: 13, fontWeight: 600, ...rounded }}>{item.group}</ListSubheader>
            )}
            <ListItemButton
              id={`${listId}-${i}`}
              role="option"
              aria-selected={i === active}
              tabIndex={-1}
              selected={i === active}
              ref={(el: HTMLDivElement | null) => { if (i === active) el?.scrollIntoView({ block: 'nearest' }); }}
              onClick={() => pick(item)}
              sx={{ display: 'block', borderRadius: 4, px: 2, py: 1.25, '&.Mui-selected, &.Mui-selected:hover': { bgcolor: m3Tokens.surfaceContainerHighest, color: 'text.primary' } }}
            >
              {item.content}
            </ListItemButton>
          </Fragment>
        ))}
        {fresh?.error
          ? <Typography role="status" variant="body2" color="text.secondary" sx={{ p: 2 }}>Message search failed: {fresh.error}</Typography>
          : fresh && items.length === 0 && <Typography role="status" variant="body2" color="text.secondary" sx={{ p: 2 }}>Nothing matches “{query}”.</Typography>}
      </List>
    </>
  );
}

export function CommandPalette({ open, ...props }: Props) {
  return (
    <Dialog
      open={open}
      onClose={props.onClose}
      maxWidth="sm"
      fullWidth
      aria-label="Command palette"
      sx={{ '& .MuiDialog-container': { alignItems: 'flex-start' }, '& .MuiDialog-paper': { maxHeight: { xs: 'calc(100dvh - 32px)', md: '70vh' }, m: { xs: 2, md: 4 }, width: { xs: 'calc(100% - 32px)', md: 'calc(100% - 64px)' } } }}
    >
      <Palette {...props} />
    </Dialog>
  );
}
