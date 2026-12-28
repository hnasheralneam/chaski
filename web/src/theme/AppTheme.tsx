import { useEffect, useMemo, type ReactNode } from 'react';
import { CssBaseline, ThemeProvider, useColorScheme } from '@mui/material';
import { useAppearance, useColors } from './appearance';
import { createM3Theme } from './m3';

function ModeSync() {
  const { mode, setMode } = useColorScheme();
  const desired = useAppearance().mode;
  useEffect(() => {
    if (desired && mode !== desired) setMode(desired);
  }, [desired, mode, setMode]);
  return null;
}

export function AppTheme({ children }: { children: ReactNode }) {
  const colors = useColors();
  const theme = useMemo(() => createM3Theme(colors), [colors]);
  // index.html paints these before any script has loaded.
  useEffect(() => {
    document.documentElement.style.background = 'var(--m3-canvas)';
    try { localStorage.setItem('chaski-canvas', `${colors.light.canvas},${colors.dark.canvas}`); } catch { /* the default shows for a moment */ }
  }, [colors]);
  return <ThemeProvider theme={theme}><CssBaseline /><ModeSync />{children}</ThemeProvider>;
}
