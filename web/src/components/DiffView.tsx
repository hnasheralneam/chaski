import { Box } from '@mui/material';
import { m3Tokens, mono, tint } from '../theme/m3';

const ADDED = tint(m3Tokens.tertiary, 14);
const REMOVED = tint(m3Tokens.error, 12);

/** A unified diff with line numbers of the new file. */
export function DiffView({ diff, maxHeight = 420 }: { diff: string; maxHeight?: number }) {
  let line = 0;
  const rows = diff.replace(/\n$/, '').split('\n').filter((l) => !/^(---|\+\+\+) /.test(l)).map((text, i) => {
    const hunk = /^@@ -\d+(?:,\d+)? \+(\d+)/.exec(text);
    if (hunk) {
      line = Number(hunk[1]);
      return { i, text: i === 0 ? '' : '⋯', mark: '@', no: '' };
    }
    const mark = text[0] ?? ' ';
    return { i, text: text.slice(1), mark, no: mark === '-' ? '' : String(line++) };
  }).filter((r) => r.mark !== '@' || r.text);
  return (
    <Box tabIndex={0} aria-label="Changes" sx={{ maxHeight, overflow: 'auto', fontFamily: mono, fontSize: 12.5, lineHeight: 1.6 }}>
      <Box sx={{ minWidth: 'max-content', py: 0.75 }}>
        {rows.map((r) => (
          <Box key={r.i} sx={{ display: 'flex', whiteSpace: 'pre', tabSize: 4, bgcolor: r.mark === '+' ? ADDED : r.mark === '-' ? REMOVED : undefined }}>
            <Box aria-hidden sx={{ width: 44, pr: 1, flexShrink: 0, textAlign: 'right', color: m3Tokens.outline, userSelect: 'none' }}>{r.no}</Box>
            <Box sx={{ width: 16, flexShrink: 0, color: r.mark === '+' ? m3Tokens.tertiary : m3Tokens.error }}>{r.mark === '+' || r.mark === '-' ? r.mark : ' '}</Box>
            <Box sx={{ pr: 2, color: r.mark === '@' || r.mark === '\\' ? m3Tokens.outline : undefined }}>{r.text}</Box>
          </Box>
        ))}
      </Box>
    </Box>
  );
}
