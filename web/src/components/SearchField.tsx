import type { KeyboardEvent } from 'react';
import { IconButton, InputAdornment, TextField } from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import SearchIcon from '@mui/icons-material/Search';

interface Props {
  label: string;
  value: string;
  onChange: (value: string) => void;
  onKeyDown?: (e: KeyboardEvent) => void;
  /** Attributes tying the field to the list it filters. */
  list?: Record<string, string | boolean | undefined>;
  autoFocus?: boolean;
  clearable?: boolean;
}

/** Touch screens would cover the list with their keyboard, so only a mouse or trackpad gets the cursor right away. */
const precise = () => window.matchMedia('(pointer: fine)').matches;

export function SearchField({ label, value, onChange, onKeyDown, list, autoFocus, clearable }: Props) {
  return (
    <TextField
      fullWidth size="small" type="search" autoFocus={autoFocus ?? precise()} placeholder={label} value={value} onChange={(e) => onChange(e.target.value)} onKeyDown={onKeyDown}
      sx={{ '& input::-webkit-search-cancel-button': { display: 'none' } }}
      slotProps={{
        input: {
          startAdornment: <InputAdornment position="start"><SearchIcon fontSize="small" /></InputAdornment>,
          ...(clearable && value ? {
            endAdornment: (
              <InputAdornment position="end">
                <IconButton type="button" size="small" edge="end" aria-label={`Clear ${label.toLowerCase()}`} onClick={() => onChange('')}>
                  <CloseIcon fontSize="small" />
                </IconButton>
              </InputAdornment>
            ),
          } : {}),
        },
        htmlInput: { 'aria-label': label, autoComplete: 'off', autoCorrect: 'off', autoCapitalize: 'none', spellCheck: false, enterKeyHint: 'search', ...list },
      }}
    />
  );
}
