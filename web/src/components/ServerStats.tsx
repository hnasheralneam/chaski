import { useCallback, useEffect, useId, useRef, useState } from 'react';
import { Box, Button, Stack, Typography, useMediaQuery } from '@mui/material';
import RefreshIcon from '@mui/icons-material/Refresh';
import { api } from '../api';
import { clock } from '../lib/format';
import { m3Tokens, segmented } from '../theme/m3';
import type { ServerStats as ServerStatsData } from '../types';
import { FactList, SettingGroup, SwitchRow } from './SettingRows';
import { Loader } from './Shapes';

const REFRESH_MS = 5000;
const WAVE_LENGTH = 20;
const WAVE_AMP = 2.6;
const WAVE_HEIGHT = 14;
const STROKE = 4.5;

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  const i = Math.min(units.length - 1, Math.floor(Math.log(bytes) / Math.log(1024)));
  const value = bytes / 1024 ** i;
  return `${value >= 10 || i === 0 ? value.toFixed(0) : value.toFixed(1)} ${units[i]}`;
}

function formatUptime(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds));
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  if (d > 0) return `${d}d ${h}h ${m}m`;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m ${s % 60}s`;
  return `${s}s`;
}

/** Smooth M3 Expressive wavy progress meter that ripples smoothly across its filled span. */
function ExpressiveWavyBar({
  percent,
  color,
  label,
  animate = true,
}: {
  percent: number;
  color: string;
  label: string;
  animate?: boolean;
}) {
  const wrapRef = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(240);
  const clipId = useId();
  const reducedMotion = useMediaQuery('(prefers-reduced-motion: reduce)');

  useEffect(() => {
    const el = wrapRef.current;
    if (!el) return;
    const update = () => {
      const next = Math.round(el.getBoundingClientRect().width);
      if (next > 0) setWidth(next);
    };
    update();
    const ro = new ResizeObserver(update);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const clamped = Math.max(0, Math.min(100, percent));
  const cy = WAVE_HEIGHT / 2;
  const end = 3 + (Math.max(3, clamped) / 100) * Math.max(10, width - 6);
  // Build one extra wavelength to the left so translating by +WAVE_LENGTH loops seamlessly.
  const totalLen = width + WAVE_LENGTH * 2;
  const step = 2;
  const pts: string[] = [];
  for (let x = -WAVE_LENGTH; x <= totalLen; x += step) {
    const y = cy + WAVE_AMP * Math.sin((x / WAVE_LENGTH) * 2 * Math.PI);
    pts.push(`${x.toFixed(1)} ${y.toFixed(2)}`);
  }
  const wavePath = `M${pts.join('L')}`;
  const showTrack = end + 8 < width - 2;
  const shouldAnimate = animate && !reducedMotion && clamped > 0;
  // Slightly faster ripple when utilization is higher.
  const durSec = clamped >= 90 ? 1.1 : clamped >= 70 ? 1.6 : 2.4;

  return (
    <Box
      ref={wrapRef}
      role="progressbar"
      aria-label={`${label} usage`}
      aria-valuenow={Math.round(clamped)}
      aria-valuemin={0}
      aria-valuemax={100}
      sx={{ width: '100%', height: WAVE_HEIGHT, mt: 1.5 }}
    >
      <svg
        width={width}
        height={WAVE_HEIGHT}
        style={{ display: 'block', overflow: 'visible' }}
      >
        <defs>
          <clipPath id={clipId}>
            <rect x={0} y={0} width={Math.max(0, end + 2)} height={WAVE_HEIGHT} rx={WAVE_HEIGHT / 2} />
          </clipPath>
        </defs>
        {showTrack && (
          <path
            d={`M${end + 8} ${cy}H${width - 2}`}
            stroke={m3Tokens.surfaceContainerHighest}
            strokeWidth={STROKE}
            strokeLinecap="round"
          />
        )}
        <g clipPath={`url(#${clipId})`}>
          <Box
            component="path"
            d={wavePath}
            fill="none"
            stroke={color}
            strokeWidth={STROKE}
            strokeLinecap="round"
            strokeLinejoin="round"
            sx={{
              ...(shouldAnimate && {
                animation: `chaski-wave ${durSec}s linear infinite`,
                '@keyframes chaski-wave': {
                  from: { transform: 'translateX(0px)' },
                  to: { transform: `translateX(-${WAVE_LENGTH}px)` },
                },
              }),
            }}
          />
        </g>
        {clamped > 0 && (
          <circle cx={Math.min(width - 3, end)} cy={cy} r={2.2} fill={color} />
        )}
      </svg>
    </Box>
  );
}

function MetricCard({
  label,
  value,
  pct,
  color,
  detail,
}: {
  label: string;
  value: string;
  pct?: number;
  color: string;
  detail: string;
}) {
  return (
    <Box sx={{ px: { xs: 2, sm: 2.5 }, py: 2, minWidth: 0 }}>
      <Typography component="p" variant="subtitle2" color="text.secondary">{label}</Typography>
      <Typography variant="h4" component="p" sx={{ mt: 0.5, fontVariantNumeric: 'tabular-nums' }}>{value}</Typography>
      {pct !== undefined && (
        <ExpressiveWavyBar percent={pct} color={color} label={label} />
      )}
      <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 1.25, overflowWrap: 'anywhere' }}>
        {detail}
      </Typography>
    </Box>
  );
}

