import { useCallback, useEffect, useState } from 'react';
import { Box, Button, FormControlLabel, LinearProgress, Stack, Switch, Typography } from '@mui/material';
import RefreshIcon from '@mui/icons-material/Refresh';
import { api } from '../api';
import { clock } from '../lib/format';
import { m3Tokens, mono } from '../theme/m3';
import type { ServerStats as ServerStatsData } from '../types';

const REFRESH_MS = 5000;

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

function barColor(pct: number): 'primary' | 'warning' | 'error' {
  if (pct >= 90) return 'error';
  if (pct >= 75) return 'warning';
  return 'primary';
}

function MetricCard({
  label,
  value,
  pct,
  detail,
}: {
  label: string;
  value: string;
  pct?: number;
  detail: string;
}) {
  const clamped = pct === undefined ? undefined : Math.max(0, Math.min(100, pct));
  return (
    <Box
      sx={{
        p: 2,
        borderRadius: 4,
        bgcolor: m3Tokens.surfaceContainer,
        minWidth: 0,
      }}
    >
      <Stack direction="row" alignItems="baseline" justifyContent="space-between" spacing={1}>
        <Typography variant="caption" color="text.secondary" fontWeight={600}>
          {label}
        </Typography>
        <Typography sx={{ fontFamily: mono, fontSize: 16, fontWeight: 600 }}>
          {value}
        </Typography>
      </Stack>
      {clamped !== undefined && (
        <LinearProgress
          variant="determinate"
          value={clamped}
          color={barColor(clamped)}
          aria-label={`${label} usage`}
          sx={{ mt: 1.25, height: 6, borderRadius: 999 }}
        />
      )}
      <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 1, fontFamily: mono, overflowWrap: 'anywhere' }}>
        {detail}
      </Typography>
    </Box>
  );
}

/** Live host and process resource usage. */
export function ServerStats({ onError }: { onError: (e: unknown) => void }) {
  const [stats, setStats] = useState<ServerStatsData | null>(null);
  const [loading, setLoading] = useState(false);
  const [autoRefresh, setAutoRefresh] = useState(true);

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
    return <Typography variant="body2" color="text.secondary">Loading server stats…</Typography>;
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

  const infoRows: [string, string][] = [
    ...(stats.hostname ? [['Hostname', stats.hostname] as [string, string]] : []),
    ['Platform', `${stats.os}/${stats.arch} · ${stats.go_version}`],
    ['Chaski uptime', formatUptime(stats.uptime_seconds)],
    ...(stats.system_uptime_seconds ? [['Host uptime', formatUptime(stats.system_uptime_seconds)] as [string, string]] : []),
  ];

  return (
    <Stack spacing={2}>
      <Box
        sx={{
          display: 'grid',
          gridTemplateColumns: { xs: '1fr', sm: 'repeat(2, minmax(0, 1fr))' },
          gap: 1.5,
        }}
      >
        <MetricCard
          label="CPU"
          value={stats.cpu.usage_pct !== undefined ? `${stats.cpu.usage_pct.toFixed(1)}%` : `${stats.cpu.cores} cores`}
          pct={stats.cpu.usage_pct}
          detail={cpuDetail}
        />
        {stats.memory && (
          <MetricCard
            label="Memory"
            value={`${stats.memory.used_pct.toFixed(1)}%`}
            pct={stats.memory.used_pct}
            detail={`${formatBytes(stats.memory.used_bytes)} / ${formatBytes(stats.memory.total_bytes)} · ${formatBytes(stats.memory.available_bytes)} free${swapText}`}
          />
        )}
        {stats.disk && (
          <MetricCard
            label="Disk"
            value={`${stats.disk.used_pct.toFixed(1)}%`}
            pct={stats.disk.used_pct}
            detail={`${formatBytes(stats.disk.used_bytes)} / ${formatBytes(stats.disk.total_bytes)} · ${formatBytes(stats.disk.free_bytes)} free · ${stats.disk.path}`}
          />
        )}
        <MetricCard
          label="Process"
          value={formatBytes(stats.process.rss_bytes || stats.process.heap_alloc_bytes)}
          detail={`heap ${formatBytes(stats.process.heap_alloc_bytes)} / ${formatBytes(stats.process.sys_bytes)} · ${stats.process.goroutines} goroutines · ${stats.process.num_gc} GC`}
        />
      </Box>

      <Box
        component="dl"
        sx={{
          m: 0,
          pt: 1.5,
          borderTop: `1px solid ${m3Tokens.outlineVariant}`,
          display: 'grid',
          gridTemplateColumns: { xs: '1fr', md: '200px 1fr' },
          columnGap: 2,
          rowGap: { xs: 0.25, md: 0.75 },
        }}
      >
        {infoRows.map(([label, value]) => (
          <Box key={label} sx={{ display: 'contents' }}>
            <Typography component="dt" variant="body2" color="text.secondary">{label}</Typography>
            <Typography component="dd" sx={{ m: 0, mb: { xs: 0.75, md: 0 }, fontFamily: mono, fontSize: 13, overflowWrap: 'anywhere' }}>{value}</Typography>
          </Box>
        ))}
      </Box>

      <Stack direction="row" alignItems="center" spacing={2} flexWrap="wrap" useFlexGap>
        <Button size="small" startIcon={<RefreshIcon />} disabled={loading} onClick={() => void load()}>
          Refresh
        </Button>
        <FormControlLabel
          control={<Switch size="small" checked={autoRefresh} onChange={(e) => setAutoRefresh(e.target.checked)} />}
          label={<Typography variant="caption">Auto-refresh (5s)</Typography>}
        />
        <Typography variant="caption" color="text.secondary">
          Updated {clock(stats.collected_at)}
        </Typography>
      </Stack>
    </Stack>
  );
}
