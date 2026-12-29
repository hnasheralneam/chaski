import { useId, type ReactNode } from 'react';
import { Box, ButtonBase, Collapse, IconButton, InputBase, MenuItem, Select, Slider, Stack, Switch, ToggleButton, ToggleButtonGroup, Typography } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import ChevronIcon from '@mui/icons-material/ExpandMore';
import MinusIcon from '@mui/icons-material/Remove';
import { m3Tokens, mono, motion, rounded, segmented } from '../theme/m3';
import { CopyButton } from './CopyButton';
import { sectionProps } from './SectionedPage';

/** What ties a control to the title and hint of its row. */
export interface RowIds { 'aria-labelledby': string; 'aria-describedby'?: string }

const PAD = { px: { xs: 2, sm: 2.5 }, py: 1.75 } as const;

/** A titled part of a long page, made of groups of tiles. */
export function Section({ title, hint, children }: { title: string; hint?: ReactNode; children: ReactNode }) {
  return (
    <Box {...sectionProps(title)} sx={{ mb: 6 }}>
      <Box sx={{ px: { xs: 2, sm: 2.5 }, mb: 1.5 }}>
        <Typography component="h2" variant="h5">{title}</Typography>
        {hint && <Typography variant="body2" color="text.secondary" sx={{ mt: 0.25, maxWidth: 640, textWrap: 'pretty' }}>{hint}</Typography>}
      </Box>
      {children}
    </Box>
  );
}

/** Text of any length, cut off at the end of its line. */
export const OneLine = ({ title, children }: { title?: string; children: ReactNode }) => (
  <Box component="span" title={title} sx={{ display: 'block', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>{children}</Box>
);

/** Tiles that belong together, under an optional heading. */
export function SettingGroup({ label, hint, children }: { label?: string; hint?: string; children: ReactNode }) {
  const id = useId();
  return (
    <Box {...(label && { role: 'group', 'aria-labelledby': id })}>
      {label && (
        <Box sx={{ px: { xs: 2, sm: 2.5 }, mb: 1 }}>
          <Typography id={id} component="h3" variant="subtitle2" sx={{ color: m3Tokens.primary }}>{label}</Typography>
          {hint && <Typography variant="body2" color="text.secondary">{hint}</Typography>}
        </Box>
      )}
      <Box sx={segmented}>{children}</Box>
    </Box>
  );
}

function RowText({ id, title, hint, heading }: { id: string; title: ReactNode; hint?: ReactNode; heading?: 'h3' | 'h4' }) {
  return (
    <Box component="span" sx={{ display: 'block', flex: 1, minWidth: 0 }}>
      <Typography id={id} component={heading ?? 'span'} variant="subtitle2" sx={{ display: 'block', fontWeight: 550, lineHeight: 1.4, overflowWrap: 'anywhere' }}>{title}</Typography>
      {hint && <Typography id={`${id}-hint`} component="span" variant="body2" color="text.secondary" sx={{ display: 'block', mt: 0.25, maxWidth: 560, lineHeight: 1.45, overflowWrap: 'anywhere', textWrap: 'pretty' }}>{hint}</Typography>}
    </Box>
  );
}

const rowIds = (id: string, hint: ReactNode): RowIds => ({ 'aria-labelledby': id, ...(hint ? { 'aria-describedby': `${id}-hint` } : {}) });

interface RowProps {
  title: ReactNode;
  hint?: ReactNode;
  leading?: ReactNode;
  /** Sits at the end of the row. A function gets the attributes that name the control. */
  control?: ReactNode | ((ids: RowIds) => ReactNode);
  /** Puts a wide control below the text on a phone. */
  wide?: boolean;
  heading?: 'h3' | 'h4';
  component?: 'div' | 'li';
  /** Goes below, over the full width. */
  children?: ReactNode | ((ids: RowIds) => ReactNode);
}

/** One setting: what it is at the start, its control at the end. */
export function SettingRow({ title, hint, leading, control, wide, heading, component = 'div', children }: RowProps) {
  const id = useId();
  const ids = rowIds(id, hint);
  const below = typeof children === 'function' ? children(ids) : children;
  return (
    <Box component={component} sx={PAD}>
      <Box sx={{ display: 'flex', columnGap: 2, rowGap: 1.5, minHeight: 40, alignItems: 'center', ...(wide && { flexDirection: { xs: 'column', sm: 'row' }, alignItems: { xs: 'stretch', sm: 'center' } }) }}>
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 2, flex: 1, minWidth: 0 }}>
          {leading}
          <RowText id={id} title={title} hint={hint} heading={heading} />
        </Box>
        {control && <Box sx={{ flexShrink: 0, minWidth: 0, ...(wide && { maxWidth: { sm: '60%' } }) }}>{typeof control === 'function' ? control(ids) : control}</Box>}
      </Box>
      {below && <Box sx={{ mt: 1.5 }}>{below}</Box>}
    </Box>
  );
}