/** Live host and process resource usage with M3 Expressive wavy meters. */
export function ServerStats({ onError }: { onError: (e: unknown) => void }) {
  const [stats, setStats] = useState<ServerStatsData | null>(null);
  const [loading, setLoading] = useState(false);
  const [autoRefresh, setAutoRefresh] = useState(true);

  const tone = (pct: number | undefined, normal: string) => {
    if (pct === undefined) return normal;
    if (pct >= 90) return m3Tokens.error;
    if (pct >= 75) return m3Tokens.warning;
    return normal;
  };

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setStats(await api.serverStats());
    } catch (e) {
      onError(e);
    } finally {
      setLoading(false);
    }
  }, [onError]);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (!autoRefresh) return;
    const id = window.setInterval(() => {
      void load();
    }, REFRESH_MS);
    return () => window.clearInterval(id);
  }, [autoRefresh, load]);

  if (!stats) {
    return <Loader label="Loading server stats" />;
  }

  const loadAvg = stats.cpu.load_1 !== undefined
    ? `load ${stats.cpu.load_1.toFixed(2)} / ${(stats.cpu.load_5 ?? 0).toFixed(2)} / ${(stats.cpu.load_15 ?? 0).toFixed(2)}`
    : `${stats.cpu.cores} ${stats.cpu.cores === 1 ? 'core' : 'cores'}`;
  const cpuDetail = stats.cpu.load_1 !== undefined
    ? `${stats.cpu.cores} ${stats.cpu.cores === 1 ? 'core' : 'cores'} · ${loadAvg}`
    : loadAvg;

  const swapText = stats.memory?.swap_total_bytes
    ? ` · swap ${formatBytes(stats.memory.swap_used_bytes ?? 0)} / ${formatBytes(stats.memory.swap_total_bytes)}`
    : '';

  const heapPct = stats.process.sys_bytes > 0
    ? (stats.process.heap_alloc_bytes / stats.process.sys_bytes) * 100
    : undefined;

  const infoRows: [string, string][] = [
    ...(stats.hostname ? [['Hostname', stats.hostname] as [string, string]] : []),
    ['Platform', `${stats.os}/${stats.arch} · ${stats.go_version}`],
    ['Chaski uptime', formatUptime(stats.uptime_seconds)],
    ...(stats.system_uptime_seconds ? [['Host uptime', formatUptime(stats.system_uptime_seconds)] as [string, string]] : []),
  ];

  return (
    <Stack spacing={3}>
      <Box sx={{ ...segmented, gridTemplateColumns: { xs: 'minmax(0, 1fr)', sm: 'repeat(2, minmax(0, 1fr))' } }}>
        <MetricCard
          label="CPU"
          value={stats.cpu.usage_pct !== undefined ? `${stats.cpu.usage_pct.toFixed(1)}%` : `${stats.cpu.cores} cores`}
          pct={stats.cpu.usage_pct}
          color={tone(stats.cpu.usage_pct, m3Tokens.primary)}
          detail={cpuDetail}
        />
        {stats.memory && (
          <MetricCard
            label="Memory"
            value={`${stats.memory.used_pct.toFixed(1)}%`}
            pct={stats.memory.used_pct}
            color={tone(stats.memory.used_pct, m3Tokens.tertiary)}
            detail={`${formatBytes(stats.memory.used_bytes)} / ${formatBytes(stats.memory.total_bytes)} · ${formatBytes(stats.memory.available_bytes)} free${swapText}`}
          />
        )}
        {stats.disk && (
          <MetricCard
            label="Disk"
            value={`${stats.disk.used_pct.toFixed(1)}%`}
            pct={stats.disk.used_pct}
            color={tone(stats.disk.used_pct, m3Tokens.tertiary)}
            detail={`${formatBytes(stats.disk.used_bytes)} / ${formatBytes(stats.disk.total_bytes)} · ${formatBytes(stats.disk.free_bytes)} free · ${stats.disk.path}`}
          />
        )}
        <MetricCard
          label="Process"
          value={formatBytes(stats.process.rss_bytes || stats.process.heap_alloc_bytes)}
          pct={heapPct}
          color={m3Tokens.accent}
          detail={`heap ${formatBytes(stats.process.heap_alloc_bytes)} / ${formatBytes(stats.process.sys_bytes)} · ${stats.process.goroutines} goroutines · ${stats.process.num_gc} GC`}
        />
      </Box>
      <SettingGroup>
        <SwitchRow title="Refresh every 5 seconds" hint={`Updated ${clock(stats.collected_at)}`} checked={autoRefresh} onChange={setAutoRefresh}>
          {!autoRefresh && <Button size="small" variant="tonal" startIcon={<RefreshIcon />} disabled={loading} onClick={() => void load()}>Refresh</Button>}
        </SwitchRow>
        <FactList rows={infoRows} />
      </SettingGroup>
    </Stack>
  );
}
