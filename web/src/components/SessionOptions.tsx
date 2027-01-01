import ComputerIcon from '@mui/icons-material/ComputerOutlined';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { ListItemText, Menu, MenuItem, Tooltip } from '@mui/material';
import FolderIcon from '@mui/icons-material/FolderOutlined';
import FolderOpenIcon from '@mui/icons-material/FolderOpenOutlined';
import EffortIcon from '@mui/icons-material/PsychologyOutlined';
import PlanIcon from '@mui/icons-material/AssignmentOutlined';
import AskIcon from '@mui/icons-material/ShieldOutlined';
import FullIcon from '@mui/icons-material/GppMaybeOutlined';
import { m3Tokens } from '../theme/m3';
import type { ApprovalMode, ConnectedDevice } from '../types';
import { api } from '../api';
import { ConnectComputerDialog, thisSystem } from './ConnectComputerDialog';
import { FolderPicker } from './FolderPicker';
import { ModelPicker } from './ModelPicker';
import { PickerButton } from './PickerButton';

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
  { value: 'ask', label: 'Ask first', hint: 'Workspace edits run automatically; pushes, deletions, secrets and more ask first' },
  { value: 'plan', label: 'Plan mode', hint: 'Read-only exploration; writes and commands stay off until you approve a plan' },
  { value: 'full', label: 'Full access', hint: 'Nothing is asked; rules that deny still apply' },
];

