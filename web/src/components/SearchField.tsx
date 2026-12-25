import type { KeyboardEvent } from 'react';
import { InputAdornment, TextField } from '@mui/material';
import SearchIcon from '@mui/icons-material/Search';

interface Props {
  label: string;
  value: string;
  onChange: (value: string) => void;
  onKeyDown?: (e: KeyboardEvent) => void;
  /** Attributes tying the field to the list it filters. */
  list?: Record<string, string | boolean | undefined>;
}

/** Touch screens would cover the list with their keyboard, so only a mouse or trackpad gets the cursor right away. */
const precise = () => window.matchMedia('(pointer: fine)').matches;

export function SearchField({ label, value, onChange, onKeyDown, list }: Props) {
  return (
    <TextField
      fullWidth size="small" autoFocus={precise()} placeholder={label} value={value} onChange={(e) => onChange(e.target.value)} onKeyDown={onKeyDown}
      slotProps={{
        input: { startAdornment: <InputAdornment position="start"><SearchIcon fontSize="small" /></InputAdornment> },
        htmlInput: { 'aria-label': label, autoComplete: 'off', spellCheck: false, ...list },
      }}
    />
  );
}
