import { useRef, type ReactNode } from 'react';
import { Box } from '@mui/material';
import { m3Tokens } from '../theme/m3';
import { CopyButton } from './CopyButton';

const styles = {
  overflowX: 'auto',
  border: `1px solid ${m3Tokens.outlineVariant}`,
  borderRadius: 4,
  scrollbarColor: `${m3Tokens.outline} transparent`,
  '&:focus-visible': { outline: `2px solid ${m3Tokens.primary}` },
  '& table': { width: { xs: 'max-content', md: '100%' }, minWidth: '100%', borderCollapse: 'collapse', fontSize: 14, lineHeight: 1.5, fontVariantNumeric: 'tabular-nums' },
  // Columns keep whole words and a readable width; a table that needs more room than there is scrolls.
  '& th, & td': { px: 1.75, py: 1, minWidth: 72, maxWidth: { xs: 260, md: 420 }, textAlign: 'left', verticalAlign: 'top', overflowWrap: 'break-word', wordBreak: 'normal' },
  '& th': { fontWeight: 600, verticalAlign: 'bottom', whiteSpace: 'nowrap', bgcolor: m3Tokens.surfaceContainer, color: m3Tokens.onSurfaceVariant },
  '& tbody tr': { borderTop: `1px solid ${m3Tokens.outlineVariant}` },
  '& tbody tr:hover': { bgcolor: m3Tokens.surfaceContainerLow },
  '& td code': { whiteSpace: 'nowrap' },
  '& td img': { maxWidth: 240 },
} as const;

/** The cells as tab-separated text, which spreadsheets take as a table. */
function cells(table: HTMLTableElement | null): string {
  return [...(table?.rows ?? [])].map((r) => [...r.cells].map((c) => c.innerText.replace(/\s+/g, ' ').trim()).join('\t')).join('\n');
}

export function MarkdownTable({ children }: { children?: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  return (
    <Box sx={{ mt: 2, mb: 0.5, '& .copy': { opacity: 0.6, transition: 'opacity 150ms' }, '&:hover .copy, & .copy:focus-within': { opacity: 1 }, '@media (hover: none)': { '& .copy': { opacity: 1 } } }}>
      <Box ref={box} tabIndex={0} role="region" aria-label="Table" sx={styles}><table>{children}</table></Box>
      <Box className="copy" sx={{ display: 'flex', justifyContent: 'flex-end', height: 28 }}>
        <CopyButton label="Copy table" text={() => cells(box.current?.querySelector('table') ?? null)} />
      </Box>
    </Box>
  );
}
