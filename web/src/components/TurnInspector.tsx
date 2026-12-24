import { useState } from 'react';
import { Box, Drawer, IconButton, Stack, Tab, Tabs, Typography } from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import { m3Tokens, mono } from '../theme/m3';
import type { SessionEvent, ToolSpec } from '../types';

interface Props {
  event: SessionEvent | null;
  tools: ToolSpec[];
  onClose: () => void;
}

export function TurnInspector({ event, tools, onClose }: Props) {
  const [tab, setTab] = useState(0);

  if (!event) return null;

  const toolName = event.payload?.name;
  const toolSchema = toolName ? tools.find((t) => t.name === toolName) : undefined;
  const tel = event.telemetry;

  const pre = (v: unknown) => (
    <Box
      component="pre"
      sx={{
        p: 1.5,
        borderRadius: 2,
        bgcolor: m3Tokens.surface,
        overflow: 'auto',
        fontFamily: mono,
        fontSize: 12.5,
        m: 0,
        whiteSpace: 'pre-wrap',
        wordBreak: 'break-word',
      }}
    >
      {typeof v === 'string' ? v : JSON.stringify(v, null, 2)}
    </Box>
  );

  return (
    <Drawer anchor="right" open={!!event} onClose={onClose} slotProps={{ paper: { sx: { width: { xs: '100%', sm: 560 }, bgcolor: m3Tokens.surfaceContainer } } }}>
      <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ px: 2, py: 1.5 }}>
        <Typography variant="subtitle1">
          Event #{event.seq}, {event.kind}
        </Typography>
        <IconButton size="small" aria-label="Close inspector" onClick={onClose}>
          <CloseIcon />
        </IconButton>
      </Stack>
      <Tabs value={tab} onChange={(_, v) => setTab(v)} variant="scrollable" scrollButtons="auto">
        <Tab label="Summary" />
        <Tab label="Payload" />
        <Tab label="Result" />
        <Tab label="Schema" />
        <Tab label="Timing" />
      </Tabs>
      <Box sx={{ p: 2, overflow: 'auto', flex: 1 }}>
        {tab === 0 && pre({ seq: event.seq, kind: event.kind, source: event.source, created_at: event.created_at, tool: toolName })}
        {tab === 1 && pre(event.payload?.request_json ?? event.payload?.arguments ?? event.payload)}
        {tab === 2 && pre(event.payload?.content ?? event.payload)}
        {tab === 3 && pre(toolSchema ?? { info: 'No tool schema associated with this event.' })}
        {tab === 4 && pre(tel ?? { info: 'No LLM timing telemetry for this event.' })}
      </Box>
    </Drawer>
  );
}
