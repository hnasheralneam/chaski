import { isValidElement, memo, useRef, useState, type ReactNode } from 'react';
import { Box, IconButton, Tooltip } from '@mui/material';
import CopyIcon from '@mui/icons-material/ContentCopyOutlined';
import CheckIcon from '@mui/icons-material/Check';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { m3Tokens, mono, rounded } from '../theme/m3';
import { GraphicBlock, type GraphicKind } from './GraphicBlock';
import { MarkdownImage } from './MarkdownImage';

const styles = {
  fontSize: 15,
  lineHeight: 1.65,
  overflowWrap: 'anywhere',
  '& > :first-of-type': { mt: 0 },
  '& > :last-child': { mb: 0 },
  '& p': { my: 1.25 },
  '& h1, & h2, & h3, & h4': { lineHeight: 1.3, mt: 3, mb: 1, fontWeight: 650, ...rounded },
  '& h1': { fontSize: 26 },
  '& h2': { fontSize: 21 },
  '& h3, & h4': { fontSize: 17 },
  '& ul, & ol': { pl: 3, my: 1.25 },
  '& li': { my: 0.5 },
  '& a': { color: m3Tokens.tertiary, textUnderlineOffset: '3px' },
  '& blockquote': { m: 0, my: 1.5, px: 2.25, py: 1.25, borderRadius: '6px 20px 20px 20px', bgcolor: m3Tokens.surfaceContainerLow, color: m3Tokens.onSurfaceVariant, '& > :first-of-type': { mt: 0 }, '& > :last-child': { mb: 0 } },
  '& hr': { border: 0, borderTop: `1px solid ${m3Tokens.outlineVariant}`, my: 2.5 },
  '& code': { fontFamily: mono, fontSize: '0.88em' },
  '& :not(pre) > code': { bgcolor: m3Tokens.surfaceContainerHigh, px: 0.6, py: 0.2, borderRadius: 1.5 },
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
        sx={{ m: 0, p: 2, pr: 6, borderRadius: 5, overflow: 'auto', bgcolor: m3Tokens.surfaceContainerLow, fontSize: 14, lineHeight: 1.55, tabSize: 4 }}
      >
        {children}
      </Box>
      <Tooltip title={copied ? 'Copied' : 'Copy'}>
        <IconButton size="small" aria-label="Copy code" onClick={copy} sx={{ position: 'absolute', top: 8, right: 8, color: 'text.secondary' }}>
          {copied ? <CheckIcon sx={{ fontSize: 16 }} /> : <CopyIcon sx={{ fontSize: 16 }} />}
        </IconButton>
      </Tooltip>
    </Box>
  );
}

function parseGraphic(children: ReactNode): { kind: GraphicKind; code: string } | null {
  if (!isValidElement<{ className?: string; children?: ReactNode }>(children)) return null;
  const classes = (children.props.className || '').split(/\s+/);
  const lang = classes.find((c) => c.startsWith('language-'))?.slice(9).toLowerCase();
  const kind: GraphicKind | null = lang === 'svg' ? 'svg' : lang === 'html' || lang === 'htm' ? 'html' : null;
  if (!kind) return null;
  const content = children.props.children;
  const raw = typeof content === 'string' ? content : Array.isArray(content) ? content.join('') : '';
  const code = raw.replace(/\n$/, '');
  return code.trim() ? { kind, code } : null;
}

export const Markdown = memo(function Markdown({ text, streaming = false }: { text: string; streaming?: boolean }) {
  return (
    <Box sx={styles}>
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        components={{
          pre: ({ children }) => {
            const graphic = parseGraphic(children);
            if (graphic) return <GraphicBlock code={graphic.code} kind={graphic.kind} streaming={streaming} />;
            return <CodeBlock>{children}</CodeBlock>;
          },
          a: ({ href, children }) => <a href={href} target="_blank" rel="noreferrer">{children}</a>,
          img: MarkdownImage,
        }}
      >
        {text}
      </ReactMarkdown>
    </Box>
  );
});
