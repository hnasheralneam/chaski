import { useState, type ReactNode } from 'react';
import { Button, ListItemText, Menu, MenuItem, Tooltip } from '@mui/material';
import FolderIcon from '@mui/icons-material/FolderOutlined';
import EffortIcon from '@mui/icons-material/PsychologyOutlined';
import AskIcon from '@mui/icons-material/ShieldOutlined';
import FullIcon from '@mui/icons-material/GppMaybeOutlined';
import ModelIcon from '@mui/icons-material/MemoryOutlined';
import { m3Tokens } from '../theme/m3';
import type { ApprovalMode } from '../types';
import { FolderPicker } from './FolderPicker';

export interface Options {
  model_alias: string;
  effort: string;
  approval: ApprovalMode;
  workspace_path: string;
}

interface Choice { value: string; label: string; hint?: string }

const EFFORTS: Choice[] = [
  { value: '', label: 'Auto', hint: 'The model decides' },
  { value: 'none', label: 'Off', hint: 'Fastest answers' },
  { value: 'low', label: 'Low' },
  { value: 'medium', label: 'Medium' },
  { value: 'high', label: 'High' },
  { value: 'max', label: 'Max', hint: 'Slowest, for the hardest work' },
];

/** The offered level closest to the wanted one, as the server picks it: more thinking when two are as close. */
function nearestEffort(want: string, offered: Choice[]): string {
  const at = EFFORTS.findIndex((e) => e.value === want);
  const distance = (c: Choice) => Math.abs(EFFORTS.indexOf(c) - at);
  return offered.filter((c) => c.value).reduce<Choice | undefined>((best, c) => (!best || distance(c) <= distance(best) ? c : best), undefined)?.value ?? '';
}

const APPROVALS: Choice[] = [
  { value: 'ask', label: 'Ask first', hint: 'Commits, deletions, secrets and more need your approval' },
  { value: 'full', label: 'Full access', hint: 'Nothing is asked; rules that deny still apply' },
];

function Picker({ name, icon, prefix = '', value, choices, warn, onPick }: { name: string; icon: ReactNode; prefix?: string; value: string; choices: Choice[]; warn?: boolean; onPick: (v: string) => void }) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const current = choices.find((c) => c.value === value);
  return (
    <>
      <Tooltip title={name}>
        <Button
          size="small" color="inherit" startIcon={icon} aria-haspopup="menu" aria-label={`${name}: ${current?.label ?? value}`} onClick={(e) => setAnchor(e.currentTarget)}
          sx={{ minWidth: 0, px: 1, fontWeight: 500, fontSize: 13, color: warn ? 'primary.main' : 'text.secondary', whiteSpace: 'nowrap', '& .MuiButton-startIcon': { mr: { xs: 0, md: 0.5 } }, '& .MuiButton-startIcon svg': { fontSize: 17 }, '& .label': { display: { xs: 'none', md: 'inline' } } }}
        >
          <span className="label">{prefix}{current?.label ?? value}</span>
        </Button>
      </Tooltip>
      <Menu anchorEl={anchor} open={Boolean(anchor)} onClose={() => setAnchor(null)} anchorOrigin={{ vertical: 'top', horizontal: 'left' }} transformOrigin={{ vertical: 'bottom', horizontal: 'left' }}>
        {choices.map((c) => (
          <MenuItem key={c.value} selected={c.value === value} onClick={() => { setAnchor(null); onPick(c.value); }} sx={{ maxWidth: 320 }}>
            <ListItemText primary={c.label} secondary={c.hint} slotProps={{ primary: { variant: 'body2' }, secondary: { variant: 'caption', sx: { whiteSpace: 'normal', color: m3Tokens.onSurfaceVariant } } }} />
          </MenuItem>
        ))}
      </Menu>
    </>
  );
}

interface Props {
  options: Options;
  models: string[];
  modelLabels?: Record<string, string>;
  /** Efforts the chosen model accepts, when it is known to accept only some. */
  effortLevels?: string[] | null;
  /** Folders of recent sessions. A session's folder is fixed, so the picker only shows before the first message. */
  folders?: string[];
  onChange: (change: Partial<Options>) => void;
}

export function SessionOptions({ options, models, modelLabels = {}, effortLevels, folders, onChange }: Props) {
  const [browsing, setBrowsing] = useState(false);
  const known = [...new Set([options.workspace_path, ...(folders ?? [])])].filter(Boolean).slice(0, 8);
  const efforts = effortLevels ? EFFORTS.filter((e) => !e.value || effortLevels.includes(e.value)) : EFFORTS;
  const effort = efforts.some((e) => e.value === options.effort) ? options.effort : nearestEffort(options.effort, efforts);
  const currentModelLabel = modelLabels[options.model_alias] ?? options.model_alias;
  const modelChoices = models.map((m) => ({ value: m, label: modelLabels[m] ?? m }));
  const selectedModel = modelChoices.find((c) => c.label === currentModelLabel)?.value ?? options.model_alias;
  if (!modelChoices.some((c) => c.value === selectedModel) && selectedModel) {
    modelChoices.unshift({ value: selectedModel, label: currentModelLabel });
  }
  return (
    <>
      {folders && (
        <Picker
          name="Project folder" icon={<FolderIcon />} value={options.workspace_path}
          choices={[...known.map((p) => ({ value: p, label: p.split('/').pop() || p, hint: p })), { value: '…', label: 'Choose another folder…' }]}
          onPick={(p) => (p === '…' ? setBrowsing(true) : onChange({ workspace_path: p }))}
        />
      )}
      <Picker name="Model" icon={<ModelIcon />} value={selectedModel} choices={modelChoices} onPick={(model_alias) => onChange({ model_alias })} />
      <Picker name="Thinking" icon={<EffortIcon />} prefix="Thinking: " value={effort} choices={efforts} onPick={(v) => onChange({ effort: v })} />
      <Picker name="Permissions" icon={options.approval === 'full' ? <FullIcon /> : <AskIcon />} warn={options.approval === 'full'} value={options.approval} choices={APPROVALS} onPick={(v) => onChange({ approval: v as ApprovalMode })} />
      <FolderPicker open={browsing} initial={options.workspace_path} onClose={() => setBrowsing(false)} onPick={(workspace_path) => { setBrowsing(false); onChange({ workspace_path }); }} />
    </>
  );
}