/** An on/off setting. The whole tile switches it. */
export function SwitchRow({ title, hint, checked, disabled, onChange, children }: { title: string; hint?: ReactNode; checked: boolean; disabled?: boolean; onChange: (on: boolean) => void; children?: ReactNode }) {
  const id = useId();
  return (
    <Box>
      <Box component="label" sx={{ ...PAD, display: 'flex', alignItems: 'center', gap: 2, minHeight: 68, cursor: disabled ? 'default' : 'pointer', transition: `background-color ${motion.effects}`, ...(!disabled && { '&:hover': { bgcolor: m3Tokens.surfaceContainer } }) }}>
        <RowText id={id} title={title} hint={hint} />
        <Switch checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} slotProps={{ input: rowIds(id, hint) }} sx={{ my: 0, mr: 0 }} />
      </Box>
      {children && <Box sx={{ px: { xs: 2, sm: 2.5 }, pb: 1.75 }}>{children}</Box>}
    </Box>
  );
}

interface ExpandProps {
  title: ReactNode;
  hint?: ReactNode;
  leading?: ReactNode;
  /** Labels at the end of the row. */
  badges?: ReactNode;
  /** Buttons that work without opening the row. */
  actions?: ReactNode;
  /** Shown instead of the hint. */
  problem?: string;
  open: boolean;
  onToggle: () => void;
  children: ReactNode;
}

/** A summary that opens to what can be edited. */
export function ExpandRow({ title, hint, leading, badges, actions, problem, open, onToggle, children }: ExpandProps) {
  const id = useId();
  return (
    <Box sx={{ '&&': { borderRadius: open ? '20px' : '6px' }, transition: `border-radius ${motion.fast}` }}>
      <Box sx={{ ...PAD, position: 'relative', display: 'flex', alignItems: 'center', gap: { xs: 1, sm: 1.5 }, minHeight: 68, transition: `background-color ${motion.effects}`, '&:hover': { bgcolor: m3Tokens.surfaceContainer } }}>
        {leading}
        {/* The button covers the whole header; the actions lie above it. */}
        <ButtonBase disableRipple aria-expanded={open} aria-controls={open ? id : undefined} onClick={onToggle}
          sx={{ position: 'static', flex: 1, minWidth: 0, justifyContent: 'flex-start', textAlign: 'left', '&::after': { content: '""', position: 'absolute', inset: 0, borderRadius: '6px' }, '&.Mui-focusVisible::after': { outline: `2px solid ${m3Tokens.primary}`, outlineOffset: '-3px' } }}>
          <Box component="span" sx={{ minWidth: 0 }}>
            <Typography component="span" variant="subtitle2" sx={{ display: 'block', fontWeight: 550, lineHeight: 1.4, overflowWrap: 'anywhere' }}>{title}</Typography>
            {(problem || hint) && <Typography component="span" variant="body2" color={problem ? 'error' : 'text.secondary'} sx={{ display: 'block', mt: 0.25, lineHeight: 1.45, overflowWrap: 'anywhere' }}>{problem || hint}</Typography>}
          </Box>
        </ButtonBase>
        {badges && <Stack direction="row" flexWrap="wrap" justifyContent="flex-end" gap={0.5}>{badges}</Stack>}
        {actions && <Stack direction="row" sx={{ position: 'relative', zIndex: 1 }}>{actions}</Stack>}
        <ChevronIcon aria-hidden sx={{ color: 'text.secondary', transform: open ? 'rotate(180deg)' : 'none', transition: `transform ${motion.fast}` }} />
      </Box>
      <Collapse in={open} unmountOnExit><Box id={id} sx={{ px: { xs: 2, sm: 2.5 }, pt: 0.5, pb: 2.5 }}>{children}</Box></Collapse>
    </Box>
  );
}

/** A tile for buttons that act on the whole group. */
export const ActionRow = ({ children }: { children: ReactNode }) => (
  <Stack direction="row" alignItems="center" flexWrap="wrap" gap={1} sx={{ px: { xs: 1.5, sm: 2 }, py: 1.5 }}>{children}</Stack>
);

/** A few exclusive choices as connected buttons. */
export function Choice<T extends string>({ value, options, onChange, ...ids }: { value: T; options: { value: T; label: string; icon?: ReactNode }[]; onChange: (value: T) => void } & Partial<RowIds> & { 'aria-label'?: string }) {
  return (
    <ToggleButtonGroup exclusive value={value} onChange={(_, v: T | null) => v && onChange(v)} {...ids} sx={{ display: 'flex', '& > *': { flex: { xs: 1, sm: 'none' }, whiteSpace: 'nowrap' } }}>
      {options.map((o) => <ToggleButton key={o.value} value={o.value}>{o.icon}{o.label}</ToggleButton>)}
    </ToggleButtonGroup>
  );
}

