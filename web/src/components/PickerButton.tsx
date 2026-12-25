import type { ReactNode } from 'react';
import { Button, Tooltip } from '@mui/material';

interface Props {
  name: string;
  icon: ReactNode;
  prefix?: string;
  label: string;
  popup: 'menu' | 'dialog';
  warn?: boolean;
  onOpen: (anchor: HTMLElement) => void;
}

/** Shows one option of a session under the message box, and opens its choices. */
export function PickerButton({ name, icon, prefix = '', label, popup, warn, onOpen }: Props) {
  return (
    <Tooltip title={name}>
      <Button
        size="small" color="inherit" startIcon={icon} aria-haspopup={popup} aria-label={`${name}: ${label}`} onClick={(e) => onOpen(e.currentTarget)}
        sx={{ minWidth: 0, px: 1, fontWeight: 500, fontSize: 13, color: warn ? 'primary.main' : 'text.secondary', whiteSpace: 'nowrap', '& .MuiButton-startIcon': { mr: { xs: 0, md: 0.5 } }, '& .MuiButton-startIcon svg': { fontSize: 17 }, '& .label': { display: { xs: 'none', md: 'inline' } } }}
      >
        <span className="label">{prefix}{label}</span>
      </Button>
    </Tooltip>
  );
}
