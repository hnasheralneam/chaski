import { createTheme, useColorScheme } from '@mui/material/styles';

// Material 3 Expressive: marigold and teal over teal-tinted neutrals, as HCT tones for both schemes.
const light = {
  canvas: '#DCEAE6',
  surface: '#F9FDFB',
  surfaceContainerLow: '#EDF6F3',
  surfaceContainer: '#E4F0EC',
  surfaceContainerHigh: '#DBE8E4',
  surfaceContainerHighest: '#CFDEDA',
  onSurface: '#181D1C',
  onSurfaceVariant: '#3F4947',
  primary: '#7A5900',
  onPrimary: '#FFFFFF',
  primaryContainer: '#FFDEA3',
  onPrimaryContainer: '#4E3800',
  accent: '#FFCA5A',
  onAccent: '#402D00',
  accentDot: '#006A64',
  secondaryContainer: '#B0EDE6',
  onSecondaryContainer: '#00433F',
  tertiary: '#006A64',
  onTertiary: '#FFFFFF',
  error: '#BA1A1A',
  onError: '#FFFFFF',
  errorContainer: '#FFDAD6',
  onErrorContainer: '#93000A',
  outline: '#6F7977',
  outlineVariant: '#CCD7D4',
  inverseSurface: '#2C3131',
  inverseOnSurface: '#EDF2F0',
  // Chart series: the same hues in both schemes, in an order that stays distinct under color blindness.
  series1: '#257DE0',
  series2: '#F47230',
  series3: '#00B894',
  series4: '#F2A600',
  series5: '#EE7FAC',
  series6: '#008A17',
  series7: '#6A4CE2',
};

export type Tokens = typeof light;

const dark: Tokens = {
  canvas: '#07100E',
  surface: '#101A18',
  surfaceContainerLow: '#182421',
  surfaceContainer: '#1D2A27',
  surfaceContainerHigh: '#263431',
  surfaceContainerHighest: '#32413E',
  onSurface: '#DFE3E2',
  onSurfaceVariant: '#BEC9C6',
  primary: '#FFCA5A',
  onPrimary: '#402D00',
  primaryContainer: '#5D4200',
  onPrimaryContainer: '#FFDEA3',
  accent: '#FFCA5A',
  onAccent: '#402D00',
  accentDot: '#006A64',
  secondaryContainer: '#00504B',
  onSecondaryContainer: '#A6F2EA',
  tertiary: '#73D7CE',
  onTertiary: '#003734',
  error: '#FFB4AB',
  onError: '#690005',
  errorContainer: '#93000A',
  onErrorContainer: '#FFDAD6',
  outline: '#899391',
  outlineVariant: '#3F4947',
  inverseSurface: '#DFE3E2',
  inverseOnSurface: '#2C3131',
  series1: '#338CED',
  series2: '#E76624',
  series3: '#00A888',
  series4: '#D28E05',
  series5: '#E24D8B',
  series6: '#0AAC23',
  series7: '#9887EF',
};

export type Scheme = 'light' | 'dark';

/** The built-in colors. Generated themes replace all but the error and chart colors. */
export const chaski: Record<Scheme, Tokens> = { light, dark };

const names = Object.keys(light) as (keyof Tokens)[];
const cssVars = (t: Tokens) => Object.fromEntries(names.map((n) => [`--m3-${n}`, t[n]]));

/** Every color as a CSS variable that follows the active scheme. */
export const m3Tokens = Object.fromEntries(names.map((n) => [n, `var(--m3-${n})`])) as Tokens;

/** A color made translucent, for tints over any surface. */
export const tint = (color: string, percent: number) => `color-mix(in srgb, ${color} ${percent}%, transparent)`;

export const mono = '"Google Sans Code Variable", ui-monospace, "SF Mono", Menlo, Consolas, monospace';
const sans = '"Google Sans Flex Variable", "Roboto", system-ui, sans-serif';

/** Rounded letterforms, for headings and controls. */
export const rounded = { fontVariationSettings: '"ROND" 100' } as const;

/** The M3 Expressive springs, as curves. The spatial ones overshoot, so use them for shape and position only. */
export const motion = {
  fast: '350ms cubic-bezier(0.42, 1.67, 0.21, 0.9)',
  spatial: '500ms cubic-bezier(0.38, 1.21, 0.22, 1)',
  effects: '150ms cubic-bezier(0.31, 0.94, 0.34, 1)',
};

/** A list of separate tiles that together form one rounded block. */
export const segmented = {
  display: 'grid', gridTemplateColumns: 'minmax(0, 1fr)', gap: '2px', borderRadius: '20px', overflow: 'hidden',
  '& > *': { borderRadius: '6px', overflow: 'hidden', bgcolor: m3Tokens.surfaceContainerLow },
} as const;

