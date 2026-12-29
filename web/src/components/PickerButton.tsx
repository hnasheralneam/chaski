import type { ReactNode } from 'react';
import { Button, Tooltip } from '@mui/material';

// Steep enough that a label loses nothing, not even a fraction of a pixel, before the ones ahead of it are gone.
const SHRINK = { first: 1e8, second: 1e4, last: 1 };

interface Props {
  name: string;
  icon: ReactNode;
  prefix?: string;
  label: string;
  popup: 'menu' | 'dialog';
  warn?: boolean;
  /** When space runs out, labels are cut short in this order. */
  yields?: keyof typeof SHRINK;
  onOpen: (anchor: HTMLElement) => void;
}

/** Shows one option of a session under the message box, and opens its choices. */
export function PickerButton({ name, icon, prefix = '', label, popup, warn, yields = 'second', onOpen }: Props) {
  return (
    <Tooltip title={name}>
      <Button
        size="small" color="inherit" startIcon={icon} aria-haspopup={popup} aria-label={`${name}: ${label}`} onClick={(e) => onOpen(e.currentTarget)}
        sx={{ minWidth: 33, flexShrink: SHRINK[yields], px: 1, fontWeight: 500, fontSize: 13, color: warn ? 'primary.main' : 'text.secondary', whiteSpace: 'nowrap', '& .MuiButton-startIcon': { mr: { xs: 0, md: 0.5 } }, '& .MuiButton-startIcon svg': { fontSize: 17 }, '& .label': { display: { xs: 'none', md: 'block' }, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis' } }}
      >
        <span className="label">{prefix}{label}</span>
      </Button>
    </Tooltip>
  );
}
