import { useEffect, useState, type ReactNode } from 'react';
import { Box, Button, ButtonBase, Stack, Tooltip, Typography } from '@mui/material';
import { useColorScheme } from '@mui/material/styles';
import SystemIcon from '@mui/icons-material/BrightnessAutoOutlined';
import LightIcon from '@mui/icons-material/LightModeOutlined';
import DarkIcon from '@mui/icons-material/DarkModeOutlined';
import CheckIcon from '@mui/icons-material/Check';
import DiceIcon from '@mui/icons-material/CasinoOutlined';
import PictureIcon from '@mui/icons-material/WallpaperOutlined';
import DeviceIcon from '@mui/icons-material/ComputerOutlined';
import CustomIcon from '@mui/icons-material/ColorizeOutlined';
import { useExperience, type ExperienceProfile } from '../lib/experience';
import type { PluginSummary } from '../types';
import { hideable } from './NavRail';
import { Choice, SettingGroup, SettingRow, SwitchRow } from './SettingRows';
import { BASE_COLOR, setAppearance, sourceColor, useAppearance, useSystemColor, type BackdropSource } from '../theme/appearance';
import { chaski, m3Tokens, motion, rounded, useScheme } from '../theme/m3';
import { generate, randomColor, STYLES } from '../theme/palettes';

const MODES = [
  { value: 'system' as const, label: 'System', icon: <SystemIcon sx={{ fontSize: 19 }} /> },
  { value: 'light' as const, label: 'Light', icon: <LightIcon sx={{ fontSize: 19 }} /> },
  { value: 'dark' as const, label: 'Dark', icon: <DarkIcon sx={{ fontSize: 19 }} /> },
];

const PROFILES: { value: ExperienceProfile; label: string }[] = [{ value: 'general', label: 'General' }, { value: 'developer', label: 'Developer' }];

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

/** A filter chip: rounder and marked with a check while it is on. */
function ItemChip({ label, on, onChange }: { label: string; on: boolean; onChange: (on: boolean) => void }) {
  return (
    <ButtonBase aria-pressed={on} onClick={() => onChange(!on)}
      sx={{ height: 40, gap: 1, pl: on ? 1.5 : 2, pr: 2, borderRadius: on ? '20px' : '10px', fontFamily: 'inherit', fontSize: 14, fontWeight: 600, ...rounded, color: on ? m3Tokens.onSecondaryContainer : m3Tokens.onSurfaceVariant, bgcolor: on ? m3Tokens.secondaryContainer : m3Tokens.surfaceContainerHigh, transition: `border-radius ${motion.fast}, background-color ${motion.effects}`, '&:active': { borderRadius: '10px' }, '&.Mui-focusVisible': { outline: `2px solid ${m3Tokens.primary}`, outlineOffset: 2 } }}>
      {on && <CheckIcon sx={{ fontSize: 18 }} />}{label}
    </ButtonBase>
  );
}

/** Applies at once and syncs across browsers and devices via the server. */
export function AppearanceSetting({ plugins }: { plugins: PluginSummary[] }) {
  const { mode, setMode } = useColorScheme();
  const { profile, setProfile } = useExperience();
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

  const styles = (group: 'one' | 'many', label: string) => (
    <Box role="group" aria-label={label}>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>{label}</Typography>
      <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 0.75 }}>
        {previews.filter((s) => s.group === group).map((s) => {
          const on = source !== null && a.style === s.id;
          return (
            <ButtonBase key={s.id} aria-pressed={on} onClick={() => setAppearance({ style: s.id, ...(source === null && { color: BASE_COLOR }) })}
              sx={{ flexDirection: 'column', gap: 1, py: 1.5, borderRadius: on ? '28px' : '16px', bgcolor: on ? m3Tokens.secondaryContainer : m3Tokens.surfaceContainerHigh, color: on ? m3Tokens.onSecondaryContainer : m3Tokens.onSurfaceVariant, transition: `border-radius ${motion.fast}`, '&:hover': { bgcolor: on ? m3Tokens.secondaryContainer : m3Tokens.surfaceContainerHighest }, '&:active': { borderRadius: '10px' }, '&.Mui-focusVisible': { outline: `3px solid ${m3Tokens.primary}`, outlineOffset: '-3px' } }}>
              <Preview colors={s.colors} size={48} />
              <Typography variant="caption" fontWeight={600}>{s.label}</Typography>
            </ButtonBase>
          );
        })}
      </Box>
    </Box>
  );

  const surprise = () => {
    const others = STYLES.filter((s) => s.id !== 'mono' && s.id !== a.style);
    void randomColor().then((color) => setAppearance({ color, style: others[Math.floor(Math.random() * others.length)].id }));
  };
  const original = chaski[scheme];

  return (
    <Stack spacing={3}>
      <SettingGroup>
        <SettingRow
          wide title="Interface style" hint="General hides technical stats and groups maintenance items under Advanced. Coding tools still work when you ask."
          control={(ids) => <Choice {...ids} value={profile} options={PROFILES} onChange={setProfile} />}
        />
        <SettingRow wide title="Theme" control={(ids) => <Choice {...ids} value={mode ?? 'system'} options={MODES} onChange={(v) => { setMode(v); setAppearance({ mode: v }); }} />} />
      </SettingGroup>

      <SettingGroup label="Color">
        <SettingRow title="Main color" control={<Button variant="contained" startIcon={<DiceIcon />} onClick={surprise}>Surprise me</Button>}>
          {(ids) => (
            <Box role="group" {...ids} sx={{ py: 0.5 }}>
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
            </Box>
          )}
        </SettingRow>
        <SettingRow title="Style" hint="How the rest of the colors follow from the main one.">
          <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', md: '1fr 1fr' }, gap: { xs: 2, md: 3 } }}>
            {styles('one', 'Shades of one color')}
            {styles('many', 'Several colors')}
          </Box>
        </SettingRow>
      </SettingGroup>

      <SettingGroup label="Start page">
        <SettingRow
          wide title="Picture" hint="Your Chaski server downloads the pictures from Bing or NASA."
          control={(ids) => <Choice {...ids} value={a.backdrop} options={BACKDROPS} onChange={(v) => setAppearance({ backdrop: v, ...(v === 'off' && a.color === 'picture' && { color: a.pictureColor }) })} />}
        />
        {a.backdrop !== 'off' && <SwitchRow title="Keep one for the day" hint="Otherwise it changes with every new session." checked={a.daily} onChange={(daily) => setAppearance({ daily })} />}
      </SettingGroup>

      <SettingGroup label="Sidebar">
        <SettingRow title="Items to show" hint="The others can still be opened from Search.">
          {(ids) => (
            <Stack direction="row" flexWrap="wrap" gap={1} role="group" {...ids}>
              {hideable(plugins).map(({ key, label }) => <ItemChip key={key} label={label} on={!a.hidden.includes(key)} onChange={(on) => setAppearance({ hidden: on ? a.hidden.filter((h) => h !== key) : [...a.hidden, key] })} />)}
            </Stack>
          )}
        </SettingRow>
      </SettingGroup>
    </Stack>
  );
}
