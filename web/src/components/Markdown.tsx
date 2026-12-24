import { memo, useRef, useState, type ReactNode } from 'react';
import { Box, IconButton, Tooltip } from '@mui/material';
import CopyIcon from '@mui/icons-material/ContentCopyOutlined';
import CheckIcon from '@mui/icons-material/Check';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { m3Tokens, mono } from '../theme/m3';

const styles = {
  fontSize: 15,
  lineHeight: 1.65,
  overflowWrap: 'anywhere',
  '& > :first-of-type': { mt: 0 },
  '& > :last-child': { mb: 0 },
  '& p': { my: 1.25 },
  '& h1, & h2, & h3, & h4': { lineHeight: 1.3, mt: 2.5, mb: 1, fontWeight: 600 },
  '& h1': { fontSize: 21 },
  '& h2': { fontSize: 18 },
  '& h3, & h4': { fontSize: 16 },
  '& ul, & ol': { pl: 3, my: 1.25 },
  '& li': { my: 0.5 },
  '& a': { color: m3Tokens.primary },
  '& blockquote': { m: 0, my: 1.5, pl: 2, borderLeft: `3px solid ${m3Tokens.outline}`, color: m3Tokens.onSurfaceVariant },
  '& hr': { border: 0, borderTop: `1px solid ${m3Tokens.outlineVariant}`, my: 2.5 },
  '& code': { fontFamily: mono, fontSize: '0.88em' },
  '& :not(pre) > code': { bgcolor: m3Tokens.surfaceContainerHigh, px: 0.6, py: 0.2, borderRadius: 1 },
  '& table': { display: 'block', overflowX: 'auto', borderCollapse: 'collapse', my: 1.5 },
  '& th, & td': { textAlign: 'left', px: 1.5, py: 0.75, borderBottom: `1px solid ${m3Tokens.outlineVariant}` },
  '& th': { fontWeight: 600, color: m3Tokens.onSurfaceVariant },
} as const;

function CodeBlock({ children }: { children?: ReactNode }) {
  const ref = useRef<HTMLPreElement>(null);
  const [copied, setCopied] = useState(false);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(ref.current?.innerText || '');
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      // Clipboard access needs a secure context; the text stays selectable.
    }
  };

  return (
    <Box sx={{ position: 'relative', my: 1.5 }}>
      <Box
        component="pre"
        ref={ref}
        sx={{ m: 0, p: 1.75, pr: 6, borderRadius: 3, overflow: 'auto', bgcolor: m3Tokens.surfaceContainer, fontSize: 14, lineHeight: 1.55, tabSize: 4 }}
      >
        {children}
      </Box>
      <Tooltip title={copied ? 'Copied' : 'Copy'}>
        <IconButton size="small" aria-label="Copy code" onClick={copy} sx={{ position: 'absolute', top: 6, right: 6, color: 'text.secondary' }}>
          {copied ? <CheckIcon sx={{ fontSize: 16 }} /> : <CopyIcon sx={{ fontSize: 16 }} />}
        </IconButton>
      </Tooltip>
    </Box>
  );
}

export const Markdown = memo(function Markdown({ text }: { text: string }) {
  return (
    <Box sx={styles}>
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        components={{
          pre: ({ children }) => <CodeBlock>{children}</CodeBlock>,
          a: ({ href, children }) => <a href={href} target="_blank" rel="noreferrer">{children}</a>,
        }}
      >
        {text}
      </ReactMarkdown>
    </Box>
  );
});
