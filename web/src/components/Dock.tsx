import { useState, type ReactNode } from 'react';
import { Box, ButtonBase, Collapse, IconButton, Stack, Tooltip, Typography } from '@mui/material';
import ChecklistIcon from '@mui/icons-material/ChecklistOutlined';
import JobIcon from '@mui/icons-material/TerminalOutlined';
import AgentIcon from '@mui/icons-material/SmartToyOutlined';
import GoalIcon from '@mui/icons-material/FlagOutlined';
import PauseIcon from '@mui/icons-material/PauseCircleOutlined';
import ResumeIcon from '@mui/icons-material/PlayCircleOutlined';
import ClearIcon from '@mui/icons-material/Close';
import ChevronIcon from '@mui/icons-material/ExpandLess';
import DoneIcon from '@mui/icons-material/CheckCircle';
import StopIcon from '@mui/icons-material/StopCircleOutlined';
import OpenIcon from '@mui/icons-material/ChevronRight';
import { plural } from '../lib/format';
import type { Todo } from '../lib/turns';
import { m3Tokens, mono, motion } from '../theme/m3';
import type { Goal, Job, Session } from '../types';
import { SubagentProgress } from './SubagentStep';

interface PanelProps {
  label: string;
  summary: string;
  Icon: typeof JobIcon;
  /** Buttons at the end of the row. */
  actions?: ReactNode;
  children: ReactNode;
}

function Panel({ label, summary, Icon, actions, children }: PanelProps) {
  const [open, setOpen] = useState(false);
  return (
    <Box component="section" aria-label={label}>
      <Stack direction="row" alignItems="center">
      <ButtonBase onClick={() => setOpen(!open)} aria-expanded={open} sx={{ flex: 1, minWidth: 0, height: 42, gap: 1.25, px: 2, justifyContent: 'flex-start' }}>
        <Icon sx={{ fontSize: 19, color: m3Tokens.tertiary }} />
        <Typography variant="body2" fontWeight={600} sx={{ flexShrink: 0 }}>{label}</Typography>
        <Typography variant="body2" color="text.secondary" noWrap sx={{ flex: 1, minWidth: 0, textAlign: 'left' }}>{summary}</Typography>
        <ChevronIcon sx={{ fontSize: 18, color: 'text.secondary', transform: open ? 'rotate(180deg)' : 'none', transition: `transform ${motion.fast}` }} />
      </ButtonBase>
      {actions && <Box sx={{ flexShrink: 0, pr: 1 }}>{actions}</Box>}
      </Stack>
      <Collapse in={open} unmountOnExit><Box sx={{ maxHeight: 260, overflow: 'auto', px: 2, pb: 1.5 }}>{children}</Box></Collapse>
    </Box>
  );
}

const pulse = { animation: 'pulse 1.4s ease-in-out infinite', '@keyframes pulse': { '50%': { opacity: 0.35 } } };

function Dot({ status }: { status: Todo['status'] }) {
  if (status === 'completed') return <DoneIcon titleAccess="Done" sx={{ fontSize: 16, mt: '2.5px', color: m3Tokens.tertiary }} />;
  const active = status === 'in_progress';
  return (
    <Box role="img" aria-label={active ? 'In progress' : 'To do'} sx={{ width: 16, height: 21, flexShrink: 0, display: 'grid', placeItems: 'center' }}>
      <Box sx={{ width: 12, height: 12, borderRadius: 9, border: `2px solid ${active ? m3Tokens.primary : m3Tokens.outline}`, ...(active && { bgcolor: m3Tokens.primary, ...pulse }) }} />
    </Box>
  );
}

const GOAL_LABEL = { active: 'Goal', paused: 'Goal paused', blocked: 'Goal needs you' };

