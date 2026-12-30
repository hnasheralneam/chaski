import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { Box, Table, TableBody, TableCell, TableHead, TableRow, ToggleButton, ToggleButtonGroup, Tooltip, Typography } from '@mui/material';
import UsageIcon from '@mui/icons-material/BarChart';
import { api } from '../api';
import { useViewActive } from '../hooks/useViewActive';
import { clock, compactNumber, duration } from '../lib/format';
import { m3Tokens, rounded } from '../theme/m3';
import type { Usage } from '../types';
import { EmptyState } from './EmptyState';
import { Page } from './Page';
import { UsageChart } from './UsageChart';

const cached = (r: { prompt_tokens: number; cached_tokens: number }) => (r.prompt_tokens ? `${Math.round((r.cached_tokens / r.prompt_tokens) * 100)}%` : '–');

function Card({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Box component="section" sx={{ mt: 3 }}>
      <Typography component="h2" variant="subtitle2" sx={{ mb: 1 }}>{title}</Typography>
      <Box sx={{ p: 2.5, borderRadius: 6, bgcolor: m3Tokens.surfaceContainerLow, overflowX: 'auto' }}>{children}</Box>
    </Box>
  );
}

function Grid({ head, tips, rows, onRow }: { head: string[]; tips?: Record<string, string>; rows: ReactNode[][]; onRow?: (index: number) => void }) {
  return (
    <Table size="small" sx={{ '& td, & th': { px: 1, borderColor: m3Tokens.outlineVariant, whiteSpace: 'nowrap', fontVariantNumeric: 'tabular-nums' }, '& th': { color: 'text.secondary', fontSize: 12 }, '& tr:last-child td': { borderBottom: 0 }, '& td:first-of-type': { maxWidth: 260, overflow: 'hidden', textOverflow: 'ellipsis' } }}>
      <TableHead><TableRow>{head.map((h, i) => <TableCell key={h} align={i ? 'right' : 'left'}>{tips?.[h] ? <Tooltip title={tips[h]}><span>{h}</span></Tooltip> : h}</TableCell>)}</TableRow></TableHead>
      <TableBody>
        {rows.map((cells, r) => (
          <TableRow key={r} hover={Boolean(onRow)} tabIndex={onRow ? 0 : undefined} onClick={onRow && (() => onRow(r))} onKeyDown={(e) => e.key === 'Enter' && onRow?.(r)} sx={{ cursor: onRow ? 'pointer' : undefined }}>
            {cells.map((c, i) => <TableCell key={i} align={i ? 'right' : 'left'}>{c}</TableCell>)}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

interface Props {
  /** Gateway names of the configured models, which fix the chart colors. */
  modelNames: string[];
  onOpen: (sessionId: string, seq?: number) => void;
  onError: (e: unknown) => void;
}

export function UsageView({ modelNames, onOpen, onError }: Props) {
  const viewActive = useViewActive();
  const [days, setDays] = useState(30);
  const [usage, setUsage] = useState<Usage | null>(null);
  useEffect(() => {
    if (!viewActive) return;
    let current = true;
    api.usage(days).then((u) => current && setUsage(u), onError);
    return () => { current = false; };
  }, [days, viewActive, onError]);

  const models = usage?.models ?? [];
  const order = useMemo(() => [...new Set([...[...modelNames].sort(), ...(usage?.models ?? []).map((m) => m.model).sort()])], [modelNames, usage]);
  const sum = (key: 'calls' | 'prompt_tokens' | 'cached_tokens' | 'completion_tokens') => models.reduce((n, m) => n + m[key], 0);
  const totals = { prompt_tokens: sum('prompt_tokens'), cached_tokens: sum('cached_tokens') };
  const plain = [m3Tokens.surfaceContainerLow, m3Tokens.onSurface];
  const tiles: [string, string, string, string[]][] = [
    ['Tokens read', compactNumber(totals.prompt_tokens), 'Words and context sent to AI models', [m3Tokens.primaryContainer, m3Tokens.onPrimaryContainer]],
    ['From cache', cached(totals), 'Reused context (faster replies)', [m3Tokens.secondaryContainer, m3Tokens.onSecondaryContainer]],
    ['Tokens written', compactNumber(sum('completion_tokens')), 'Words generated in replies', plain],
    ['Model calls', sum('calls').toLocaleString(), 'Total requests across chats', plain],
  ];
  const speedTips: Record<string, string> = {
    'First token': 'Time until the reply started appearing',
    Read: 'Words and context sent to the model',
    Reading: 'How fast the model read your prompt (tokens per second)',
    Written: 'Words generated in the reply',
    Writing: 'How fast the model generated the reply (tokens per second)',
    Cached: 'Share of prompt context reused from an earlier turn',
  };

  return (
    <Page
      title="Usage"
      actions={(
        <ToggleButtonGroup exclusive size="small" value={days} onChange={(_, v) => v && setDays(v)} aria-label="Period">
          {[7, 30, 90].map((d) => <ToggleButton key={d} value={d}>{d} days</ToggleButton>)}
        </ToggleButtonGroup>
      )}
    >
      <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
        A summary of AI activity and response speed across your chats. A{' '}<strong>token</strong>{' '}is roughly three-quarters of a word. Chaski does not calculate billing here — check your model provider for any charges, or ignore cost if you run local models.
      </Typography>
      {usage && models.length === 0 && <EmptyState icon={<UsageIcon />} title="Nothing to count yet">No model calls in the last {days} days.</EmptyState>}
      {usage && models.length > 0 && (
        <>
          <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: { xs: '1fr 1fr', md: 'repeat(4, 1fr)' } }}>
            {tiles.map(([label, value, hint, [bg, ink]]) => (
              <Box key={label} sx={{ px: 2.5, py: 2, borderRadius: 6, bgcolor: bg, color: ink }}>
                <Typography variant="body2" fontWeight={500}>{label}</Typography>
                <Typography sx={{ fontSize: { xs: 30, md: 38 }, fontWeight: 650, lineHeight: 1.2, ...rounded }}>{value}</Typography>
                <Typography variant="caption" sx={{ opacity: 0.78, display: 'block', mt: 0.25 }}>{hint}</Typography>
              </Box>
            ))}
          </Box>
          <Card title="Tokens per day"><UsageChart rows={usage.days ?? []} days={days} order={order} /></Card>
          <Card title="Models, with median speeds">
            <Grid
              head={['Model', 'Calls', 'Read', 'Cached', 'Written', 'First token', 'Reading', 'Writing']}
              tips={speedTips}
              rows={models.map((m) => [
                m.model && m.model !== 'unknown'
                  ? m.model
                  : <Tooltip title="Recorded without a model name (for example, from an older version or unlabelled backend)"><span>Unknown / legacy</span></Tooltip>,
                m.calls.toLocaleString(),
                compactNumber(m.prompt_tokens),
                cached(m),
                compactNumber(m.completion_tokens),
                duration(m.ttft_ms),
                `${compactNumber(Math.round(m.prefill_tps))} tok/s`,
                `${Math.round(m.decode_tps)} tok/s`,
              ])}
            />
          </Card>
          <Card title="Slowest calls">
            <Grid
              head={['Session', 'Total', 'First token', 'Read', 'Cached', 'Written', 'When']}
              tips={speedTips}
              rows={(usage.slowest ?? []).map((c) => [c.title, duration(c.total_ms), duration(c.ttft_ms), compactNumber(c.prompt_tokens), cached(c), compactNumber(c.completion_tokens), clock(c.created_at)])}
              onRow={(i) => { const c = usage.slowest![i]; onOpen(c.session_id, c.seq); }}
            />
          </Card>
          <Card title="Largest sessions">
            <Grid
              head={['Session', 'Calls', 'Read', 'Cached', 'Written']}
              tips={speedTips}
              rows={(usage.sessions ?? []).map((s) => [s.title, s.calls, compactNumber(s.prompt_tokens), cached(s), compactNumber(s.completion_tokens)])}
              onRow={(i) => onOpen(usage.sessions![i].session_id)}
            />
          </Card>
        </>
      )}
    </Page>
  );
}
