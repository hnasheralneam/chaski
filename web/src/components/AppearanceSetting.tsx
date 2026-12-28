import { useEffect, useState, type ReactNode } from 'react';
import { Box, Button, ButtonBase, FormControlLabel, Stack, Switch, ToggleButton, ToggleButtonGroup, Tooltip, Typography } from '@mui/material';
import { useColorScheme } from '@mui/material/styles';
import SystemIcon from '@mui/icons-material/BrightnessAutoOutlined';
import LightIcon from '@mui/icons-material/LightModeOutlined';
import DarkIcon from '@mui/icons-material/DarkModeOutlined';
import CheckIcon from '@mui/icons-material/Check';
import DiceIcon from '@mui/icons-material/CasinoOutlined';
import PictureIcon from '@mui/icons-material/WallpaperOutlined';
import DeviceIcon from '@mui/icons-material/ComputerOutlined';
import CustomIcon from '@mui/icons-material/ColorizeOutlined';
import type { PluginSummary } from '../types';
import { hideable } from './NavRail';
import { BASE_COLOR, setAppearance, sourceColor, useAppearance, useSystemColor, type BackdropSource } from '../theme/appearance';
import { chaski, m3Tokens, motion, useScheme } from '../theme/m3';
import { generate, randomColor, STYLES } from '../theme/palettes';

const MODES = [
  { mode: 'system' as const, label: 'System', Icon: SystemIcon },
  { mode: 'light' as const, label: 'Light', Icon: LightIcon },
  { mode: 'dark' as const, label: 'Dark', Icon: DarkIcon },
];

const COLORS: [string, string][] = [
  ['Red', '#D8433B'], ['Orange', '#E8772E'], ['Yellow', '#E3B505'], ['Lime', '#8DB600'], ['Green', '#2E9E4F'], ['Teal', '#00998C'],
  ['Sky', '#1C9BD8'], ['Blue', '#3A6BE8'], ['Indigo', '#5B4FD6'], ['Purple', '#9446D2'], ['Pink', '#DB3F94'], ['Brown', '#8A5A3C'],
];

const BACKDROPS: { value: BackdropSource; label: string }[] = [
  { value: 'off', label: 'None' }, { value: 'bing', label: 'Bing' }, { value: 'nasa', label: 'NASA' }, { value: 'any', label: 'Both' },
];

type PreviewStyle = (typeof STYLES)[number] & { colors: [string, string, string] };

/** Three colors in one circle, like Android's palette previews. */
function Preview({ colors: [top, left, right], size }: { colors: [string, string, string]; size: number }) {
  return (
    <svg viewBox="0 0 40 40" width={size} height={size} aria-hidden style={{ display: 'block', borderRadius: '50%' }}>
      <path d="M0 0H40V20H0Z" fill={top} /><path d="M0 20H20V40H0Z" fill={left} /><path d="M20 20H40V40H20Z" fill={right} />
    </svg>
  );
}

const ring = (on: boolean) => ({ outline: `3px solid ${on ? m3Tokens.primary : 'transparent'}`, outlineOffset: '2px', transition: `border-radius ${motion.fast}`, '&.Mui-focusVisible': { outlineColor: m3Tokens.onSurface } });

function Swatch({ label, on, color, onClick, children }: { label: string; on: boolean; color?: string; onClick: () => void; children?: ReactNode }) {
  return (
    <Tooltip title={label}>
      <ButtonBase aria-label={label} aria-pressed={on} onClick={onClick} sx={{ width: 44, height: 44, borderRadius: on ? '14px' : '22px', overflow: 'hidden', bgcolor: color, color: '#fff', ...ring(on) }}>
        {children ?? (on && <CheckIcon sx={{ fontSize: 20, filter: 'drop-shadow(0 0 2px rgba(0,0,0,.7))' }} />)}
      </ButtonBase>
    </Tooltip>
  );
}

function Row({ title, hint, children }: { title: string; hint?: string; children: ReactNode }) {
  return (
    <Box role="group" aria-label={title} sx={{ mt: 3 }}>
      <Typography variant="body2" fontWeight={600}>{title}</Typography>
      {hint && <Typography variant="caption" color="text.secondary">{hint}</Typography>}
      <Box sx={{ mt: 1.25 }}>{children}</Box>
    </Box>
  );
}

