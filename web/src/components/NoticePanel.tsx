import { Box, Button, ButtonBase, Drawer, Popover, Stack, Typography } from '@mui/material';
import ApprovalIcon from '@mui/icons-material/FrontHandOutlined';
import DoneIcon from '@mui/icons-material/CheckCircleOutline';
import { ago } from '../lib/format';
import { m3Tokens } from '../theme/m3';
import type { Notice } from '../types';

interface Props {
  /** The bell that was clicked. Null while closed. */
  anchor: HTMLElement | null;
  isMobile: boolean;
  notices: Notice[];
  onOpen: (n: Notice) => void;
  onReadAll: () => void;
  onClose: () => void;
}

function Row({ notice: n, onClick }: { notice: Notice; onClick: () => void }) {
  const Icon = n.urgent ? ApprovalIcon : DoneIcon;
  return (
    <ButtonBase onClick={onClick} sx={{ width: '100%', px: 1.5, py: 1, gap: 1.5, borderRadius: 4, alignItems: 'flex-start', justifyContent: 'flex-start', textAlign: 'left', '&:hover, &.Mui-focusVisible': { bgcolor: m3Tokens.surfaceContainerHighest } }}>
      <Icon color={n.urgent ? 'primary' : 'inherit'} sx={{ fontSize: 20, mt: 0.25, ...(!n.urgent && { color: 'text.secondary' }) }} />
      <Box sx={{ flex: 1, minWidth: 0 }}>
        <Stack direction="row" alignItems="baseline" spacing={1}>
          <Typography variant="body2" fontWeight={n.read_at ? 450 : 650} noWrap sx={{ flex: 1 }}>{n.title}</Typography>
          <Typography variant="caption" color="text.secondary" sx={{ flexShrink: 0 }}>{ago(n.created_at)}</Typography>
        </Stack>
        <Typography variant="caption" color="text.secondary" component="p" sx={{ display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden', overflowWrap: 'anywhere' }}>{n.body}</Typography>
      </Box>
      <Box {...(!n.read_at && { role: 'img', 'aria-label': 'Unread' })} sx={{ mt: 0.75, width: 10, height: 10, flexShrink: 0, borderRadius: 9, bgcolor: n.read_at ? 'transparent' : m3Tokens.primary }} />
    </ButtonBase>
  );
}

/** Past notifications: beside the bell, or as a sheet from the bottom of a phone. */
export function NoticePanel({ anchor, isMobile, notices, onOpen, onReadAll, onClose }: Props) {
  const content = (
    <>
      <Stack direction="row" alignItems="center" sx={{ pl: 2.5, pr: 1.5, minHeight: 60, flexShrink: 0 }}>
        <Typography component="h2" variant="h6" sx={{ flex: 1 }}>Notifications</Typography>
        {notices.some((n) => !n.read_at) && <Button size="small" onClick={onReadAll}>Mark all as read</Button>}
      </Stack>
      <Box sx={{ overflow: 'auto', px: 1, pb: 1 }}>
        {notices.map((n) => <Row key={n.id} notice={n} onClick={() => onOpen(n)} />)}
        {!notices.length && <Typography variant="body2" color="text.secondary" sx={{ px: 1.5, pb: 1.5 }}>Nothing yet. When Chaski finishes something or needs your approval, it shows up here.</Typography>}
      </Box>
    </>
  );
  const paper = { display: 'flex', flexDirection: 'column', bgcolor: m3Tokens.surfaceContainerHigh } as const;
  if (isMobile) {
    return <Drawer anchor="bottom" open={Boolean(anchor)} onClose={onClose} slotProps={{ paper: { 'aria-label': 'Notifications', sx: { ...paper, maxHeight: '75dvh', borderRadius: '28px 28px 0 0' } } }}>{content}</Drawer>;
  }
  return (
    <Popover
      open={Boolean(anchor)} anchorEl={anchor} onClose={onClose}
      anchorOrigin={{ vertical: 'top', horizontal: 'right' }} transformOrigin={{ vertical: 'top', horizontal: 'left' }}
      slotProps={{ paper: { role: 'dialog', 'aria-label': 'Notifications', sx: { ...paper, width: 400, maxHeight: 'min(560px, 80dvh)', ml: 1, borderRadius: '24px' } } }}
    >
      {content}
    </Popover>
  );
}
