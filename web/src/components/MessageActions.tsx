import { memo, useState, type ReactNode } from 'react';
import { IconButton, Menu, MenuItem, Stack, Tooltip } from '@mui/material';
import CopyIcon from '@mui/icons-material/ContentCopyOutlined';
import CheckIcon from '@mui/icons-material/Check';
import RetryIcon from '@mui/icons-material/Refresh';
import BranchIcon from '@mui/icons-material/CallSplit';
import EditIcon from '@mui/icons-material/EditOutlined';

interface Props {
  text: string;
  /** Hidden until the message is hovered or focused; always shown on touch screens. */
  quiet?: boolean;
  models?: string[];
  modelLabels?: Record<string, string>;
  onEdit?: () => void;
  onRetry?: (model?: string) => void;
  onBranch?: () => void;
  children?: ReactNode;
}

function Action({ label, icon, onClick }: { label: string; icon: ReactNode; onClick: (e: React.MouseEvent<HTMLElement>) => void }) {
  return (
    <Tooltip title={label}>
      <IconButton size="small" aria-label={label} onClick={onClick} sx={{ color: 'text.secondary', '& svg': { fontSize: 16 }, '&:hover': { color: 'text.primary' } }}>{icon}</IconButton>
    </Tooltip>
  );
}

/** Copy, edit, retry, and branch controls under a message. */
export const MessageActions = memo(function MessageActions({ text, quiet, models = [], modelLabels = {}, onEdit, onRetry, onBranch, children }: Props) {
  const [copied, setCopied] = useState(false);
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      // Clipboard access needs a secure context; the text stays selectable.
    }
  };
  return (
    <Stack
      direction="row"
      alignItems="center"
      className="message-actions"
      sx={{ minHeight: 28, transition: 'opacity .12s', ...(quiet && { '@media (hover: hover)': { opacity: 0, '&:focus-within': { opacity: 1 } } }) }}
    >
      {onEdit && <Action label="Edit and send again" icon={<EditIcon />} onClick={onEdit} />}
      <Action label={copied ? 'Copied' : 'Copy'} icon={copied ? <CheckIcon /> : <CopyIcon />} onClick={copy} />
      {onRetry && <Action label="Try again" icon={<RetryIcon />} onClick={(e) => (models.length > 1 ? setAnchor(e.currentTarget) : onRetry())} />}
      {onBranch && <Action label="Branch from here" icon={<BranchIcon />} onClick={onBranch} />}
      {children}
      {onRetry && (
        <Menu anchorEl={anchor} open={Boolean(anchor)} onClose={() => setAnchor(null)}>
          <MenuItem onClick={() => { setAnchor(null); onRetry(); }}>Same model</MenuItem>
          {models.map((m) => <MenuItem key={m} onClick={() => { setAnchor(null); onRetry(m); }}>Use {modelLabels[m] ?? m}</MenuItem>)}
        </Menu>
      )}
    </Stack>
  );
});