/** Applies at once and syncs across browsers and devices via the server. */
export function AppearanceSetting({ plugins }: { plugins: PluginSummary[] }) {
  const { mode, setMode } = useColorScheme();
  const scheme = useScheme();
  const a = useAppearance();
  const systemColor = useSystemColor();
  const source = sourceColor(a);
  const custom = source !== null && a.color !== 'picture' && a.color !== 'system' && !COLORS.some(([, c]) => c === a.color);
  // The style previews are generated when the color maths has loaded, which most browsers never need.
  const [previews, setPreviews] = useState<PreviewStyle[]>([]);
  useEffect(() => {
    let live = true;
    void Promise.all(STYLES.map(async (s) => {
      const c = (await generate(source ?? BASE_COLOR, s.id))[scheme];
      return { ...s, colors: [c.accent, c.secondaryContainer, c.tertiary] as [string, string, string] };
    })).then((list) => { if (live) setPreviews(list); }).catch(() => { /* the styles stay out until generation works */ });
    return () => { live = false; };
  }, [source, scheme]);

  const styles = (group: 'one' | 'many') => (
    <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 1, maxWidth: 480 }}>
      {previews.filter((s) => s.group === group).map((s) => {
        const on = source !== null && a.style === s.id;
        return (
          <ButtonBase key={s.id} aria-pressed={on} onClick={() => setAppearance({ style: s.id, ...(source === null && { color: BASE_COLOR }) })}
            sx={{ flexDirection: 'column', gap: 1, py: 1.5, borderRadius: on ? '28px' : '16px', bgcolor: on ? m3Tokens.secondaryContainer : m3Tokens.surfaceContainerHigh, color: on ? m3Tokens.onSecondaryContainer : m3Tokens.onSurfaceVariant, transition: `border-radius ${motion.fast}`, '&:hover': { bgcolor: on ? m3Tokens.secondaryContainer : m3Tokens.surfaceContainerHighest }, '&.Mui-focusVisible': { outline: `3px solid ${m3Tokens.primary}` } }}>
            <Preview colors={s.colors} size={48} />
            <Typography variant="caption" fontWeight={600}>{s.label}</Typography>
          </ButtonBase>
        );
      })}
    </Box>
  );

  const surprise = () => {
    const others = STYLES.filter((s) => s.id !== 'mono' && s.id !== a.style);
    void randomColor().then((color) => setAppearance({ color, style: others[Math.floor(Math.random() * others.length)].id }));
  };
  const original = chaski[scheme];

  return (
    <>
      <Stack direction="row" flexWrap="wrap" justifyContent="space-between" gap={1.5}>
        <ToggleButtonGroup exclusive value={mode ?? 'system'} onChange={(_, v) => { if (v) { setMode(v); setAppearance({ mode: v }); } }} aria-label="Theme">
          {MODES.map(({ mode: m, label, Icon }) => <ToggleButton key={m} value={m}><Icon sx={{ fontSize: 19 }} />{label}</ToggleButton>)}
        </ToggleButtonGroup>
        <Button variant="contained" startIcon={<DiceIcon />} onClick={surprise}>Surprise me</Button>
      </Stack>

      <Row title="Color">
        <Stack direction="row" flexWrap="wrap" gap={1.5}>
          <Swatch label="Chaski" on={source === null} onClick={() => setAppearance({ color: 'chaski' })}><Preview colors={[original.accent, original.secondaryContainer, original.tertiary]} size={44} /></Swatch>
          {systemColor && (
            <Swatch label="Match the system or browser" on={a.color === 'system'} color={systemColor} onClick={() => setAppearance({ color: 'system' })}><DeviceIcon sx={{ fontSize: 20, filter: 'drop-shadow(0 0 2px rgba(0,0,0,.7))' }} /></Swatch>
          )}
          {a.backdrop !== 'off' && (
            <Swatch label="Match the start page picture" on={a.color === 'picture'} color={a.pictureColor} onClick={() => setAppearance({ color: 'picture' })}><PictureIcon sx={{ fontSize: 20, filter: 'drop-shadow(0 0 2px rgba(0,0,0,.7))' }} /></Swatch>
          )}
          {COLORS.map(([label, c]) => <Swatch key={c} label={label} on={a.color === c} color={c} onClick={() => setAppearance({ color: c })} />)}
          <Tooltip title="Any color">
            <Box component="label" sx={{ position: 'relative', display: 'grid', placeItems: 'center', width: 44, height: 44, borderRadius: custom ? '14px' : '22px', cursor: 'pointer', color: '#fff', background: custom ? a.color : 'conic-gradient(#D8433B, #E3B505, #2E9E4F, #1C9BD8, #9446D2, #D8433B)', ...ring(custom), '&:focus-within': { outlineColor: m3Tokens.onSurface } }}>
              <CustomIcon sx={{ fontSize: 20, filter: 'drop-shadow(0 0 2px rgba(0,0,0,.7))' }} />
              <Box component="input" type="color" aria-label="Any color" value={source ?? BASE_COLOR} onChange={(e: React.ChangeEvent<HTMLInputElement>) => setAppearance({ color: e.target.value })} sx={{ position: 'absolute', inset: 0, width: '100%', height: '100%', opacity: 0, cursor: 'pointer' }} />
            </Box>
          </Tooltip>
        </Stack>
      </Row>

      <Row title="Shades of one color">{styles('one')}</Row>
      <Row title="Several colors">{styles('many')}</Row>

      <Row title="Start page picture" hint="Your Chaski server downloads the pictures from Bing or NASA.">
        <Stack direction="row" flexWrap="wrap" alignItems="center" columnGap={3} rowGap={1}>
          <ToggleButtonGroup exclusive value={a.backdrop} onChange={(_, v) => v && setAppearance({ backdrop: v, ...(v === 'off' && a.color === 'picture' && { color: a.pictureColor }) })} aria-label="Start page picture">
            {BACKDROPS.map((b) => <ToggleButton key={b.value} value={b.value}>{b.label}</ToggleButton>)}
          </ToggleButtonGroup>
          {a.backdrop !== 'off' && <FormControlLabel control={<Switch checked={a.daily} onChange={(e) => setAppearance({ daily: e.target.checked })} />} label="Keep one for the day" />}
        </Stack>
      </Row>

      <Row title="Sidebar" hint="Items you turn off can still be opened from Search.">
        <Stack direction="row" flexWrap="wrap" columnGap={2}>
          {hideable(plugins).map(({ key, label }) => (
            <FormControlLabel key={key} label={label} control={<Switch checked={!a.hidden.includes(key)} onChange={(e) => setAppearance({ hidden: e.target.checked ? a.hidden.filter((h) => h !== key) : [...a.hidden, key] })} />} />
          ))}
        </Stack>
      </Row>
      <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 2.5 }}>Applies right away and syncs across browsers and devices.</Typography>
    </>
  );
}
