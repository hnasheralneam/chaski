import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react';
import { Box, ListItemText, MenuItem, MenuList, Popover, Typography } from '@mui/material';
import ModelIcon from '@mui/icons-material/MemoryOutlined';
import { matchesQuery } from '../lib/models';
import { m3Tokens } from '../theme/m3';
import { PickerButton } from './PickerButton';
import { SearchField } from './SearchField';

export interface ModelChoice { value: string; label: string; hint?: string }

interface Props {
  value: string;
  choices: ModelChoice[];
  onPick: (alias: string) => void;
}

/** Picks a session's model from a list that can be searched by model, alias, or endpoint. */
export function ModelPicker({ value, choices, onPick }: Props) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const label = choices.find((c) => c.value === value)?.label ?? value;
  const close = () => setAnchor(null);
  return (
    <>
      <PickerButton name="Model" icon={<ModelIcon />} label={label} popup="dialog" onOpen={setAnchor} />
      <Popover
        open={Boolean(anchor)} anchorEl={anchor} onClose={close} anchorOrigin={{ vertical: 'top', horizontal: 'left' }} transformOrigin={{ vertical: 'bottom', horizontal: 'left' }}
        slotProps={{ paper: { role: 'dialog', 'aria-label': 'Choose a model', sx: { borderRadius: 5, width: 360, maxWidth: 'calc(100vw - 32px)' } } }}
      >
        <ModelList value={value} choices={choices} onPick={(alias) => { close(); onPick(alias); }} />
      </Popover>
    </>
  );
}

function ModelList({ value, choices, onPick }: Props) {
  const id = useId();
  const [query, setQuery] = useState('');
  const shown = choices.filter((c) => matchesQuery(query, c.label, c.value, c.hint));
  const [active, setActive] = useState(() => Math.max(0, choices.findIndex((c) => c.value === value)));
  const row = useRef<HTMLLIElement>(null);
  useEffect(() => { row.current?.scrollIntoView({ block: 'nearest' }); }, [active, query]);

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.nativeEvent.isComposing || !shown.length) return;
    if (e.key === 'ArrowDown') setActive((active + 1) % shown.length);
    else if (e.key === 'ArrowUp') setActive((active - 1 + shown.length) % shown.length);
    else if (e.key === 'Enter') onPick(shown[active].value);
    else return;
    e.preventDefault();
  };

  return (
    <>
      <Box sx={{ p: 1.5, pb: 0.5 }}>
        <SearchField
          label="Search models" value={query} onChange={(q) => { setQuery(q); setActive(0); }} onKeyDown={onKeyDown}
          list={{ role: 'combobox', 'aria-expanded': true, 'aria-controls': id, 'aria-activedescendant': shown.length ? `${id}-${active}` : undefined }}
        />
      </Box>
      <MenuList id={id} role="listbox" aria-label="Models" sx={{ height: Math.min(choices.length, 8) * 56 + 16, maxHeight: '50dvh', overflow: 'auto' }}>
        {shown.map((c, i) => (
          <MenuItem
            key={c.value} id={`${id}-${i}`} ref={i === active ? row : undefined} role="option" aria-selected={c.value === value} tabIndex={-1} selected={c.value === value}
            onClick={() => onPick(c.value)} onMouseMove={() => i !== active && setActive(i)} sx={{ ...(i === active && { outline: `2px solid ${m3Tokens.outlineVariant}`, outlineOffset: -2 }) }}
          >
            <ListItemText primary={c.label} secondary={c.hint} slotProps={{ primary: { variant: 'body2', noWrap: true, title: c.label }, secondary: { variant: 'caption', noWrap: true, sx: { color: m3Tokens.onSurfaceVariant } } }} />
          </MenuItem>
        ))}
        {!shown.length && <Typography component="li" role="status" variant="body2" color="text.secondary" sx={{ px: 2, py: 1.5 }}>No model matches.</Typography>}
      </MenuList>
    </>
  );
}