function Picker({ name, icon, prefix = '', value, choices, warn, yields, onPick }: { name: string; icon: ReactNode; prefix?: string; value: string; choices: Choice[]; warn?: boolean; yields?: 'first' | 'last'; onPick: (v: string) => void }) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const current = choices.find((c) => c.value === value);
  return (
    <>
      <PickerButton name={name} icon={icon} prefix={prefix} label={current?.label ?? value} popup="menu" warn={warn} yields={yields} onOpen={setAnchor} />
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

interface Computer { id: string; name: string; machine: string; trusted?: boolean }

function ComputerAccess({ sessionId, offerApp }: { sessionId: string; offerApp: boolean }) {
  // Null until the first answer, so that the offer does not flash by.
  const [computers, setComputers] = useState<Computer[] | null>(null);
  const [connecting, setConnecting] = useState(false);
  const [pending, setPending] = useState('');
  const [error, setError] = useState('');
  const [refreshTick, setRefreshTick] = useState(0);
  const url = '/api/sessions/' + encodeURIComponent(sessionId) + '/devices';
  useEffect(() => {
    const controller = new AbortController();
    let disposed = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    async function refresh() {
      try {
        const response = await fetch(url, { signal: controller.signal });
        const next = response.ok ? await response.json() : [];
        if (!disposed && !controller.signal.aborted) setComputers(next);
      } catch {
        if (!disposed && !controller.signal.aborted) setComputers([]);
      } finally {
        // Schedule only after completion so a slow response cannot overwrite
        // a newer poll (or a just-completed access change).
        if (!disposed && !controller.signal.aborted) {
          timer = setTimeout(() => void refresh(), 3000);
        }
      }
    }
    const onFocus = () => setRefreshTick((t) => t + 1);
    window.addEventListener('focus', onFocus);
    void refresh();
    return () => {
      disposed = true;
      window.removeEventListener('focus', onFocus);
      controller.abort();
      if (timer !== undefined) clearTimeout(timer);
    };
  }, [url, pending, refreshTick]);

  async function toggle(id: string) {
    const computer = computers?.find((c) => c.id === id);
    if (!computer || pending) return;
    setError('');
    setPending(id);
    try {
      const response = await fetch(url + '/' + id + '?enable=' + !computer.machine, {
        method: 'POST', headers: { 'X-Chaski-Device': '1' },
      });
      if (!response.ok) throw new Error((await response.text()).trim() || 'Computer unavailable');
      setComputers(await response.json());
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Computer unavailable');
    } finally {
      setPending('');
    }
  }

  if (!computers?.length) {
    if (!computers || !offerApp || !thisSystem()) return null;
    return <>
      <PickerButton yields="first" name="Computer access" icon={<ComputerIcon />} label="Connect a computer" popup="dialog" onOpen={() => setConnecting(true)} />
      <ConnectComputerDialog open={connecting} onClose={() => { setConnecting(false); setRefreshTick((t) => t + 1); }} />
    </>;
  }
  const active = computers.filter((c) => c.machine);
  const label = pending ? 'Checking computer…' : active.map((c) => c.name).join(', ') || 'Computer access';
  const picker = (
    <Picker yields="first" name="Computer access" icon={<ComputerIcon />} warn={Boolean(error)} value={label}
      choices={computers.map((c) => ({
        value: c.id,
        label: c.name,
        hint: c.machine
          ? (c.trusted ? 'Auto-approved · Click to turn off for this chat' : 'Enabled · Click to turn off for this chat')
          : (c.trusted ? 'Click to enable for this chat' : 'Approve once to always allow in your chats'),
      }))}
      onPick={(id) => void toggle(id)} />
  );
  return error ? <Tooltip title={error} open arrow><span role="alert">{picker}</span></Tooltip> : picker;
}

interface Props {
  sessionId?: string | null;
  /** Offers the desktop app while no computer is connected. */
  offerComputerApp?: boolean;
  /** Connected desktop apps that support opening folders directly on the user's computer. */
  folderDevices?: ConnectedDevice[];
  onPickComputerFolder?: (deviceId: string) => void;
  options: Options;
  models: string[];
  modelLabels?: Record<string, string>;
  /** The endpoint behind each model, once there are several. */
  modelHints?: Record<string, string>;
  /** Efforts the chosen model accepts, when it is known to accept only some. */
  effortLevels?: string[] | null;
  /** Folders of recent sessions. A session's folder is fixed, so the picker only shows before the first message. */
  folders?: string[];
  onChange: (change: Partial<Options>) => void;
}

export function SessionOptions({ sessionId, offerComputerApp = false, folderDevices = [], onPickComputerFolder, options, models, modelLabels = {}, modelHints = {}, effortLevels, folders, onChange }: Props) {
  const [browsing, setBrowsing] = useState(false);
  const pickingRef = useRef(false);
  const chooseFolder = async () => {
    if (pickingRef.current) return;
    pickingRef.current = true;
    try {
      const res = await api.pickFolder(options.workspace_path);
      if (res.available) {
        if (!res.cancelled && res.path) onChange({ workspace_path: res.path });
        return;
      }
    } catch {
      // Fall back below.
    } finally {
      pickingRef.current = false;
    }
    if (folderDevices.length === 1 && onPickComputerFolder) {
      onPickComputerFolder(folderDevices[0].id);
      return;
    }
    setBrowsing(true);
  };
  const known = [...new Set([options.workspace_path, ...(folders ?? [])])].filter(Boolean).slice(0, 8);
  const efforts = effortLevels ? EFFORTS.filter((e) => !e.value || effortLevels.includes(e.value)) : EFFORTS;
  const effort = efforts.some((e) => e.value === options.effort) ? options.effort : nearestEffort(options.effort, efforts);
  const currentModelLabel = modelLabels[options.model_alias] ?? options.model_alias;
  const modelChoices = models.map((m) => ({ value: m, label: modelLabels[m] ?? m, hint: modelHints[m] }));
  const selectedModel = modelChoices.find((c) => c.label === currentModelLabel)?.value ?? options.model_alias;
  if (!modelChoices.some((c) => c.value === selectedModel) && selectedModel) {
    modelChoices.unshift({ value: selectedModel, label: currentModelLabel, hint: modelHints[selectedModel] });
  }
  const computerChoices: Choice[] = onPickComputerFolder
    ? folderDevices.map((d) => ({ value: `computer:${d.id}`, label: `Open folder on ${d.name}…`, hint: 'Your computer (separate from the server)' }))
    : [];
  return (
    <>
      {folders && (
        <Picker
          name="Project folder" icon={computerChoices.length > 0 ? <FolderOpenIcon /> : <FolderIcon />} value={options.workspace_path}
          choices={[
            ...computerChoices,
            ...known.map((p) => ({ value: p, label: p.split('/').pop() || p, hint: `Server · ${p}` })),
            { value: '…', label: 'Choose server folder…', hint: 'On the Chaski server, not this computer' },
          ]}
          onPick={(p) => {
            if (p.startsWith('computer:') && onPickComputerFolder) onPickComputerFolder(p.slice('computer:'.length));
            else if (p === '…') void chooseFolder();
            else onChange({ workspace_path: p });
          }}
        />
      )}
      <ModelPicker value={selectedModel} choices={modelChoices} onPick={(model_alias) => onChange({ model_alias })} />
      <Picker yields="last" name="Thinking" icon={<EffortIcon />} prefix="Thinking: " value={effort} choices={efforts} onPick={(v) => onChange({ effort: v })} />
      <Picker yields="last" name="Permissions" icon={options.approval === 'full' ? <FullIcon /> : options.approval === 'plan' ? <PlanIcon /> : <AskIcon />} warn={options.approval === 'full'} value={options.approval} choices={APPROVALS} onPick={(v) => onChange({ approval: v as ApprovalMode })} />
      {sessionId && <ComputerAccess key={sessionId} sessionId={sessionId} offerApp={offerComputerApp} />}
      <FolderPicker open={browsing} initial={options.workspace_path} onClose={() => setBrowsing(false)} onPick={(workspace_path) => { setBrowsing(false); onChange({ workspace_path }); }} />
    </>
  );
}
