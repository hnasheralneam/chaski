import type { ReactNode } from 'react';
import { Stack, Typography } from '@mui/material';
import { m3Tokens } from '../theme/m3';
import { ShapeIcon } from './Shapes';

interface Props {
  icon: ReactNode;
  title: string;
  children?: ReactNode;
  action?: ReactNode;
  /** Leaves out the tonal card, for a pane that is empty as a whole. */
  plain?: boolean;
}

/** What a page shows while it has nothing to list. */
export function EmptyState({ icon, title, children, action, plain }: Props) {
  return (
    <Stack alignItems="center" sx={{ px: 3, textAlign: 'center', ...(!plain && { py: { xs: 6, md: 9 }, borderRadius: '28px', bgcolor: m3Tokens.surfaceContainerLow }) }}>
      <ShapeIcon size={plain ? 120 : 144}>{icon}</ShapeIcon>
      <Typography component="h2" variant="h5" sx={{ mt: 3 }}>{title}</Typography>
      {children && <Typography color="text.secondary" sx={{ mt: 0.5, maxWidth: 440 }}>{children}</Typography>}
      {action && <Stack sx={{ mt: 3 }}>{action}</Stack>}
    </Stack>
  );
}