export function GoalPanel({ goal, onCommand }: { goal?: Goal; onCommand: (command: 'pause' | 'resume' | 'clear') => void }) {
  if (!goal || goal.status === 'done') return null;
  const active = goal.status === 'active';
  const [toggle, ToggleIcon] = active ? (['pause', PauseIcon] as const) : (['resume', ResumeIcon] as const);
  const toggleLabel = active ? 'Pause the goal' : 'Resume the goal';
  return (
    <Panel
      label={GOAL_LABEL[goal.status]}
      summary={goal.note || goal.objective}
      Icon={GoalIcon}
      actions={(
        <>
          <Tooltip title={toggleLabel}><IconButton size="small" aria-label={toggleLabel} onClick={() => onCommand(toggle)}><ToggleIcon sx={{ fontSize: 18 }} /></IconButton></Tooltip>
          <Tooltip title="Clear the goal"><IconButton size="small" aria-label="Clear the goal" onClick={() => onCommand('clear')}><ClearIcon sx={{ fontSize: 18 }} /></IconButton></Tooltip>
        </>
      )}
    >
      <Typography variant="body2" sx={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{goal.objective}</Typography>
      <Typography variant="caption" color="text.secondary">Round {goal.rounds} of {goal.max_rounds}{goal.note && `. ${goal.note}`}</Typography>
    </Panel>
  );
}

export function TodoPanel({ todos }: { todos: Todo[] }) {
  if (todos.length === 0) return null;
  const done = todos.filter((t) => t.status === 'completed').length;
  const active = todos.find((t) => t.status === 'in_progress');
  return (
    <Panel label="Plan" summary={`${done} of ${todos.length} done${active ? `, now: ${active.content}` : ''}`} Icon={ChecklistIcon}>
      <Stack component="ul" spacing={0.75} sx={{ m: 0, p: 0, listStyle: 'none' }}>
        {todos.map((t, i) => (
          <Stack component="li" key={i} direction="row" spacing={1.25}>
            <Dot status={t.status} />
            <Typography variant="body2" color={t.status === 'completed' ? 'text.secondary' : 'text.primary'}>{t.content}</Typography>
          </Stack>
        ))}
      </Stack>
    </Panel>
  );
}

export function JobsPanel({ jobs, onKill }: { jobs: Job[]; onKill: (id: string) => void }) {
  const running = jobs.filter((j) => j.status === 'running');
  if (running.length === 0) return null;
  return (
    <Panel label={plural(running.length, 'background job')} summary={running.map((j) => j.command.split('\n')[0]).join(', ')} Icon={JobIcon}>
      {running.map((j) => (
        <Box key={j.id} sx={{ mb: 1 }}>
          <Stack direction="row" alignItems="center" spacing={1}>
            <Typography noWrap sx={{ flex: 1, minWidth: 0, fontFamily: mono, fontSize: 12.5 }}>{j.command}</Typography>
            <Tooltip title="Stop this job"><IconButton size="small" aria-label={`Stop job ${j.id}`} onClick={() => onKill(j.id)}><StopIcon sx={{ fontSize: 18 }} /></IconButton></Tooltip>
          </Stack>
          {j.output && <Box component="pre" sx={{ m: 0, p: 1, maxHeight: 120, overflow: 'auto', borderRadius: 2, bgcolor: m3Tokens.surface, fontFamily: mono, fontSize: 12, whiteSpace: 'pre-wrap', color: 'text.secondary' }}>{j.output}</Box>}
        </Box>
      ))}
    </Panel>
  );
}

interface AgentsProps {
  agents: Session[];
  onOpen: (id: string) => void;
  onPreload: (id: string) => void;
  onStop: (id: string) => void;
}

export function AgentsPanel({ agents, onOpen, onPreload, onStop }: AgentsProps) {
  const running = agents.filter((a) => a.status !== 'idle');
  if (running.length === 0) return null;
  return (
    <Panel label={`${plural(running.length, 'subagent')} working`} summary={running.map((a) => a.title).join(', ')} Icon={AgentIcon}>
      {running.map((a) => (
        <Stack key={a.id} direction="row" alignItems="center" spacing={1}>
          <ButtonBase onPointerEnter={() => onPreload(a.id)} onFocus={() => onPreload(a.id)} onClick={() => onOpen(a.id)} sx={{ flex: 1, minWidth: 0, height: 32, gap: 0.5, px: 0.5, borderRadius: 2, justifyContent: 'flex-start' }}>
            <Typography variant="body2" noWrap>{a.title}</Typography>
            {a.status === 'waiting' && <Typography variant="caption" color="primary">needs you</Typography>}
            <OpenIcon sx={{ fontSize: 16, color: 'text.secondary' }} />
          </ButtonBase>
          <SubagentProgress agent={a} />
          <Tooltip title="Stop this subagent"><IconButton size="small" aria-label={`Stop ${a.title}`} onClick={() => onStop(a.id)}><StopIcon sx={{ fontSize: 18 }} /></IconButton></Tooltip>
        </Stack>
      ))}
    </Panel>
  );
}
