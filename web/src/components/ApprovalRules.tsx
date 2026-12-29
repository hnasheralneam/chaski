import { useState } from 'react';
import { Box, Button, IconButton, Stack, TextField, Tooltip } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import AllowIcon from '@mui/icons-material/Check';
import AskIcon from '@mui/icons-material/QuestionMark';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import DenyIcon from '@mui/icons-material/Block';
import UpIcon from '@mui/icons-material/ArrowUpward';
import type { ApprovalRule } from '../lib/settings';
import { mono } from '../theme/m3';
import { ActionRow, Choice, ExpandRow, OneLine, SettingGroup, SettingRow } from './SettingRows';
import { ShapeIcon, type Tone } from './Shapes';

const ACTIONS: Record<ApprovalRule['action'], { label: string; tone: Tone; icon: React.ReactNode }> = {
  ask: { label: 'Ask', tone: 'accent', icon: <AskIcon /> },
  deny: { label: 'Deny', tone: 'error', icon: <DenyIcon /> },
  allow: { label: 'Allow', tone: 'secondary', icon: <AllowIcon /> },
};
const CHOICES = (Object.keys(ACTIONS) as ApprovalRule['action'][]).map((value) => ({ value, label: ACTIONS[value].label }));

/** Rules that decide which tool calls ask first. One is open for editing at a time. */
export function ApprovalRules({ rules, onChange }: { rules: ApprovalRule[]; onChange: (rules: ApprovalRule[]) => void }) {
  const [open, setOpen] = useState<number | null>(null);
  const patch = (index: number, change: Partial<ApprovalRule>) => onChange(rules.map((r, i) => (i === index ? { ...r, ...change } : r)));
  // The open rule stays open when it, or one next to it, moves.
  const raise = (i: number) => {
    onChange([...rules.slice(0, i - 1), rules[i], rules[i - 1], ...rules.slice(i + 1)]);
    setOpen(open === i ? i - 1 : open === i - 1 ? i : open);
  };
  const remove = (i: number) => {
    onChange(rules.filter((_, j) => j !== i));
    setOpen(open === null || open === i ? null : open > i ? open - 1 : open);
  };
  const add = () => {
    onChange([...rules, { action: 'ask', tool: 'execute', pattern: '', reason: '' }]);
    setOpen(rules.length);
  };
  return (
    <SettingGroup>
      {rules.length === 0 && <SettingRow title="No rules" hint="Only MCP tools and changes to Chaski’s own configuration ask first." />}
      {rules.map((r, i) => {
        const action = ACTIONS[r.action];
        return (
          <ExpandRow
            key={i} open={open === i} onToggle={() => setOpen(open === i ? null : i)}
            leading={<ShapeIcon size={40} tone={action.tone}>{action.icon}</ShapeIcon>}
            title={r.reason || (r.pattern ? 'Matching calls' : 'Every call')}
            hint={<OneLine title={r.pattern || undefined}>{action.label} · {r.tool}{r.pattern && <> · <Box component="span" sx={{ fontFamily: mono, fontSize: 12.5 }}>{r.pattern}</Box></>}</OneLine>}
            problem={r.tool.trim() ? undefined : 'Needs a tool name'}
            actions={(
              <>
                <Tooltip title="Move up"><span><IconButton aria-label={`Move rule ${i + 1} up`} disabled={i === 0} onClick={() => raise(i)}><UpIcon sx={{ fontSize: 20 }} /></IconButton></span></Tooltip>
                <Tooltip title="Remove rule"><IconButton aria-label={`Remove rule ${i + 1}`} onClick={() => remove(i)}><DeleteIcon sx={{ fontSize: 20 }} /></IconButton></Tooltip>
              </>
            )}
          >
            <Stack spacing={1.5}>
              <Choice aria-label="Action" value={r.action} options={CHOICES} onChange={(next) => patch(i, { action: next })} />
              <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: { xs: '1fr', sm: '1fr 2fr' } }}>
                <TextField variant="filled" size="small" label="Tool" value={r.tool} onChange={(e) => patch(i, { tool: e.target.value })} />
                <TextField variant="filled" size="small" label="Matches (regular expression)" value={r.pattern} placeholder="Every call" onChange={(e) => patch(i, { pattern: e.target.value })} slotProps={{ input: { sx: { fontFamily: mono } }, inputLabel: { shrink: true } }} />
                <TextField variant="filled" size="small" label="Reason shown" value={r.reason} onChange={(e) => patch(i, { reason: e.target.value })} sx={{ gridColumn: '1 / -1' }} />
              </Box>
            </Stack>
          </ExpandRow>
        );
      })}
      <ActionRow>
        <Button variant="tonal" startIcon={<AddIcon />} onClick={add}>Add rule</Button>
      </ActionRow>
    </SettingGroup>
  );
}
