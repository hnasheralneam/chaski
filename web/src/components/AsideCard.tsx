import { useEffect, useState } from 'react';
import { Box, IconButton, Stack, Tooltip, Typography } from '@mui/material';
import AsideIcon from '@mui/icons-material/QuestionAnswerOutlined';
import CloseIcon from '@mui/icons-material/Close';
import { api } from '../api';
import { m3Tokens } from '../theme/m3';
import { Markdown } from './Markdown';
import { MarkdownSession } from './MarkdownImage';
import { Loader } from './Shapes';

export interface AsideQuestion {
  key: number;
  sessionId: string;
  question: string;
}

/** Asks a side question once and shows its answer until dismissed. Closing it stops the answer. */
export function AsideCard({ aside, onClose }: { aside: AsideQuestion; onClose: () => void }) {
  const [answer, setAnswer] = useState('');
  const [state, setState] = useState<'busy' | 'done' | 'failed'>('busy');
  const [error, setError] = useState('');
  const { sessionId, question } = aside;

  useEffect(() => {
    const abort = new AbortController();
    setAnswer('');
    api.aside(sessionId, question, abort.signal, (delta) => { if (!abort.signal.aborted) setAnswer((a) => a + delta); }).then(
      () => { if (!abort.signal.aborted) setState('done'); },
      (e) => {
        if (abort.signal.aborted) return;
        setError(e instanceof Error ? e.message : 'Could not get an answer');
        setState('failed');
      },
    );
    return () => abort.abort();
  }, [sessionId, question]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape' && !e.defaultPrevented) onClose(); };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  return (
    <Box component="section" aria-label="Side question" sx={{ mb: 1, borderRadius: '24px', overflow: 'hidden', bgcolor: m3Tokens.surfaceContainerLow, border: `2px solid ${m3Tokens.secondaryContainer}` }}>
      <Stack direction="row" alignItems="center" spacing={1.25} sx={{ pl: 2, pr: 0.75, minHeight: 42, bgcolor: m3Tokens.secondaryContainer, color: m3Tokens.onSecondaryContainer }}>
        <AsideIcon sx={{ fontSize: 18 }} />
        <Typography variant="body2" fontWeight={600} noWrap title={question} sx={{ flex: 1, minWidth: 0 }}>{question}</Typography>
        <Typography variant="caption" sx={{ flexShrink: 0 }}>Not saved</Typography>
        <Tooltip title="Close (Esc)"><IconButton size="small" aria-label="Close side question" onClick={onClose} sx={{ color: 'inherit' }}><CloseIcon sx={{ fontSize: 18 }} /></IconButton></Tooltip>
      </Stack>
      <Box aria-live="polite" aria-busy={state === 'busy'} sx={{ px: 2.25, py: 1.75, maxHeight: '40vh', overflow: 'auto' }}>
        {answer && <MarkdownSession value={sessionId}><Markdown text={answer} streaming={state === 'busy'} /></MarkdownSession>}
        {state === 'busy' && !answer && <Loader size={24} label="Answering" />}
        {state === 'failed' && <Typography role="alert" variant="body2" color="error" sx={{ mt: answer ? 1 : 0, overflowWrap: 'anywhere' }}>{error}</Typography>}
      </Box>
    </Box>
  );
}
