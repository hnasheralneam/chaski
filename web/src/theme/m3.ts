import { createTheme } from '@mui/material/styles';

// Material Design 3 dark scheme: slate neutrals, marigold primary, teal tertiary for live activity.
export const m3Tokens = {
  surface: '#0F1416',
  surfaceContainerLow: '#141A1C',
  surfaceContainer: '#1A2123',
  surfaceContainerHigh: '#232B2E',
  surfaceContainerHighest: '#2F383B',
  onSurface: '#DEE3E5',
  onSurfaceVariant: '#A5B0B4',
  primary: '#F0BF5A',
  onPrimary: '#402D00',
  primaryContainer: '#4A3810',
  onPrimaryContainer: '#FFDEA0',
  tertiary: '#7FD0C8',
  error: '#FFB4AB',
  errorContainer: '#93000A',
  onErrorContainer: '#FFDAD6',
  outline: '#6F7A7E',
  outlineVariant: '#2C3538',
};

export const mono = 'ui-monospace, "JetBrains Mono", "SF Mono", Menlo, Consolas, monospace';

export const m3Theme = createTheme({
  palette: {
    mode: 'dark',
    primary: { main: m3Tokens.primary, contrastText: m3Tokens.onPrimary },
    secondary: { main: m3Tokens.tertiary, contrastText: '#003733' },
    error: { main: m3Tokens.error, contrastText: '#690005' },
    background: { default: m3Tokens.surface, paper: m3Tokens.surfaceContainer },
    text: { primary: m3Tokens.onSurface, secondary: m3Tokens.onSurfaceVariant },
    divider: m3Tokens.outlineVariant,
  },
  shape: { borderRadius: 4 },
  typography: {
    fontFamily: '"Inter", "Roboto", system-ui, sans-serif',
    fontSize: 14,
    button: { textTransform: 'none', fontWeight: 600 },
    h6: { fontSize: 18, fontWeight: 600 },
    subtitle1: { fontSize: 15, fontWeight: 600 },
    subtitle2: { fontSize: 13, fontWeight: 600 },
    body1: { fontSize: 15, lineHeight: 1.6 },
    body2: { fontSize: 14 },
    caption: { fontSize: 12 },
  },
  components: {
    MuiCssBaseline: {
      styleOverrides: {
        '*': { scrollbarWidth: 'thin', scrollbarColor: `${m3Tokens.surfaceContainerHighest} transparent` },
        '@media (prefers-reduced-motion: reduce)': {
          '*, *::before, *::after': { animationDuration: '0.01ms !important', transitionDuration: '0.01ms !important' },
        },
      },
    },
    MuiPaper: { defaultProps: { elevation: 0 }, styleOverrides: { root: { backgroundImage: 'none' } } },
    MuiDialog: { styleOverrides: { paper: { borderRadius: 24, backgroundColor: m3Tokens.surfaceContainerHigh } } },
    MuiMenu: { styleOverrides: { paper: { borderRadius: 12, backgroundColor: m3Tokens.surfaceContainerHigh } } },
    MuiButton: { defaultProps: { disableElevation: true }, styleOverrides: { root: { borderRadius: 9999 } } },
    MuiChip: { styleOverrides: { root: { borderRadius: 8 } } },
    MuiListItemButton: {
      styleOverrides: {
        root: {
          borderRadius: 9999,
          '&.Mui-selected, &.Mui-selected:hover': {
            backgroundColor: m3Tokens.primaryContainer,
            color: m3Tokens.onPrimaryContainer,
          },
        },
      },
    },
  },
});
