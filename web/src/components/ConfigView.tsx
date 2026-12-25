import { useCallback, useEffect, useState } from 'react';
import { Box, Button, ButtonBase, Chip, Collapse, InputBase, Stack, Typography } from '@mui/material';
import ChevronIcon from '@mui/icons-material/ChevronRight';
import { api } from '../api';
import { m3Tokens, mono, motion, segmented } from '../theme/m3';
import type { PluginSummary, ToolSpec } from '../types';
import { McpServers } from './McpServers';
import { PluginsSection } from './PluginsSection';
import { SectionedPage, sectionProps } from './SectionedPage';

interface Props {
  plugins: PluginSummary[];
  onPluginsChange: (plugins: PluginSummary[]) => void;
  onOpenPlugin: (id: string) => void;
  onError: (e: unknown) => void;
}

/** In the order they appear on the page. */
const SECTIONS = ['System prompt', 'Tools', 'Plugins', 'MCP servers'];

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

export function ConfigView({ plugins, onPluginsChange, onOpenPlugin, onError }: Props) {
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

  return (
    <SectionedPage title="Prompt and tools" sections={SECTIONS}>
      <Box {...sectionProps('System prompt')}>
        <Stack direction="row" alignItems="center" spacing={1.5} sx={{ mb: 1, minHeight: 36 }}>
          <Typography component="h2" variant="subtitle2">System prompt</Typography>
          <Typography variant="caption" sx={{ flex: 1, color: tokens > PROMPT_BUDGET ? 'error.main' : 'text.secondary' }}>
            about {tokens} of {PROMPT_BUDGET} tokens
          </Typography>
          {dirty && <Button size="small" onClick={() => setPrompt(saved)}>Discard</Button>}
          <Button size="small" variant="contained" disabled={!dirty} onClick={save}>Save</Button>
        </Stack>
        <InputBase fullWidth multiline minRows={8} value={prompt} onChange={(e) => setPrompt(e.target.value)} inputProps={{ 'aria-label': 'System prompt' }} sx={{ p: 2.5, borderRadius: 5, bgcolor: m3Tokens.surfaceContainerLow, fontFamily: mono, fontSize: 13, lineHeight: 1.6 }} />
        <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 1 }}>
          New sessions pick this up. Existing sessions keep the version they started with until reloaded, and say so when opened.
        </Typography>
      </Box>

      <Box {...sectionProps('Tools')} sx={{ mt: 4 }}>
        <Stack direction="row" alignItems="baseline" spacing={1.5} sx={{ mb: 1 }}>
          <Typography component="h2" variant="subtitle2">Tools</Typography>
          <Typography variant="caption" color="text.secondary">{tools.length} available, version {hash.slice(0, 12)}</Typography>
        </Stack>
        <Box sx={segmented}>
          {tools.map((t) => <ToolRow key={t.name} tool={t} />)}
        </Box>
      </Box>

      <PluginsSection
        plugins={plugins}
        onUpdated={(next) => { onPluginsChange(next); refreshTools(); }}
        onOpen={onOpenPlugin}
        onError={onError}
      />
      <McpServers onChanged={refreshTools} onError={onError} />
    </SectionedPage>
  );
}
