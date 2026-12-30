import { useMemo, useRef, useState } from 'react';
import { Box, Stack, Typography } from '@mui/material';
import { compactNumber } from '../lib/format';
import { m3Tokens, tint } from '../theme/m3';
import type { UsageRow } from '../types';

const SERIES = [m3Tokens.series1, m3Tokens.series2, m3Tokens.series3, m3Tokens.series4, m3Tokens.series5, m3Tokens.series6, m3Tokens.series7];
const OTHER = '#7A868A';

const HEIGHT = 180;

/** Colors follow the model's place in `order`, so a different period never repaints a model. */
export const seriesColor = (order: string[], model: string) => SERIES[order.indexOf(model)] ?? OTHER;

function niceMax(v: number): number {
  const step = 10 ** Math.floor(Math.log10(Math.max(v, 1)));
  return [1, 2, 4, 5, 8, 10].map((m) => m * step).find((m) => m >= v)!;
}

function lastDays(count: number): string[] {
  const now = new Date();
  return Array.from({ length: count }, (_, i) => {
    const d = new Date(now.getFullYear(), now.getMonth(), now.getDate() - count + 1 + i);
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
  });
}

const label = (day: string) => new Date(`${day}T00:00`).toLocaleDateString([], { month: 'short', day: 'numeric' });

const totalTokens = (r: UsageRow) => r.prompt_tokens + r.completion_tokens;

export function UsageChart({ rows, days, order }: { rows: UsageRow[]; days: number; order: string[] }) {
  const [hover, setHover] = useState<number | null>(null);
  const plot = useRef<HTMLDivElement>(null);
  const { columns, max, models, every } = useMemo(() => {
    const cols = lastDays(days).map((day) => {
      const parts = rows.filter((r) => r.day === day && totalTokens(r) > 0).sort((a, b) => order.indexOf(a.model) - order.indexOf(b.model));
      return { day, parts, sum: parts.reduce((n, r) => n + totalTokens(r), 0) };
    });
    return {
      columns: cols,
      max: niceMax(Math.max(...cols.map((c) => c.sum))),
      models: order.filter((m) => rows.some((r) => r.model === m)),
      every: Math.ceil(days / 6),
    };
  }, [rows, days, order]);
  const total = totalTokens;
  const shown = hover === null ? null : columns[hover];

  return (
    <Box>
      {models.length >= 1 && (
        <Stack role="list" aria-label="Models shown" direction="row" flexWrap="wrap" columnGap={2} sx={{ mb: 1.5 }}>
          {models.map((m) => (
            <Stack key={m} role="listitem" direction="row" alignItems="center" spacing={0.75}>
              <Box aria-hidden sx={{ width: 10, height: 10, borderRadius: '3px', bgcolor: seriesColor(order, m) }} />
              <Typography variant="caption" color="text.secondary">{m || 'Unknown'}</Typography>
            </Stack>
          ))}
        </Stack>
      )}
      <Stack direction="row" spacing={1}>
        <Box aria-hidden sx={{ position: 'relative', width: 40, height: HEIGHT }}>
          {[0, 0.5, 1].map((f) => <Typography key={f} variant="caption" color="text.secondary" sx={{ position: 'absolute', right: 0, bottom: f * HEIGHT, transform: 'translateY(50%)', lineHeight: 1 }}>{compactNumber(max * f)}</Typography>)}
        </Box>
        <Box ref={plot} onPointerLeave={() => setHover(null)} sx={{ position: 'relative', flex: 1, minWidth: 0 }}>
          <Box sx={{ position: 'relative', height: HEIGHT }}>
            {[0, 0.5, 1].map((f) => <Box key={f} aria-hidden sx={{ position: 'absolute', left: 0, right: 0, bottom: f * HEIGHT, height: '1px', bgcolor: m3Tokens.outlineVariant }} />)}
            <Stack direction="row" sx={{ position: 'absolute', inset: 0 }}>
              {columns.map((c, i) => (
                <Box
                  key={c.day} role="img" tabIndex={c.sum ? 0 : -1} aria-label={`${label(c.day)}: ${c.sum.toLocaleString()} tokens`}
                  onPointerEnter={() => setHover(i)} onFocus={() => setHover(i)} onBlur={() => setHover(null)}
                  sx={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column-reverse', alignItems: 'center', gap: '2px', outline: 'none', bgcolor: hover === i ? tint(m3Tokens.onSurface, 6) : undefined }}
                >
                  {c.parts.map((r, j) => (
                    <Box key={r.model} sx={{ width: 'calc(100% - 2px)', maxWidth: 24, height: `${(total(r) / max) * 100}%`, minHeight: 2, flexShrink: 0, bgcolor: seriesColor(order, r.model), borderRadius: j === c.parts.length - 1 ? '4px 4px 0 0' : 0 }} />
                  ))}
                </Box>
              ))}
            </Stack>
          </Box>
          <Box aria-hidden sx={{ position: 'relative', height: 20 }}>
            {columns.map((c, i) => ((days - 1 - i) % every === 0 ? <Typography key={c.day} variant="caption" color="text.secondary" noWrap sx={{ display: { xs: ((days - 1 - i) / every) % 2 ? 'none' : 'block', md: 'block' }, position: 'absolute', top: 4, left: `${((i + 0.5) / days) * 100}%`, transform: i === days - 1 && days > 7 ? 'translateX(-85%)' : 'translateX(-50%)' }}>{label(c.day)}</Typography> : null))}
          </Box>
          {shown && shown.sum > 0 && (
            <Box role="status" sx={{ position: 'absolute', zIndex: 1, top: 0, pointerEvents: 'none', ...(hover! < days / 2 ? { left: `calc(${((hover! + 1) / days) * 100}% + 8px)` } : { right: `calc(${(1 - hover! / days) * 100}% + 8px)` }), px: 1.5, py: 1, borderRadius: 3, bgcolor: m3Tokens.surfaceContainerHighest, whiteSpace: 'nowrap' }}>
              <Typography variant="caption" color="text.secondary">{label(shown.day)}</Typography>
              {[...shown.parts].reverse().map((r) => (
                <Stack key={r.model} direction="row" alignItems="center" spacing={0.75}>
                  <Box sx={{ width: 10, height: 2, bgcolor: seriesColor(order, r.model) }} />
                  <Typography variant="body2" fontWeight={600}>{compactNumber(total(r))}</Typography>
                  <Typography variant="caption" color="text.secondary">{r.model}</Typography>
                </Stack>
              ))}
            </Box>
          )}
        </Box>
      </Stack>
    </Box>
  );
}
