import { useRef, useState, type ReactNode } from 'react';
import { Box, Button, ButtonBase, IconButton, InputBase, Paper, Stack, Tooltip, Typography } from '@mui/material';
import AttachIcon from '@mui/icons-material/Add';
import SendIcon from '@mui/icons-material/ArrowUpward';
import AsideIcon from '@mui/icons-material/QuestionAnswerOutlined';
import StopIcon from '@mui/icons-material/Stop';
import { api } from '../api';
import { m3Tokens, motion } from '../theme/m3';
import type { Attachment } from '../types';
import { Attachments } from './Attachments';

export type SendMode = 'queue' | 'interrupt';

interface Props {
  busy: boolean;
  /** Pickers shown next to the attach button. */
  options: ReactNode;
  onSend: (text: string, mode: SendMode, attachments: Attachment[]) => Promise<boolean>;
  onStop: () => void;
  /** Asks a side question; returns whether it was taken. */
  onAside: (question: string) => boolean;
  onError: (e: unknown) => void;
}

export function Composer({ busy, options, onSend, onStop, onAside, onError }: Props) {
  const [text, setText] = useState('');
  const [files, setFiles] = useState<Attachment[]>([]);
  const [uploading, setUploading] = useState(0);
  const [dragging, setDragging] = useState(false);
  const [sending, setSending] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const field = useRef<HTMLTextAreaElement>(null);
  const aside = /^\/btw(?:\s+([\s\S]*))?$/.exec(text);
  const question = aside?.[1]?.trim();
  const completing = /^\/[a-z]*$/.test(text) && '/btw'.startsWith(text);
  const canSend = (!aside || Boolean(question)) && Boolean(text.trim() || files.length) && !sending && uploading === 0;

  const attach = async (list: Iterable<File>) => {
    for (const file of list) {
      setUploading((n) => n + 1);
      try {
        const saved = await api.upload(file);
        setFiles((prev) => [...prev, saved]);
      } catch (e) {
        onError(e);
      }
      setUploading((n) => n - 1);
    }
  };

  const complete = () => { setText('/btw '); field.current?.focus(); };

  const submit = async (mode: SendMode) => {
    if (completing) { complete(); return; }
    if (!canSend) return;
    if (question) {
      if (onAside(question)) setText('');
      return;
    }
    setSending(true);
    // The draft stays in the box when sending fails.
    if (await onSend(text.trim(), mode, files)) {
      setText('');
      setFiles([]);
    }
    setSending(false);
  };

  return (
    <Paper
      onDragOver={(e) => { if (e.dataTransfer.types.includes('Files')) { e.preventDefault(); setDragging(true); } }}
      onDragLeave={() => setDragging(false)}
      onDrop={(e) => { if (e.dataTransfer.files.length) { e.preventDefault(); attach(e.dataTransfer.files); } setDragging(false); }}
      sx={{ px: 1.25, py: 1.25, borderRadius: '28px', bgcolor: dragging ? m3Tokens.primaryContainer : m3Tokens.surfaceContainer, border: `2px solid ${dragging ? m3Tokens.accent : 'transparent'}`, transition: `border-color ${motion.effects}, background-color ${motion.effects}`, '&:focus-within': { borderColor: m3Tokens.accent } }}
    >
      {files.length > 0 && <Box sx={{ px: 0.5, pt: 0.5, pb: 1 }}><Attachments items={files} size={72} onRemove={(i) => setFiles((prev) => prev.filter((_, j) => j !== i))} /></Box>}
      {(completing || aside) && (
        <ButtonBase onClick={complete} disabled={!completing} sx={{ width: '100%', gap: 1.25, px: 1.25, py: 0.75, mb: 0.5, borderRadius: '14px', justifyContent: 'flex-start', textAlign: 'left', bgcolor: m3Tokens.secondaryContainer, color: m3Tokens.onSecondaryContainer }}>
          <AsideIcon sx={{ fontSize: 18 }} />
          <Typography variant="body2" fontWeight={600}>/btw</Typography>
          <Typography variant="body2" sx={{ minWidth: 0 }}>Ask on the side. Nothing is interrupted or saved.</Typography>
        </ButtonBase>
      )}
      <InputBase
        inputRef={field}
        autoFocus={window.matchMedia('(hover: hover)').matches}
        fullWidth
        multiline
        maxRows={10}
        placeholder={dragging ? 'Drop files to attach them' : busy ? 'Queue a follow-up' : 'Message Chaski'}
        value={text}
        onChange={(e) => setText(e.target.value)}
        onPaste={(e) => { if (e.clipboardData.files.length) { e.preventDefault(); attach([...e.clipboardData.files]); } }}
        inputProps={{ 'aria-label': 'Message' }}
        onKeyDown={(e) => {
          if (e.key === 'Tab' && !e.shiftKey && completing) { e.preventDefault(); complete(); return; }
          if (e.key !== 'Enter' || e.nativeEvent.isComposing) return;
          if (e.shiftKey && e.altKey) {
            e.preventDefault();
            submit(busy ? 'interrupt' : 'queue');
          } else if (!e.shiftKey) {
            e.preventDefault();
            submit('queue');
          }
        }}
        sx={{ px: 1.25, py: 0.5, fontSize: 16 }}
      />
      <Stack direction="row" alignItems="center" spacing={0.25} sx={{ mt: 0.5 }}>
        <Tooltip title="Attach images or files (or paste, or drop)">
          <IconButton size="small" aria-label="Attach files" loading={uploading > 0} onClick={() => input.current?.click()} sx={{ color: 'text.secondary' }}><AttachIcon sx={{ fontSize: 21 }} /></IconButton>
        </Tooltip>
        <input ref={input} type="file" multiple hidden onChange={(e) => { attach([...(e.target.files ?? [])]); e.target.value = ''; }} />
        {options}
        <Box sx={{ flex: 1 }} />
        {busy && canSend && !aside && (
          <Tooltip title="Stop the current run and send this now (Shift+Alt+Enter)">
            <Button size="small" color="error" onClick={() => submit('interrupt')}>Interrupt</Button>
          </Tooltip>
        )}
        {busy && (
          <Tooltip title="Stop">
            <IconButton aria-label="Stop" onClick={onStop} sx={{ width: 44, height: 40, borderRadius: '14px', bgcolor: m3Tokens.secondaryContainer, color: m3Tokens.onSecondaryContainer, '&:hover': { bgcolor: m3Tokens.secondaryContainer } }}><StopIcon fontSize="small" /></IconButton>
          </Tooltip>
        )}
        {(!busy || canSend) && (
          <Tooltip title={aside ? 'Ask on the side (Enter)' : busy ? 'Queue (Enter)' : 'Send (Enter)'}>
            <span>
              <IconButton
                aria-label={aside ? 'Ask on the side' : busy ? 'Queue message' : 'Send message'}
                disabled={!canSend}
                onClick={() => submit('queue')}
                sx={{ ml: 0.5, width: 56, height: 40, bgcolor: m3Tokens.accent, color: m3Tokens.onAccent, '&:hover': { bgcolor: m3Tokens.accent }, '&:hover svg': { transform: 'translateY(-2px)' }, '& svg': { transition: `transform ${motion.fast}` }, '&.Mui-disabled': { bgcolor: m3Tokens.surfaceContainerHighest, color: m3Tokens.outline } }}
              >
                <SendIcon fontSize="small" />
              </IconButton>
            </span>
          </Tooltip>
        )}
      </Stack>
    </Paper>
  );
}
