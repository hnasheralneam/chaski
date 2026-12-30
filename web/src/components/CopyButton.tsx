import { useState } from 'react';
import { IconButton, Tooltip } from '@mui/material';
import CheckIcon from '@mui/icons-material/Check';
import CopyIcon from '@mui/icons-material/ContentCopyOutlined';
import { copyText } from '../lib/clipboard';

/** Copies what `text` returns at the moment of the click. */
export function CopyButton({ label, text }: { label: string; text: () => string }) {
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    if (await copyText(text())) {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    }
  };
  return (
    <Tooltip title={copied ? 'Copied' : 'Copy'}>
      <IconButton size="small" aria-label={copied ? 'Copied' : label} onClick={copy} sx={{ color: 'text.secondary' }}>
        {copied ? <CheckIcon sx={{ fontSize: 15 }} /> : <CopyIcon sx={{ fontSize: 15 }} />}
      </IconButton>
    </Tooltip>
  );
}
