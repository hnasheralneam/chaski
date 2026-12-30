import { useContext, useState } from 'react';
import { Box, ButtonBase, Chip, Dialog, Stack } from '@mui/material';
import FileIcon from '@mui/icons-material/InsertDriveFileOutlined';
import { blobURL } from '../api';
import { fileKindLabel } from '../lib/documents';
import { m3Tokens } from '../theme/m3';
import type { Attachment } from '../types';
import { DocumentContext } from './DocumentPanel';

interface Props {
  items: Attachment[];
  size?: number;
  onRemove?: (index: number) => void;
}

/** Image thumbnails that open full size, and chips for other files. */
export function Attachments({ items, size = 160, onRemove }: Props) {
  const [zoomed, setZoomed] = useState<Attachment | null>(null);
  const documents = useContext(DocumentContext);
  if (items.length === 0) return null;
  return (
    <Stack direction="row" flexWrap="wrap" gap={1} alignItems="flex-end">
      {items.map((a, i) => (!a.width ? (
        <Chip key={i} icon={<FileIcon />} label={a.name} title={[fileKindLabel(a.name), a.path].filter(Boolean).join(' · ')} onClick={!onRemove && documents.canOpen(a.name) ? () => documents.open(a.path!, a.name) : undefined} onDelete={onRemove && (() => onRemove(i))} sx={{ maxWidth: 260, bgcolor: m3Tokens.surfaceContainerHighest }} />
      ) : (
        <Box key={i} sx={{ position: 'relative' }}>
          <ButtonBase onClick={() => setZoomed(a)} aria-label={`Open ${a.name}`} sx={{ borderRadius: 4, overflow: 'hidden', '&.Mui-focusVisible': { outline: `2px solid ${m3Tokens.primary}` } }}>
            <Box component="img" src={blobURL(a)} alt={a.name} loading="lazy" sx={{ display: 'block', maxWidth: size * 1.6, height: size, objectFit: 'cover', bgcolor: m3Tokens.surfaceContainer }} />
          </ButtonBase>
          {onRemove && (
            <Chip size="small" label="Remove" onClick={() => onRemove(i)} aria-label={`Remove ${a.name}`} sx={{ position: 'absolute', left: 4, bottom: 4, height: 20, fontSize: 11, bgcolor: m3Tokens.inverseSurface, color: m3Tokens.inverseOnSurface, '&:hover': { bgcolor: m3Tokens.inverseSurface } }} />
          )}
        </Box>
      )))}
      <Dialog open={Boolean(zoomed)} onClose={() => setZoomed(null)} maxWidth="xl">
        {zoomed && <Box component="img" src={blobURL(zoomed)} alt={zoomed.name} onClick={() => setZoomed(null)} sx={{ display: 'block', maxWidth: '90vw', maxHeight: '88vh', objectFit: 'contain' }} />}
      </Dialog>
    </Stack>
  );
}
