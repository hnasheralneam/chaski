import type { ReactNode } from 'react';
import { Box, ButtonBase, Stack, Typography } from '@mui/material';
import ApprovalIcon from '@mui/icons-material/FrontHandOutlined';
import FolderIcon from '@mui/icons-material/FolderOutlined';
import { ago } from '../lib/format';
import { isWorking, folderName, recentProjects } from '../lib/projects';
import { m3Tokens, rounded } from '../theme/m3';
import type { PendingApproval, Session } from '../types';
import { Loader } from './Shapes';

interface Props {
  sessions: Session[];
  approvals: PendingApproval[];
  /** The folder the next session will work in. */
  folder: string;
  onOpen: (id: string) => void;
  onFolder: (path: string) => void;
}

function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Box component="section" aria-label={title} sx={{ p: 1, borderRadius: 6, bgcolor: m3Tokens.surfaceContainerLow, color: m3Tokens.onSurface }}>
      <Typography component="h2" sx={{ px: 1.5, pt: 0.5, pb: 0.75, fontSize: 13, fontWeight: 600, color: 'text.secondary', ...rounded }}>{title}</Typography>
      {children}
    </Box>
  );
}

function Row({ icon, title, detail, end, onClick }: { icon: ReactNode; title: string; detail?: string; end?: string; onClick: () => void }) {
  return (
    <ButtonBase onClick={onClick} sx={{ width: '100%', minHeight: 48, px: 1.5, py: 0.75, gap: 1.5, borderRadius: 4, justifyContent: 'flex-start', textAlign: 'left', '&:hover, &.Mui-focusVisible': { bgcolor: m3Tokens.surfaceContainerHigh } }}>
      {icon}
      <Box sx={{ flex: 1, minWidth: 0 }}>
        <Typography variant="body2" fontWeight={550} noWrap>{title}</Typography>
        {detail && <Typography variant="caption" color="text.secondary" noWrap component="p">{detail}</Typography>}
      </Box>
      {end && <Typography variant="caption" color="text.secondary" sx={{ flexShrink: 0 }}>{end}</Typography>}
    </ButtonBase>
  );
}

/** What is going on, below the start page's composer: requests, running sessions, and projects to start in. */
export function StartOverview({ sessions, approvals, folder, onOpen, onFolder }: Props) {
  const asking = new Set(approvals.map((a) => a.root_id));
  const running = sessions.filter((s) => isWorking(s) && !asking.has(s.id));
  const projects = recentProjects(sessions);
  if (!approvals.length && !running.length && projects.length < 2) return null;

  return (
    <Stack spacing={1.5} sx={{ width: '100%', maxWidth: 848, mx: 'auto', px: { xs: 1.5, md: 3 }, pb: 3 }}>
      {approvals.length > 0 && (
        <Group title="Waiting for you">
          {approvals.map((a) => <Row key={a.id} icon={<ApprovalIcon color="primary" sx={{ fontSize: 20 }} />} title={a.title} detail={a.credential ? `Needs a credential: ${a.credential.name}` : a.questions?.length ? (a.subject ? `${a.reason} (${a.subject})` : a.reason) : `${a.reason || `Allow ${a.tool}?`}: ${(a.subject || a.tool).split('\n')[0]}`} end={ago(a.created_at)} onClick={() => onOpen(a.root_id)} />)}
        </Group>
      )}
      {running.length > 0 && (
        <Group title="Running now">
          {running.map((s) => <Row key={s.id} icon={<Loader size={20} />} title={s.title} detail={folderName(s.workspace_path)} onClick={() => onOpen(s.id)} />)}
        </Group>
      )}
      {projects.length > 1 && (
        <Group title="Recent projects">
          <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr' }, gap: 0.5 }}>
            {projects.map((p) => (
              <ButtonBase
                key={p.path} aria-pressed={p.path === folder} title={p.path} onClick={() => onFolder(p.path)}
                sx={{ minWidth: 0, minHeight: 48, px: 1.5, py: 0.75, gap: 1.5, borderRadius: 4, justifyContent: 'flex-start', textAlign: 'left', '&:hover, &.Mui-focusVisible': { bgcolor: m3Tokens.surfaceContainerHigh }, '&[aria-pressed=true]': { bgcolor: m3Tokens.secondaryContainer, color: m3Tokens.onSecondaryContainer } }}
              >
                <FolderIcon sx={{ fontSize: 20 }} />
                <Box sx={{ minWidth: 0 }}>
                  <Typography variant="body2" fontWeight={550} noWrap>{p.name}</Typography>
                  <Typography variant="caption" component="p" noWrap sx={{ opacity: 0.8 }}>{p.sessions} {p.sessions === 1 ? 'session' : 'sessions'}, {ago(p.last)}</Typography>
                </Box>
              </ButtonBase>
            ))}
          </Box>
        </Group>
      )}
    </Stack>
  );
}
