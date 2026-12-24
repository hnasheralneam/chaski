import { createContext, useContext, useEffect, useState } from 'react';
import { Box, ButtonBase, Dialog } from '@mui/material';
import { fileURL } from '../api';
import { m3Tokens } from '../theme/m3';

/** The session whose folder image paths in Markdown refer to. */
export const MarkdownSession = createContext<string | undefined>(undefined);

/** The address of an image that a message names by web address or by path in the session's folder. */
export function resolveImage(src: string, sessionId?: string): string {
  if (!sessionId || /^(https?:)?\/\//i.test(src) || src.startsWith('/api/')) return src;
  let path = src;
  try {
    path = decodeURIComponent(src); // Markdown escapes spaces and the like in addresses.
  } catch {
    // A bare percent sign: the path is meant literally.
  }
  return fileURL(sessionId, path.replace(/^file:\/\//i, ''));
}

/** An image in a message, from the web or the session's folder. It opens full size. */
export function MarkdownImage({ src, alt }: { src?: string | Blob; alt?: string }) {
  const sessionId = useContext(MarkdownSession);
  const [open, setOpen] = useState(false);
  const [failed, setFailed] = useState(false);
  const address = typeof src === 'string' ? src : '';
  const url = address && resolveImage(address, sessionId);

  useEffect(() => setFailed(false), [url]);

  if (!url || failed) {
    return <Box component="span" sx={{ color: 'text.secondary', fontStyle: 'italic' }}>[Image could not be loaded: {address || alt || 'no address'}]</Box>;
  }
  return (
    <>
      <ButtonBase component="span" onClick={() => setOpen(true)} aria-label={`Open ${alt || 'image'}`} sx={{ maxWidth: '100%', borderRadius: 4, overflow: 'hidden', verticalAlign: 'top', '&.Mui-focusVisible': { outline: `2px solid ${m3Tokens.primary}` } }}>
        <Box component="img" src={url} alt={alt || ''} onError={() => setFailed(true)} sx={{ display: 'block', maxWidth: '100%', maxHeight: 480 }} />
      </ButtonBase>
      <Dialog open={open} onClose={() => setOpen(false)} maxWidth="xl">
        <Box component="img" src={url} alt={alt || ''} onClick={() => setOpen(false)} sx={{ display: 'block', maxWidth: '90vw', maxHeight: '88vh', objectFit: 'contain' }} />
      </Dialog>
    </>
  );
}
