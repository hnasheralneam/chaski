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

interface RuleGroup {
  /** Index of the first rule in this group; used as a stable key while editing. */
  id: number;
  indices: number[];
  action: ApprovalRule['action'];
  pattern: string;
  reason: string;
  tools: string[];
}

const ruleSignature = (r: ApprovalRule) => JSON.stringify([r.action, r.pattern, r.reason]);

function groupRules(rules: ApprovalRule[], pinnedIndices: number[] | null): RuleGroup[] {
  const pinned = pinnedIndices ? new Set(pinnedIndices) : null;
  const groups: RuleGroup[] = [];
  const byKey = new Map<string, RuleGroup>();
  let pinnedGroup: RuleGroup | null = null;

  rules.forEach((r, i) => {
    if (pinned?.has(i)) {
      if (!pinnedGroup) {
        pinnedGroup = { id: i, indices: [], action: r.action, pattern: r.pattern, reason: r.reason, tools: [] };
        groups.push(pinnedGroup);
      }
      pinnedGroup.indices.push(i);
      pinnedGroup.tools.push(r.tool);
      return;
    }
    const key = ruleSignature(r);
    let group = byKey.get(key);
    if (!group) {
      group = { id: i, indices: [], action: r.action, pattern: r.pattern, reason: r.reason, tools: [] };
      byKey.set(key, group);
      groups.push(group);
    }
    group.indices.push(i);
    group.tools.push(r.tool);
  });

  return groups;
}

const formatTools = (tools: string[]) => tools.map((t) => t.trim()).filter(Boolean).join(', ');

