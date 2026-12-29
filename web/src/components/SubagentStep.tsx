import { createContext, useContext } from 'react';
import { Box, ButtonBase, Stack, Typography } from '@mui/material';
import OpenIcon from '@mui/icons-material/ChevronRight';
import { useNow } from '../hooks/useNow';
import { clockTime, plural } from '../lib/format';
import { m3Tokens, motion } from '../theme/m3';
import type { Session } from '../types';
import { Loader } from './Shapes';
import { ToolStepRow, type ToolStepProps } from './ToolStepRow';

/** The subagents of the session on screen. A context, so that their progress redraws only their own cards. */
export const SubagentsContext = createContext<Session[]>([]);

/** How long a subagent has been working, and how many turns it has taken. */
export function SubagentProgress({ agent }: { agent: Session }) {
  const now = useNow();
  return (
    <Typography component="span" variant="caption" color="text.secondary" sx={{ flexShrink: 0, whiteSpace: 'nowrap', fontVariantNumeric: 'tabular-nums' }}>
      {clockTime(now - Date.parse(agent.created_at))} · {plural(agent.turns ?? 0, 'turn')}
    </Typography>
  );
}

/** A delegated task: a card while its subagent works, in the background too, and an ordinary step otherwise. */
export function SubagentStep(props: ToolStepProps) {
  const { step, onOpenSession, onPreloadSession } = props;
  const agents = useContext(SubagentsContext);
  const id = step.activity.find((a) => a.payload?.session_id)?.payload.session_id;
  const agent = agents.find((a) => a.id === id);
  if (!agent || agent.status === 'idle') return <ToolStepRow {...props} />;

  const waiting = agent.status === 'waiting';
  return (
    <Box sx={{ position: 'relative', pl: 4, py: 0.5 }}>
      <Box aria-hidden sx={{ position: 'absolute', left: 0, top: 6, width: 26, height: 26, display: 'grid', placeItems: 'center', bgcolor: m3Tokens.surface }}>
        <Loader size={26} />
      </Box>
      <ButtonBase
        onPointerEnter={() => onPreloadSession(agent.id)}
        onFocus={() => onPreloadSession(agent.id)}
        onClick={() => onOpenSession(agent.id)}
        title="Open the subagent's transcript"
        sx={{ width: '100%', gap: 1.5, px: 2, py: 1.25, justifyContent: 'flex-start', textAlign: 'left', borderRadius: 5, bgcolor: m3Tokens.surfaceContainerLow, transition: `border-radius ${motion.fast}`, '&:hover, &.Mui-focusVisible': { bgcolor: m3Tokens.surfaceContainerHigh }, '&:active': { borderRadius: '10px' } }}
      >
        <Box sx={{ flex: 1, minWidth: 0 }}>
          <Typography variant="body2" fontWeight={600} noWrap>{agent.title}</Typography>
          <Stack direction="row" spacing={1} alignItems="baseline">
            <Typography component="span" variant="caption" noWrap sx={{ color: waiting ? 'primary.main' : m3Tokens.tertiary }}>
              {waiting ? 'Subagent needs you' : 'Subagent working'}
            </Typography>
            <SubagentProgress agent={agent} />
          </Stack>
        </Box>
        <OpenIcon sx={{ fontSize: 18, color: 'text.secondary' }} />
      </ButtonBase>
    </Box>
  );
}
