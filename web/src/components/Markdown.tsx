import { createContext, isValidElement, memo, useContext, useRef, type ReactNode } from 'react';
import { Box, Stack, Typography } from '@mui/material';
import ReactMarkdown, { type Components } from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { lineBreaks } from '../lib/lineBreaks';
import { markdownBlocks } from '../lib/markdownBlocks';
import { m3Tokens, mono, rounded } from '../theme/m3';
import { baseName, linkedPath } from '../lib/documents';
import { CopyButton } from './CopyButton';
import { DocumentContext } from './DocumentPanel';
import { GraphicBlock, type GraphicKind } from './GraphicBlock';
import { fileURL } from '../api';
import { MarkdownImage, MarkdownSession } from './MarkdownImage';
import { MarkdownTable } from './MarkdownTable';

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
  '& li.task-list-item': { listStyle: 'none', ml: -2.2 },
  '& a': { color: m3Tokens.tertiary, textUnderlineOffset: '3px' },
  '& blockquote': { m: 0, my: 1.5, px: 2.25, py: 1.25, borderRadius: '6px 20px 20px 20px', bgcolor: m3Tokens.surfaceContainerLow, color: m3Tokens.onSurfaceVariant, '& > :first-of-type': { mt: 0 }, '& > :last-child': { mb: 0 } },
  '& hr': { border: 0, borderTop: `1px solid ${m3Tokens.outlineVariant}`, my: 2.5 },
  '& code': { fontFamily: mono, fontSize: '0.88em' },
  '& :not(pre) > code': { bgcolor: m3Tokens.surfaceContainerHigh, px: 0.6, py: 0.2, borderRadius: 1.5 },
} as const;

/** The language a fenced block names, if any. */
function language(children: ReactNode): string {
  if (!isValidElement<{ className?: string }>(children)) return '';
  return (children.props.className || '').split(/\s+/).find((c) => c.startsWith('language-'))?.slice(9) ?? '';
}

const InLink = createContext(false);

const SITE_PATH = /^\/s\/[a-z0-9][a-z0-9_-]*(?:\/[^\s]*)?\/?$/i;

/** Code in a line of text. The name of a file of the session opens it, and published /s/... paths open in a new tab. */
function InlineCode({ className, children }: { className?: string; children?: ReactNode }) {
  const documents = useContext(DocumentContext);
  const sessionId = useContext(MarkdownSession);
  const linked = useContext(InLink);
  // The code of a block ends with a line break.
  const name = typeof children === 'string' && !children.includes('\n') ? children : '';
  const code = <code className={className}>{children}</code>;
  if (!linked && name && SITE_PATH.test(name.trim())) {
    const href = name.trim();
    return <a href={href} target="_blank" rel="noreferrer" title="Open published site">{code}</a>;
  }
  const path = sessionId && !linked && name ? documents.find(name) : undefined;
  if (!path) return code;
  return <a href={fileURL(sessionId!, path)} title="Open beside the chat" onClick={(e) => { e.preventDefault(); documents.open(path); }}>{code}</a>;
}

/** A link to a web page, or to a file of the session that opens beside the chat or downloads. */
function MarkdownLink({ href, children }: { href?: string; children?: ReactNode }) {
  const documents = useContext(DocumentContext);
  const sessionId = useContext(MarkdownSession);
  const path = sessionId ? linkedPath(href) : '';
  if (path && documents.canOpen(path)) {
    return <a href={fileURL(sessionId!, path)} onClick={(e) => { e.preventDefault(); documents.open(path, baseName(path)); }}><InLink value={true}>{children}</InLink></a>;
  }
  return <a href={href} target="_blank" rel="noreferrer"><InLink value={true}>{children}</InLink></a>;
}

function CodeBlock({ children }: { children?: ReactNode }) {
  const ref = useRef<HTMLPreElement>(null);
  return (
    <Box sx={{ my: 1.5, borderRadius: 5, overflow: 'hidden', bgcolor: m3Tokens.surfaceContainerLow }}>
      <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ pl: 2, pr: 1, height: 36, bgcolor: m3Tokens.surfaceContainer }}>
        <Typography variant="caption" fontWeight={600} color="text.secondary">{language(children) || 'text'}</Typography>
        <CopyButton label="Copy code" text={() => ref.current?.innerText ?? ''} />
      </Stack>
      <Box component="pre" ref={ref} sx={{ m: 0, px: 2, py: 1.5, overflow: 'auto', fontSize: 14, lineHeight: 1.55, tabSize: 4 }}>{children}</Box>
    </Box>
  );
}

function parseGraphic(children: ReactNode): { kind: GraphicKind; code: string } | null {
  if (!isValidElement<{ children?: ReactNode }>(children)) return null;
  const lang = language(children).toLowerCase();
  const kind: GraphicKind | null = lang === 'svg' ? 'svg' : lang === 'html' || lang === 'htm' ? 'html' : null;
  if (!kind) return null;
  const content = children.props.children;
  const raw = typeof content === 'string' ? content : Array.isArray(content) ? content.join('') : '';
  const code = raw.replace(/\n$/, '');
  if (!code.trim()) return null;
  // Tiny HTML snippets (such as a single <link> or <meta> tag) should stay readable code blocks.
  if (kind === 'html') {
    const looksVisual = /<!doctype|<html|<body|<svg|<canvas|<style|<div|<main|<section|<table|<form/i.test(code);
    if (!looksVisual && code.split('\n').length < 4) return null;
  }
  return { kind, code };
}

// These stay the same objects, because React builds an element anew when its component is another function.
const plugins = [remarkGfm, lineBreaks];
const elements = (streaming: boolean): Components => ({
  pre: ({ children }) => {
    const graphic = parseGraphic(children);
    if (graphic) return <GraphicBlock code={graphic.code} kind={graphic.kind} streaming={streaming} />;
    return <CodeBlock>{children}</CodeBlock>;
  },
  a: MarkdownLink,
  code: InlineCode,
  img: MarkdownImage,
  table: ({ children }) => <MarkdownTable>{children}</MarkdownTable>,
});
const finished = elements(false);
const growing = elements(true);

const Block = memo(function Block({ text, streaming }: { text: string; streaming: boolean }) {
  return <ReactMarkdown remarkPlugins={plugins} components={streaming ? growing : finished}>{text}</ReactMarkdown>;
});

export const Markdown = memo(function Markdown({ text, streaming = false }: { text: string; streaming?: boolean }) {
  return (
    <Box sx={styles}>
      {(streaming ? markdownBlocks(text) : [text]).map((block, i) => <Block key={i} text={block} streaming={streaming} />)}
    </Box>
  );
});