/** Rules that decide which tool calls ask first. Rules with the same action, pattern, and reason are shown as one row. */
export function ApprovalRules({ rules, onChange }: { rules: ApprovalRule[]; onChange: (rules: ApprovalRule[]) => void }) {
  // Keep the open row's underlying rule indices pinned so editing its fields does not merge or split it mid-keystroke.
  const [openIndices, setOpenIndices] = useState<number[] | null>(null);
  const [toolsDraft, setToolsDraft] = useState<string | null>(null);

  const groups = groupRules(rules, openIndices);

  const toggle = (g: RuleGroup) => {
    if (openIndices && openIndices[0] === g.indices[0]) {
      setOpenIndices(null);
      setToolsDraft(null);
    } else {
      setOpenIndices(g.indices);
      setToolsDraft(g.tools.join(', '));
    }
  };

  const patchGroup = (g: RuleGroup, change: Partial<Pick<ApprovalRule, 'action' | 'pattern' | 'reason'>>) => {
    const member = new Set(g.indices);
    onChange(rules.map((r, i) => (member.has(i) ? { ...r, ...change } : r)));
  };

  const changeTools = (g: RuleGroup, raw: string) => {
    setToolsDraft(raw);
    const parsed = raw.split(',').map((t) => t.trim()).filter(Boolean);
    const nextTools = parsed.length > 0 ? parsed : [''];
    const insertAt = g.indices[0];
    const member = new Set(g.indices);
    const replacement: ApprovalRule[] = nextTools.map((tool) => ({
      action: g.action,
      tool,
      pattern: g.pattern,
      reason: g.reason,
    }));

    const next: ApprovalRule[] = [];
    let inserted = false;
    rules.forEach((r, i) => {
      if (member.has(i)) {
        if (!inserted && i === insertAt) {
          next.push(...replacement);
          inserted = true;
        }
        return;
      }
      next.push(r);
    });

    const newIndices: number[] = [];
    let cursor = 0;
    rules.forEach((_, i) => {
      if (member.has(i)) {
        if (i === insertAt) {
          for (let k = 0; k < replacement.length; k++) newIndices.push(cursor + k);
          cursor += replacement.length;
        }
        return;
      }
      cursor += 1;
    });

    setOpenIndices(newIndices);
    onChange(next);
  };

  const raiseGroup = (groupIndex: number) => {
    const curr = groups[groupIndex];
    const prev = groups[groupIndex - 1];
    const currSet = new Set(curr.indices);
    const prevFirst = prev.indices[0];
    const moving = curr.indices.map((i) => rules[i]);
    const next: ApprovalRule[] = [];
    let moved = false;

    rules.forEach((r, i) => {
      if (i === prevFirst && !moved) {
        next.push(...moving);
        moved = true;
      }
      if (!currSet.has(i)) next.push(r);
    });

    if (openIndices) {
      const openSet = new Set(openIndices);
      const nextOpen: number[] = [];
      let idx = 0;
      let movedOpen = false;
      rules.forEach((_, i) => {
        if (i === prevFirst && !movedOpen) {
          curr.indices.forEach((ci) => {
            if (openSet.has(ci)) nextOpen.push(idx);
            idx += 1;
          });
          movedOpen = true;
        }
        if (!currSet.has(i)) {
          if (openSet.has(i)) nextOpen.push(idx);
          idx += 1;
        }
      });
      setOpenIndices(nextOpen.length > 0 ? nextOpen : null);
      if (nextOpen.length === 0) setToolsDraft(null);
    }

    onChange(next);
  };

  const removeGroup = (g: RuleGroup) => {
    const member = new Set(g.indices);
    onChange(rules.filter((_, i) => !member.has(i)));
    setOpenIndices(null);
    setToolsDraft(null);
  };

  const add = () => {
    const nextIndex = rules.length;
    onChange([...rules, { action: 'ask', tool: 'execute', pattern: '', reason: '' }]);
    setOpenIndices([nextIndex]);
    setToolsDraft('execute');
  };

  return (
    <SettingGroup>
      {groups.length === 0 && <SettingRow title="No rules" hint="Only MCP tools and changes to Chaski’s own configuration ask first." />}
      {groups.map((g, pos) => {
        const action = ACTIONS[g.action];
        const isOpen = openIndices !== null && openIndices[0] === g.indices[0];
        const toolsLabel = formatTools(g.tools);
        const hasBlankTool = g.tools.some((t) => !t.trim());
        return (
          <ExpandRow
            key={isOpen ? 'open-rule' : `${g.id}-${ruleSignature({ action: g.action, tool: '', pattern: g.pattern, reason: g.reason })}`}
            open={isOpen}
            onToggle={() => toggle(g)}
            leading={<ShapeIcon size={40} tone={action.tone}>{action.icon}</ShapeIcon>}
            title={g.reason || (g.pattern ? 'Matching calls' : 'Every call')}
            hint={<OneLine title={g.pattern || undefined}>{action.label} · {toolsLabel || 'No tool'}{g.pattern && <> · <Box component="span" sx={{ fontFamily: mono, fontSize: 12.5 }}>{g.pattern}</Box></>}</OneLine>}
            problem={hasBlankTool ? 'Needs a tool name' : undefined}
            actions={(
              <>
                <Tooltip title="Move up"><span><IconButton aria-label={`Move rule ${pos + 1} up`} disabled={pos === 0} onClick={() => raiseGroup(pos)}><UpIcon sx={{ fontSize: 20 }} /></IconButton></span></Tooltip>
                <Tooltip title="Remove rule"><IconButton aria-label={`Remove rule ${pos + 1}`} onClick={() => removeGroup(g)}><DeleteIcon sx={{ fontSize: 20 }} /></IconButton></Tooltip>
              </>
            )}
          >
            <Stack spacing={1.5}>
              <Choice aria-label="Action" value={g.action} options={CHOICES} onChange={(next) => patchGroup(g, { action: next })} />
              <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: { xs: '1fr', sm: '1fr 2fr' } }}>
                <TextField
                  variant="filled"
                  size="small"
                  label={g.tools.length > 1 ? 'Tools (comma-separated)' : 'Tool'}
                  value={isOpen && toolsDraft !== null ? toolsDraft : g.tools.join(', ')}
                  onChange={(e) => changeTools(g, e.target.value)}
                />
                <TextField
                  variant="filled"
                  size="small"
                  label="Matches (regular expression)"
                  value={g.pattern}
                  placeholder="Every call"
                  onChange={(e) => patchGroup(g, { pattern: e.target.value })}
                  slotProps={{ input: { sx: { fontFamily: mono } }, inputLabel: { shrink: true } }}
                />
                <TextField
                  variant="filled"
                  size="small"
                  label="Reason shown"
                  value={g.reason}
                  onChange={(e) => patchGroup(g, { reason: e.target.value })}
                  sx={{ gridColumn: '1 / -1' }}
                />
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
