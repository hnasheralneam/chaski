import { useCallback, useEffect, useState } from 'react';
import { Box, Button, InputBase, Stack } from '@mui/material';
import { api } from '../api';
import { plural } from '../lib/format';
import { toolIcon } from '../lib/toolIcons';
import { m3Tokens, mono, motion } from '../theme/m3';
import type { PluginSummary, ToolSpec } from '../types';
import { McpServers } from './McpServers';
import { PluginsSection } from './PluginsSection';
import { SectionedPage } from './SectionedPage';
import { ActionRow, ExpandRow, OneLine, Section, SettingGroup, SettingRow } from './SettingRows';
import { ShapeIcon, WavyMeter } from './Shapes';

interface Props {
  plugins: PluginSummary[];
  onPluginsChange: (plugins: PluginSummary[]) => void;
  onOpenPlugin: (id: string) => void;
  onError: (e: unknown) => void;
}

/** In the order they appear on the page. */
const SECTIONS = ['System prompt', 'Tools', 'Plugins', 'MCP servers'];

const PROMPT_BUDGET = 450;

/** Where tools come from, in the order the groups appear. */
const ORIGINS: { label: string; handlers: ToolSpec['handler'][] }[] = [
  { label: 'Built in', handlers: ['builtin'] },
  { label: 'From plugins and tool files', handlers: ['exec', 'http'] },
  { label: 'From MCP servers', handlers: ['mcp'] },
];

/** A longer group starts folded, so that the sections below stay near. */
const FIRST = 8;

function ToolRow({ tool }: { tool: ToolSpec }) {
  const [open, setOpen] = useState(false);
  const Icon = toolIcon(tool.name);
  return (
    <ExpandRow
      open={open} onToggle={() => setOpen(!open)} leading={<ShapeIcon size={40}><Icon /></ShapeIcon>}
      title={<Box component="span" sx={{ fontFamily: mono, fontSize: 13.5 }}>{tool.name}</Box>} hint={open ? tool.description : <OneLine>{tool.description}</OneLine>}
    >
      <Box component="pre" tabIndex={0} role="group" aria-label={`Definition of ${tool.name}`} sx={{ m: 0, px: 2, py: 1.5, borderRadius: '14px', bgcolor: m3Tokens.surfaceContainerHigh, fontFamily: mono, fontSize: 12.5, lineHeight: '20px', overflow: 'auto', maxHeight: 420 }}>
        {JSON.stringify({ ...(tool.command && { command: tool.command }), ...(tool.url && { url: tool.url }), parameters: tool.parameters }, null, 2)}
      </Box>
    </ExpandRow>
  );
}

function ToolGroup({ label, tools }: { label: string; tools: ToolSpec[] }) {
  const [all, setAll] = useState(false);
  // Folding away a single tool would save nothing.
  const foldable = tools.length > FIRST + 1;
  return (
    <SettingGroup label={label}>
      {(all || !foldable ? tools : tools.slice(0, FIRST)).map((t) => <ToolRow key={t.name} tool={t} />)}
      {foldable && <ActionRow><Button aria-expanded={all} onClick={() => setAll(!all)}>{all ? 'Show fewer' : `Show all ${tools.length}`}</Button></ActionRow>}
    </SettingGroup>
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
      <Section title="System prompt" hint="New sessions pick this up. Existing sessions keep the version they started with until reloaded, and say so when opened.">
        <SettingGroup>
          <InputBase
            fullWidth multiline minRows={8} value={prompt} onChange={(e) => setPrompt(e.target.value)} inputProps={{ 'aria-label': 'System prompt' }}
            sx={{ px: { xs: 2, sm: 2.5 }, py: 2.5, fontFamily: mono, fontSize: 13, lineHeight: 1.6, transition: `background-color ${motion.effects}`, '&:hover, &.Mui-focused': { '&&': { bgcolor: m3Tokens.surfaceContainer } }, '&.Mui-focused': { '&&': { borderRadius: '20px 20px 6px 6px' }, boxShadow: `inset 0 0 0 2px ${m3Tokens.primary}` } }}
          />
          <SettingRow
            wide title={`About ${tokens} of ${PROMPT_BUDGET} tokens`}
            hint={(
              <>
                <Box component="span" sx={{ display: 'block', py: 0.5 }}><WavyMeter percent={(tokens / PROMPT_BUDGET) * 100} width={240} color={tokens > PROMPT_BUDGET ? m3Tokens.error : m3Tokens.tertiary} /></Box>
                {tokens > PROMPT_BUDGET && <Box component="span" sx={{ color: 'error.main' }}>Longer than recommended. Every request carries it.</Box>}
              </>
            )}
            control={(
              <Stack direction="row" spacing={1}>
                {dirty && <Button onClick={() => setPrompt(saved)}>Discard</Button>}
                <Button variant="contained" disabled={!dirty} onClick={save}>Save</Button>
              </Stack>
            )}
          />
        </SettingGroup>
      </Section>

      <Section title="Tools" hint={<>What Chaski can use in a new session: {plural(tools.length, 'tool')}, version <Box component="span" sx={{ fontFamily: mono, fontSize: 13 }}>{hash.slice(0, 12)}</Box>.</>}>
        <Stack spacing={3}>
          {ORIGINS.map(({ label, handlers }) => ({ label, own: tools.filter((t) => handlers.includes(t.handler)) })).filter((g) => g.own.length > 0)
            .map((g) => <ToolGroup key={g.label} label={g.label} tools={g.own} />)}
        </Stack>
      </Section>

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
