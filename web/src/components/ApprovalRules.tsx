import { Box, Button, IconButton, MenuItem, Stack, TextField, Tooltip, Typography } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import UpIcon from '@mui/icons-material/ArrowUpward';
import type { ApprovalRule } from '../lib/settings';
import { m3Tokens, mono } from '../theme/m3';

export function ApprovalRules({ rules, onChange }: { rules: ApprovalRule[]; onChange: (rules: ApprovalRule[]) => void }) {
  const patch = (index: number, change: Partial<ApprovalRule>) => onChange(rules.map((r, i) => (i === index ? { ...r, ...change } : r)));
  const raise = (i: number) => onChange([...rules.slice(0, i - 1), rules[i], rules[i - 1], ...rules.slice(i + 1)]);
  return (
    <Stack spacing={1.5}>
      {rules.length === 0 && <Typography variant="body2" color="text.secondary">Without rules, only MCP tools and changes to Chaski’s own configuration ask first.</Typography>}
      {rules.map((r, i) => (
        <Box key={i} sx={{ display: 'grid', gap: 1.25, alignItems: 'center', gridTemplateColumns: { xs: '1fr 1fr', md: '96px 116px 1fr 1fr 72px' }, pb: { xs: 2, md: 0 }, borderBottom: { xs: `1px solid ${m3Tokens.outlineVariant}`, md: 0 } }}>
          <TextField select size="small" label="Action" value={r.action} onChange={(e) => patch(i, { action: e.target.value as ApprovalRule['action'] })}>
            <MenuItem value="ask">Ask</MenuItem><MenuItem value="deny">Deny</MenuItem><MenuItem value="allow">Allow</MenuItem>
          </TextField>
          <TextField size="small" label="Tool" value={r.tool} onChange={(e) => patch(i, { tool: e.target.value })} />
          <TextField size="small" label="Matches (regular expression)" value={r.pattern} placeholder="Every call" onChange={(e) => patch(i, { pattern: e.target.value })} slotProps={{ input: { sx: { fontFamily: mono, fontSize: 12.5 } }, inputLabel: { shrink: true } }} sx={{ gridColumn: { xs: '1 / -1', md: 'auto' } }} />
          <TextField size="small" label="Reason shown" value={r.reason} onChange={(e) => patch(i, { reason: e.target.value })} sx={{ gridColumn: { xs: '1 / -1', md: 'auto' } }} />
          <Stack direction="row">
            <Tooltip title="Move up"><span><IconButton size="small" aria-label="Move rule up" disabled={i === 0} onClick={() => raise(i)}><UpIcon sx={{ fontSize: 17 }} /></IconButton></span></Tooltip>
            <Tooltip title="Remove rule"><IconButton size="small" aria-label="Remove rule" onClick={() => onChange(rules.filter((_, j) => j !== i))}><DeleteIcon sx={{ fontSize: 18 }} /></IconButton></Tooltip>
          </Stack>
        </Box>
      ))}
      <Button size="small" startIcon={<AddIcon />} sx={{ alignSelf: 'flex-start' }} onClick={() => onChange([...rules, { action: 'ask', tool: 'execute', pattern: '', reason: '' }])}>Add rule</Button>
    </Stack>
  );
}
