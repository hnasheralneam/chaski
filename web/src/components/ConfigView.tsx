import { useCallback, useEffect, useState } from 'react';
import { Box, Button, ButtonBase, Chip, Collapse, InputBase, Stack, Typography } from '@mui/material';
import ChevronIcon from '@mui/icons-material/ChevronRight';
import { api } from '../api';
import { m3Tokens, mono, motion, segmented } from '../theme/m3';
import type { Session, ToolSpec } from '../types';
import { McpServers } from './McpServers';
import { Page } from './Page';

interface Props {
  session: Session | null;
  onReloadTools: (s: Session) => void;
  onError: (e: unknown) => void;
}

const PROMPT_BUDGET = 450;

function ToolRow({ tool }: { tool: ToolSpec }) {
  const [open, setOpen] = useState(false);
  return (
    <Box>
      <ButtonBase onClick={() => setOpen(!open)} aria-expanded={open} sx={{ width: '100%', gap: 1.5, px: 2, py: 1.5, textAlign: 'left', justifyContent: 'flex-start', '&:hover, &.Mui-focusVisible': { bgcolor: m3Tokens.surfaceContainer } }}>
        <Box sx={{ flex: 1, minWidth: 0, display: { md: 'flex' }, gap: 2 }}>
          <Typography sx={{ width: 190, flexShrink: 0, overflowWrap: 'anywhere', fontFamily: mono, fontSize: 13, fontWeight: 600, lineHeight: '20px' }}>{tool.name}</Typography>
          <Typography variant="body2" color="text.secondary">{tool.description}</Typography>
        </Box>
        {tool.handler !== 'builtin' && <Chip size="small" label={tool.handler} color="secondary" variant="outlined" />}
        <ChevronIcon sx={{ fontSize: 18, color: 'text.secondary', transform: open ? 'rotate(90deg)' : 'none', transition: `transform ${motion.fast}` }} />
      </ButtonBase>
      <Collapse in={open} unmountOnExit>
        <Box component="pre" sx={{ m: 0, mx: 2, mb: 2, p: 1.5, borderRadius: 3, bgcolor: m3Tokens.surface, fontFamily: mono, fontSize: 12.5, overflow: 'auto' }}>
          {JSON.stringify({ ...(tool.command && { command: tool.command }), ...(tool.url && { url: tool.url }), parameters: tool.parameters }, null, 2)}
        </Box>
      </Collapse>
    </Box>
  );
}

export function ConfigView({ session, onReloadTools, onError }: Props) {
  const [saved, setSaved] = useState('');
  const [prompt, setPrompt] = useState('');
  const [tools, setTools] = useState<ToolSpec[]>([]);
  const [hash, setHash] = useState('');
  const dirty = prompt !== saved;
  const tokens = Math.round(prompt.length / 4);

  const loadTools = useCallback(async () => {
    const r = await api.getTools();
    setTools(r.tools || []);
    setHash(r.header_hash || '');
  }, []);

  const refreshTools = useCallback(() => { loadTools().catch(onError); }, [loadTools, onError]);

  useEffect(() => {
    api.getPrompt().then((r) => { setSaved(r.content); setPrompt(r.content); }).catch(onError);
    refreshTools();
  }, [refreshTools, onError]);

  const save = async () => {
    try {
      await api.putPrompt(prompt);
      setSaved(prompt);
      await loadTools();
    } catch (e) {
      onError(e);
    }
  };

  const outdated = Boolean(session && hash && session.request_header && session.request_header.header_hash !== hash);

  return (
    <Page title="Prompt and tools">
      {outdated && session && (
        <Stack direction="row" alignItems="center" spacing={2} sx={{ mb: 2, px: 2, py: 1.25, borderRadius: 3, bgcolor: m3Tokens.primaryContainer, color: m3Tokens.onPrimaryContainer }}>
          <Typography variant="body2" sx={{ flex: 1 }}>“{session.title}” still uses an older prompt or tool set.</Typography>
          <Button size="small" color="inherit" onClick={() => onReloadTools(session)}>Reload it</Button>
        </Stack>
      )}

      <Stack direction="row" alignItems="center" spacing={1.5} sx={{ mb: 1, minHeight: 36 }}>
        <Typography variant="subtitle2">System prompt</Typography>
        <Typography variant="caption" sx={{ flex: 1, color: tokens > PROMPT_BUDGET ? 'error.main' : 'text.secondary' }}>
          about {tokens} of {PROMPT_BUDGET} tokens
        </Typography>
        {dirty && <Button size="small" onClick={() => setPrompt(saved)}>Discard</Button>}
        <Button size="small" variant="contained" disabled={!dirty} onClick={save}>Save</Button>
      </Stack>
      <InputBase fullWidth multiline minRows={8} value={prompt} onChange={(e) => setPrompt(e.target.value)} inputProps={{ 'aria-label': 'System prompt' }} sx={{ p: 2.5, borderRadius: 5, bgcolor: m3Tokens.surfaceContainerLow, fontFamily: mono, fontSize: 13, lineHeight: 1.6 }} />
      <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 1 }}>
        New sessions pick this up. Existing sessions keep the version they started with until reloaded.
      </Typography>

      <Stack direction="row" alignItems="baseline" spacing={1.5} sx={{ mt: 4, mb: 1 }}>
        <Typography variant="subtitle2">Tools</Typography>
        <Typography variant="caption" color="text.secondary">{tools.length} available, version {hash.slice(0, 12)}</Typography>
      </Stack>
      <Box sx={segmented}>
        {tools.map((t) => <ToolRow key={t.name} tool={t} />)}
      </Box>
      <McpServers onChanged={refreshTools} onError={onError} />
    </Page>
  );
}
