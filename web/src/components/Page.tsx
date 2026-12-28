import type { ReactNode } from 'react';
import { Box, Stack, Typography } from '@mui/material';

/** A scrolling page with a title row, as every view outside chat uses. */
export function Page({ title, actions, width = 880, children }: { title: string; actions?: ReactNode; width?: number; children: ReactNode }) {
  return (
    <Box sx={{ flex: 1, minHeight: 0, overflow: 'auto', px: { xs: 2, md: 4 }, pb: 5 }}>
      <Box sx={{ maxWidth: width, mx: 'auto' }}>
        <Stack direction="row" alignItems="center" spacing={1} sx={{ minHeight: { xs: 76, md: 100 } }}>
          <Typography component="h1" variant="h4" sx={{ flex: 1 }}>{title}</Typography>
          {actions}
        </Stack>
        {children}
      </Box>
    </Box>
  );
}
