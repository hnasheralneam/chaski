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

/** Rules that decide which tool calls ask first, grouped by tool. One is open for editing at a time. */
export function ApprovalRules({ rules, onChange }: { rules: ApprovalRule[]; onChange: (rules: ApprovalRule[]) => void }) {
  const [open, setOpen] = useState<number | null>(null);
  // Hold the open rule in the group it started in so editing its tool name does not remount the input.
  const [openGroup, setOpenGroup] = useState<string | null>(null);

  const groupKey = (tool: string) => tool.trim() || 'No tool';
  const groupOf = (rule: ApprovalRule, index: number) => (index === open && openGroup !== null ? openGroup : groupKey(rule.tool));

  const groups: { key: string; indices: number[] }[] = [];
  const byKey = new Map<string, number[]>();
  rules.forEach((r, i) => {
    const key = groupOf(r, i);
    let indices = byKey.get(key);
    if (!indices) {
      indices = [];
      byKey.set(key, indices);
      groups.push({ key, indices });
    }
    indices.push(i);
  });

  const toggle = (i: number) => {
    if (open === i) {
      setOpen(null);
      setOpenGroup(null);
    } else {
      setOpen(i);
      setOpenGroup(groupKey(rules[i].tool));
    }
  };
  const patch = (index: number, change: Partial<ApprovalRule>) => onChange(rules.map((r, i) => (i === index ? { ...r, ...change } : r)));
  // Swap with the previous rule in the same group; the open rule follows its new index.
  const raise = (i: number, prev: number) => {
    const next = [...rules];
    [next[prev], next[i]] = [next[i], next[prev]];
    onChange(next);
    setOpen(open === i ? prev : open === prev ? i : open);
  };
  const remove = (i: number) => {
    onChange(rules.filter((_, j) => j !== i));
    if (open === null || open === i) {
      setOpen(null);
      setOpenGroup(null);
    } else if (open > i) {
      setOpen(open - 1);
    }
  };
  const add = () => {
    onChange([...rules, { action: 'ask', tool: 'execute', pattern: '', reason: '' }]);
    setOpen(rules.length);
    setOpenGroup('execute');
  };

  if (rules.length === 0) {
    return (
      <SettingGroup>
        <SettingRow title="No rules" hint="Only MCP tools and changes to Chaski’s own configuration ask first." />
        <ActionRow>
          <Button variant="tonal" startIcon={<AddIcon />} onClick={add}>Add rule</Button>
        </ActionRow>
      </SettingGroup>
    );
  }

  return (
    <Stack spacing={3}>
      {groups.map(({ key, indices }) => (
        <SettingGroup key={key} label={key}>
          {indices.map((i, pos) => {
            const r = rules[i];
            const action = ACTIONS[r.action];
            const toolDiffers = groupKey(r.tool) !== key;
            return (
              <ExpandRow
                key={i} open={open === i} onToggle={() => toggle(i)}
                leading={<ShapeIcon size={40} tone={action.tone}>{action.icon}</ShapeIcon>}
                title={r.reason || (r.pattern ? 'Matching calls' : 'Every call')}
                hint={<OneLine title={r.pattern || undefined}>{action.label}{toolDiffers && <> · {r.tool || 'No tool'}</>}{r.pattern && <> · <Box component="span" sx={{ fontFamily: mono, fontSize: 12.5 }}>{r.pattern}</Box></>}</OneLine>}
                problem={r.tool.trim() ? undefined : 'Needs a tool name'}
                actions={(
                  <>
                    <Tooltip title="Move up"><span><IconButton aria-label={`Move rule ${i + 1} up`} disabled={pos === 0} onClick={() => raise(i, indices[pos - 1])}><UpIcon sx={{ fontSize: 20 }} /></IconButton></span></Tooltip>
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
        </SettingGroup>
      ))}
      <Box sx={{ px: { xs: 2, sm: 2.5 } }}>
        <Button variant="tonal" startIcon={<AddIcon />} onClick={add}>Add rule</Button>
      </Box>
    </Stack>
  );
}