/** A choice from a longer list. */
export function Pick({ value, options, placeholder, onChange, ...ids }: { value: string; options: { value: string; label: string }[]; placeholder: string; onChange: (value: string) => void } & RowIds) {
  const known = options.some((o) => o.value === value) ? value : '';
  return (
    <Select
      variant="filled" hiddenLabel size="small" displayEmpty value={known} labelId={ids['aria-labelledby']} IconComponent={ChevronIcon}
      onChange={(e) => onChange(e.target.value)} renderValue={(v) => options.find((o) => o.value === v)?.label ?? placeholder}
      SelectDisplayProps={{ 'aria-describedby': ids['aria-describedby'] }}
      sx={{ width: { xs: '100%', sm: 280 }, fontSize: 14, fontWeight: 550, '& .MuiSelect-select': { py: 1.25, pl: 2 }, '& .MuiSelect-icon': { color: m3Tokens.onSurfaceVariant } }}
    >
      {options.map((o) => <MenuItem key={o.value} value={o.value}>{o.label}</MenuItem>)}
    </Select>
  );
}

/** A whole number that can be typed or stepped. The value stays text, so that it can be cleared. */
export function NumberStepper({ label, value, min, max, step = 1, width = 72, onChange, 'aria-describedby': describedby }: { label: string; value: string; min: number; max: number; step?: number; width?: number; onChange: (value: string) => void } & Partial<RowIds>) {
  const n = Number(value);
  const valid = value.trim() !== '' && Number.isFinite(n);
  // Steps land on multiples, so 125 goes to 130 rather than 135.
  const move = (by: 1 | -1) => {
    const next = !valid ? min : by > 0 ? (Math.floor(n / step) + 1) * step : (Math.ceil(n / step) - 1) * step;
    onChange(String(Math.min(max, Math.max(min, next))));
  };
  const button = (by: 1 | -1) => (
    <IconButton aria-label={`${by > 0 ? 'Increase' : 'Decrease'} ${label.toLowerCase()}`} disabled={valid && (by > 0 ? n >= max : n <= min)} onClick={() => move(by)}
      sx={{ width: 40, height: 40, bgcolor: m3Tokens.surfaceContainerHigh, borderRadius: by > 0 ? '8px 20px 20px 8px' : '20px 8px 8px 20px', '&:hover': { bgcolor: m3Tokens.surfaceContainerHighest }, '&.Mui-disabled': { bgcolor: m3Tokens.surfaceContainer } }}>
      {by > 0 ? <AddIcon sx={{ fontSize: 18 }} /> : <MinusIcon sx={{ fontSize: 18 }} />}
    </IconButton>
  );
  return (
    <Stack direction="row" gap="2px">
      {button(-1)}
      <InputBase
        type="number" value={value} onChange={(e) => onChange(e.target.value)} slotProps={{ input: { 'aria-label': label, 'aria-describedby': describedby, min, max } }}
        sx={{ width, height: 40, borderRadius: '8px', bgcolor: m3Tokens.surfaceContainerHigh, fontWeight: 600, ...rounded, '&.Mui-focused': { boxShadow: `inset 0 0 0 2px ${m3Tokens.primary}` }, '& input': { textAlign: 'center', p: 0, MozAppearance: 'textfield', '&::-webkit-inner-spin-button, &::-webkit-outer-spin-button': { appearance: 'none', m: 0 } } }}
      />
      {button(1)}
    </Stack>
  );
}

/** A percentage on a slider, with its value written out at the end of the row. */
export function PercentRow({ title, hint, value, min, max, onChange }: { title: string; hint: string; value: string; min: number; max: number; onChange: (value: string) => void }) {
  return (
    <SettingRow title={title} hint={hint} control={<Typography variant="h5" component="span" sx={{ fontVariantNumeric: 'tabular-nums' }}>{value}%</Typography>}>
      {(ids) => <Box sx={{ px: 0.5 }}><Slider {...ids} value={Number(value) || min} min={min} max={max} getAriaValueText={(v) => `${v}%`} onChange={(_, v) => onChange(String(v))} sx={{ display: 'block' }} /></Box>}
    </SettingRow>
  );
}

/** A command, path, or token that can be copied. */
export function CodeLine({ text, label }: { text: string; label: string }) {
  return (
    <Stack direction="row" alignItems="center" spacing={1} sx={{ pl: 2, pr: 1, py: 0.75, minHeight: 44, borderRadius: '14px', bgcolor: m3Tokens.surfaceContainerHigh }}>
      <Typography component="code" sx={{ flex: 1, minWidth: 0, fontFamily: mono, fontSize: 12.5, overflowWrap: 'anywhere' }}>{text}</Typography>
      <CopyButton label={label} text={() => text} />
    </Stack>
  );
}

/** Read-only facts in one tile. */
export function FactList({ rows }: { rows: [string, ReactNode][] }) {
  return (
    <Box component="dl" sx={{ ...PAD, m: 0, display: 'grid', gridTemplateColumns: { xs: '1fr', sm: '180px minmax(0, 1fr)' }, columnGap: 2, rowGap: { xs: 0.25, sm: 1.25 } }}>
      {rows.map(([label, value]) => (
        <Box key={label} sx={{ display: 'contents' }}>
          <Typography component="dt" variant="body2" color="text.secondary">{label}</Typography>
          <Typography component="dd" sx={{ m: 0, mb: { xs: 1.25, sm: 0 }, fontFamily: mono, fontSize: 13, lineHeight: '20px', overflowWrap: 'anywhere' }}>{value}</Typography>
        </Box>
      ))}
    </Box>
  );
}