/** The scheme on screen, with “system” resolved. */
export function useScheme(): Scheme {
  const { mode, systemMode } = useColorScheme();
  return (mode === 'system' ? systemMode : mode) ?? 'light';
}

const palette = (t: Tokens) => ({
  primary: { main: t.primary, contrastText: t.onPrimary },
  secondary: { main: t.tertiary, contrastText: t.onTertiary },
  error: { main: t.error, contrastText: t.onError },
  background: { default: t.canvas, paper: t.surfaceContainer },
  text: { primary: t.onSurface, secondary: t.onSurfaceVariant },
  divider: t.outlineVariant,
});

const hover = (bg: string, ink: string) => `color-mix(in srgb, ${bg} 90%, ${ink})`;
const morph = `border-radius ${motion.fast}, background-color ${motion.effects}, color ${motion.effects}`;

export const createM3Theme = ({ light, dark }: Record<Scheme, Tokens>) => createTheme({
  cssVariables: { colorSchemeSelector: 'data-theme' },
  colorSchemes: { light: { palette: palette(light) }, dark: { palette: palette(dark) } },
  shape: { borderRadius: 4 },
  typography: {
    fontFamily: sans,
    fontSize: 14,
    button: { textTransform: 'none', fontWeight: 600, ...rounded },
    h3: { fontSize: 46, fontWeight: 650, lineHeight: 1.1, letterSpacing: '-0.02em', ...rounded },
    h4: { fontSize: 32, fontWeight: 650, lineHeight: 1.2, letterSpacing: '-0.01em', ...rounded },
    h5: { fontSize: 24, fontWeight: 650, ...rounded },
    h6: { fontSize: 20, fontWeight: 600, ...rounded },
    subtitle1: { fontSize: 16, fontWeight: 600, ...rounded },
    subtitle2: { fontSize: 15, fontWeight: 600, ...rounded },
    body1: { fontSize: 15, lineHeight: 1.6 },
    body2: { fontSize: 14 },
    caption: { fontSize: 12 },
  },
  components: {
    MuiCssBaseline: {
      styleOverrides: {
        ':root': { ...cssVars(light), colorScheme: 'light' },
        '[data-theme="dark"]': { ...cssVars(dark), colorScheme: 'dark' },
        '*': { scrollbarWidth: 'thin', scrollbarColor: `${m3Tokens.surfaceContainerHighest} transparent` },
        '::selection': { backgroundColor: m3Tokens.accent, color: m3Tokens.onAccent },
        '@media (prefers-reduced-motion: reduce)': {
          '*, *::before, *::after': { animationDuration: '0.01ms !important', animationIterationCount: '1 !important', transitionDuration: '0.01ms !important' },
        },
      },
    },
    MuiPaper: { defaultProps: { elevation: 0 }, styleOverrides: { root: { backgroundImage: 'none' } } },
    MuiDialog: { styleOverrides: { paper: { borderRadius: 28, backgroundColor: m3Tokens.surfaceContainerHigh } } },
    MuiDialogTitle: { styleOverrides: { root: { fontSize: 24, fontWeight: 600, paddingTop: 24 } } },
    MuiDrawer: {
      styleOverrides: {
        paper: { backgroundColor: m3Tokens.surfaceContainerLow },
        paperAnchorRight: { '@media (min-width: 600px)': { borderRadius: '28px 0 0 28px' } },
        paperAnchorLeft: { borderRadius: '0 28px 28px 0' },
      },
    },
    MuiMenu: {
      styleOverrides: {
        paper: { borderRadius: 20, backgroundColor: m3Tokens.surfaceContainerHigh, boxShadow: '0 4px 16px rgba(0, 0, 0, .18)' },
        list: { padding: 6 },
      },
    },
    MuiMenuItem: {
      styleOverrides: {
        root: {
          borderRadius: 12, minHeight: 40, paddingInline: 12,
          '&.Mui-selected, &.Mui-selected:hover, &.Mui-selected.Mui-focusVisible': { borderRadius: 16, backgroundColor: m3Tokens.secondaryContainer, color: m3Tokens.onSecondaryContainer, '& .MuiListItemIcon-root, & .MuiListItemText-secondary': { color: 'inherit' } },
        },
      },
    },
    // Buttons are pills that square off while pressed. Fixed radii, unlike 9999px, animate evenly.
    MuiButton: {
      defaultProps: { disableElevation: true },
      styleOverrides: {
        root: { minHeight: 40, paddingInline: 20, borderRadius: 20, transition: morph, '&:active': { borderRadius: 10 } },
        sizeSmall: { minHeight: 34, paddingInline: 14, borderRadius: 17, fontSize: 14, '&:active': { borderRadius: 8 } },
        containedPrimary: {
          backgroundColor: m3Tokens.accent, color: m3Tokens.onAccent,
          '&:hover': { backgroundColor: hover(m3Tokens.accent, m3Tokens.onAccent) },
        },
      },
    },
    MuiIconButton: { styleOverrides: { root: { color: m3Tokens.onSurfaceVariant, borderRadius: 20, transition: morph, '&:active': { borderRadius: 10 } } } },
    MuiFab: {
      styleOverrides: {
        root: { boxShadow: 'none', transition: morph, '&:hover, &:active, &.Mui-focusVisible': { boxShadow: 'none' } },
        primary: { backgroundColor: m3Tokens.accent, color: m3Tokens.onAccent, '&:hover': { backgroundColor: hover(m3Tokens.accent, m3Tokens.onAccent) } },
      },
    },
    // A connected group: the chosen segment becomes a pill.
    MuiToggleButtonGroup: { styleOverrides: { root: { gap: 2 } } },
    MuiToggleButton: {
      styleOverrides: {
        root: {
          minHeight: 40, paddingInline: 16, gap: 8, border: 0, textTransform: 'none', color: m3Tokens.onSurfaceVariant, backgroundColor: m3Tokens.surfaceContainerHigh, transition: morph,
          '&:hover': { backgroundColor: m3Tokens.surfaceContainerHighest },
          '&.MuiToggleButtonGroup-grouped': { margin: 0, border: 0, borderRadius: 8 },
          '&.MuiToggleButtonGroup-firstButton': { borderTopLeftRadius: 20, borderBottomLeftRadius: 20 },
          '&.MuiToggleButtonGroup-lastButton': { borderTopRightRadius: 20, borderBottomRightRadius: 20 },
          '&.Mui-selected, &.Mui-selected:hover': { backgroundColor: m3Tokens.secondaryContainer, color: m3Tokens.onSecondaryContainer },
          '&.MuiToggleButtonGroup-grouped.Mui-selected': { borderRadius: 20 },
        },
      },
    },
    MuiSwitch: {
      styleOverrides: {
        root: { width: 52, height: 32, padding: 0, margin: 8, flexShrink: 0 },
        switchBase: {
          width: 32, height: 32, padding: 0, color: m3Tokens.outline, transition: `transform ${motion.fast}`,
          '& .MuiSwitch-thumb': { transform: 'scale(.67)' },
          '&:active .MuiSwitch-thumb': { transform: 'scale(1.1)' },
          '&.Mui-checked': {
            transform: 'translateX(20px)', color: m3Tokens.onAccent,
            '& .MuiSwitch-thumb': { transform: 'none' },
            '& + .MuiSwitch-track': { opacity: 1, backgroundColor: m3Tokens.accent, borderColor: m3Tokens.accent },
          },
          '&.Mui-disabled + .MuiSwitch-track': { opacity: 0.4 },
          '&.Mui-focusVisible + .MuiSwitch-track': { outline: `2px solid ${m3Tokens.tertiary}`, outlineOffset: 2 },
        },
        thumb: { width: 24, height: 24, boxShadow: 'none', transition: `transform ${motion.fast}` },
        track: { borderRadius: 16, opacity: 1, boxSizing: 'border-box', backgroundColor: m3Tokens.surfaceContainerHighest, border: `2px solid ${m3Tokens.outline}` },
      },
    },
    MuiCheckbox: { styleOverrides: { root: { '&.Mui-checked': { color: m3Tokens.tertiary } } } },
    MuiFormControlLabel: { styleOverrides: { root: { marginLeft: -8, gap: 4 } } },
    MuiInputBase: { styleOverrides: { input: { '&::placeholder': { color: m3Tokens.onSurfaceVariant, opacity: 0.85 } } } },
    MuiOutlinedInput: { styleOverrides: { root: { borderRadius: 14 }, notchedOutline: { borderColor: m3Tokens.outline } } },
    MuiChip: { styleOverrides: { root: { borderRadius: 10 } } },
    MuiTooltip: { styleOverrides: { tooltip: { borderRadius: 10, padding: '6px 12px', fontSize: 12, fontWeight: 500, backgroundColor: m3Tokens.inverseSurface, color: m3Tokens.inverseOnSurface } } },
    MuiSnackbarContent: { styleOverrides: { root: { borderRadius: 16, backgroundColor: m3Tokens.inverseSurface, color: m3Tokens.inverseOnSurface } } },
    MuiTabs: { styleOverrides: { indicator: { height: 4, borderRadius: '4px 4px 0 0' } } },
    MuiListItemButton: {
      styleOverrides: {
        root: {
          borderRadius: 22,
          transition: morph,
          '&:active': { borderRadius: 12 },
          '&.Mui-selected, &.Mui-selected:hover': { backgroundColor: m3Tokens.secondaryContainer, color: m3Tokens.onSecondaryContainer, '& .MuiListItemText-secondary': { color: 'inherit' } },
        },
      },
    },
  },
});
