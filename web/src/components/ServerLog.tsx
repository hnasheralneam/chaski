import { useEffect, useState } from 'react';
import { Button, Typography } from '@mui/material';
import CheckIcon from '@mui/icons-material/Check';
import ProblemIcon from '@mui/icons-material/PriorityHigh';
import RefreshIcon from '@mui/icons-material/Refresh';
import TroubleshootIcon from '@mui/icons-material/Troubleshoot';
import { api } from '../api';
import { clock } from '../lib/format';
import { m3Tokens, mono } from '../theme/m3';
import type { ServerProblem } from '../types';
import { ActionRow, SettingGroup, SettingRow } from './SettingRows';
import { ShapeIcon } from './Shapes';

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
    <SettingGroup>
      {shown.length === 0 && <SettingRow leading={<ShapeIcon size={40}><CheckIcon /></ShapeIcon>} title="No problems recorded" />}
      {shown.map((p, i) => (
        <SettingRow
          key={`${p.time}-${i}`} title={clock(p.time)} hint={p.count > 1 && `${p.count} times in a row`} leading={<ShapeIcon size={40} tone="error"><ProblemIcon /></ShapeIcon>}
          wide control={onInvestigate && (
            <Button variant="tonal" startIcon={<TroubleshootIcon />} onClick={() => onInvestigate(investigationPrompt(p, log.path), 'Investigate server problem')}>Investigate with Chaski</Button>
          )}
        >
          <Typography component="pre" tabIndex={0} aria-label="Message" role="group" sx={{ m: 0, px: 2, py: 1.25, borderRadius: '14px', bgcolor: m3Tokens.surfaceContainerHigh, maxHeight: 180, overflow: 'auto', fontFamily: mono, fontSize: 12.5, lineHeight: '20px', whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{p.message}</Typography>
        </SettingRow>
      ))}
      <ActionRow>
        <Button startIcon={<RefreshIcon />} onClick={load}>Refresh</Button>
        {log.problems.length > FIRST && <Button onClick={() => setAll(!all)}>{all ? 'Show fewer' : `Show all ${log.problems.length}`}</Button>}
        {log.path && <Typography variant="body2" color="text.secondary" sx={{ flex: 1, minWidth: 200, px: 1, textAlign: { sm: 'right' }, overflowWrap: 'anywhere' }}>Full log: {log.path}</Typography>}
      </ActionRow>
    </SettingGroup>
  );
}
