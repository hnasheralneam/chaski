import { useEffect, useState } from 'react';
import { Box, Button, Stack, Typography } from '@mui/material';
import TroubleshootIcon from '@mui/icons-material/Troubleshoot';
import { api } from '../api';
import { clock } from '../lib/format';
import { mono } from '../theme/m3';
import type { ServerProblem } from '../types';

const FIRST = 5;

function investigationPrompt(problem: ServerProblem, logPath: string): string {
  const lines = [
    'Investigate this recent Chaski server problem and explain the likely root cause and recommended fix.',
    '',
    `Time: ${problem.time}`,
  ];
  if (problem.count > 1) {
    lines.push(`Occurrences: ${problem.count} times in a row`);
  }
  if (logPath) {
    lines.push(`Log file: ${logPath}`);
  }
  lines.push('', 'Error:', '```', problem.message, '```');
  return lines.join('\n');
}

/** The server's recent problems, newest first. */
export function ServerLog({
  onError,
  onInvestigate,
}: {
  onError: (e: unknown) => void;
  onInvestigate?: (prompt: string, title?: string) => void;
}) {
  const [log, setLog] = useState<{ problems: ServerProblem[]; path: string } | null>(null);
  const [all, setAll] = useState(false);
  const load = () => { api.logs().then(setLog, onError); };
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(load, []);
  if (!log) return null;
  const shown = all ? log.problems : log.problems.slice(0, FIRST);

  return (
    <Stack spacing={1.5}>
      {shown.length === 0 && <Typography variant="body2">No problems recorded.</Typography>}
      {shown.map((p, i) => (
        <Box key={`${p.time}-${i}`}>
          <Stack direction="row" alignItems="center" justifyContent="space-between" spacing={1} flexWrap="wrap" useFlexGap>
            <Typography variant="caption" color="text.secondary">{clock(p.time)}{p.count > 1 && `, ${p.count} times in a row`}</Typography>
            {onInvestigate && (
              <Button
                size="small"
                variant="text"
                startIcon={<TroubleshootIcon fontSize="small" />}
                onClick={() => onInvestigate(investigationPrompt(p, log.path), 'Investigate server problem')}
              >
                Investigate with Chaski
              </Button>
            )}
          </Stack>
          <Typography component="pre" sx={{ m: 0, maxHeight: 160, overflow: 'auto', fontFamily: mono, fontSize: 13, lineHeight: '20px', whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{p.message}</Typography>
        </Box>
      ))}
      <Stack direction="row" alignItems="center" spacing={1}>
        <Button size="small" onClick={load}>Refresh</Button>
        {log.problems.length > FIRST && <Button size="small" onClick={() => setAll(!all)}>{all ? 'Show fewer' : `Show all ${log.problems.length}`}</Button>}
      </Stack>
      {log.path && <Typography variant="caption" color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>Full log: {log.path}</Typography>}
    </Stack>
  );
}
