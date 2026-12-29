import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Box, Button, ButtonBase, ButtonGroup, IconButton, InputBase, ListItemText, Menu, MenuItem, Paper, Stack, Tooltip, Typography } from '@mui/material';
import AttachIcon from '@mui/icons-material/Add';
import MoreIcon from '@mui/icons-material/ExpandMore';
import SendIcon from '@mui/icons-material/ArrowUpward';
import GoalIcon from '@mui/icons-material/FlagOutlined';
import AsideIcon from '@mui/icons-material/QuestionAnswerOutlined';
import StopIcon from '@mui/icons-material/Stop';
import { api } from '../api';
import { COMMANDS, completions, parseCommand, type CommandName } from '../lib/commands';
import { clearDraft, readDraft, useDraft, writeDraft, type MessageDraft } from '../lib/drafts';
import { m3Tokens, motion } from '../theme/m3';
import type { Attachment } from '../types';
import { Attachments } from './Attachments';

const COMMAND_ICONS = { btw: AsideIcon, goal: GoalIcon };

export type SendMode = 'queue' | 'steer' | 'interrupt';

/** The ways to send a message while Chaski works. */
const WHILE_BUSY: { mode: SendMode; label: string; keys: string }[] = [
  { mode: 'steer', label: 'With the next tool call', keys: 'Enter' },
  { mode: 'queue', label: 'When Chaski finishes', keys: 'Alt+Enter' },
  { mode: 'interrupt', label: 'Stop and send now', keys: 'Alt+Shift+Enter' },
];

interface Props {
  /** Where the unsent message is kept: the session's ID, or NEW_SESSION. Fixed while mounted. */
  draftId: string;
  busy: boolean;
  /** Nothing can be sent for the moment. */
  locked?: boolean;
  /** Incremented to pull the cursor into the field, e.g. after a suggestion filled the draft. */
  focusTick?: number;
  /** Pickers shown next to the attach button. */
  options: ReactNode;
  /** Takes over the message. One that cannot be sent goes back into the draft. */
  onSend: (text: string, mode: SendMode, attachments: Attachment[]) => Promise<void>;
  onStop: () => void;
  /** Asks a side question; returns whether it was taken. */
  onAside: (question: string) => boolean;
  onError: (e: unknown) => void;
}

export function Composer({ draftId, busy, locked = false, focusTick = 0, options, onSend, onStop, onAside, onError }: Props) {
  const { text, files } = useDraft(draftId);
  // Changes go through the kept draft, so an upload or a send that finishes after the user moved on still counts.
  const update = (change: (d: MessageDraft) => Partial<MessageDraft>) => {
    const before = readDraft(draftId);
    writeDraft(draftId, { ...before, ...change(before) });
  };
  const setText = (value: string) => update(() => ({ text: value }));
  const [uploading, setUploading] = useState(0);
  const [dragging, setDragging] = useState(false);
  const [sending, setSending] = useState(false);
  const [menu, setMenu] = useState<HTMLElement | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const field = useRef<HTMLTextAreaElement>(null);
  // Continue a restored draft at its end.
  useEffect(() => { const end = field.current?.value.length ?? 0; field.current?.setSelectionRange(end, end); }, []);
  // A suggestion that filled the draft hands the cursor over, so it can be edited or sent at once.
  useEffect(() => { if (focusTick > 0) field.current?.focus(); }, [focusTick]);

  const command = parseCommand(text);
  const suggested = completions(text);
  const completing = suggested.length > 0;
  const shown = completing ? suggested : COMMANDS.filter((c) => c.name === command?.name);
  const canSend = (!command || Boolean(command.rest)) && Boolean(text.trim() || files.length) && !sending && !locked && uploading === 0;

  const sendLabel = command && { btw: 'Ask on the side', goal: 'Run the goal command' }[command.name];

  const attach = async (list: Iterable<File>) => {
    for (const file of list) {
      setUploading((n) => n + 1);
      try {
        const saved = await api.upload(file);
        update((d) => ({ files: [...d.files, saved] }));
      } catch (e) {
        onError(e);
      }
      setUploading((n) => n - 1);
    }
  };

  const complete = (name: CommandName) => { setText(`/${name} `); field.current?.focus(); };

  const submit = async (mode: SendMode) => {
    if (completing) { complete(suggested[0].name); return; }
    if (!canSend) return;
    if (command?.name === 'btw') {
      if (onAside(command.rest)) setText('');
      return;
    }
    setSending(true);
    clearDraft(draftId);
    await onSend(text.trim(), mode, files);
    setSending(false);
  };

  return (
    <Paper
      onDragOver={(e) => { if (e.dataTransfer.types.includes('Files')) { e.preventDefault(); setDragging(true); } }}
      onDragLeave={() => setDragging(false)}
      onDrop={(e) => { if (e.dataTransfer.files.length) { e.preventDefault(); attach([...e.dataTransfer.files]); } setDragging(false); }}
      sx={{ px: 1.25, py: 1.25, borderRadius: '28px', bgcolor: dragging ? m3Tokens.primaryContainer : m3Tokens.surfaceContainer, border: `2px solid ${dragging ? m3Tokens.accent : 'transparent'}`, transition: `border-color ${motion.effects}, background-color ${motion.effects}`, '&:focus-within': { borderColor: m3Tokens.accent } }}
    >
      {files.length > 0 && <Box sx={{ px: 0.5, pt: 0.5, pb: 1 }}><Attachments items={files} size={72} onRemove={(i) => update((d) => ({ files: d.files.filter((_, j) => j !== i) }))} /></Box>}
      {shown.map(({ name, hint }) => {
        const Icon = COMMAND_ICONS[name];
        return (
        <ButtonBase key={name} onClick={() => complete(name)} disabled={!completing} sx={{ width: '100%', gap: 1.25, px: 1.25, py: 0.75, mb: 0.5, borderRadius: '14px', justifyContent: 'flex-start', textAlign: 'left', bgcolor: m3Tokens.secondaryContainer, color: m3Tokens.onSecondaryContainer }}>
          <Icon sx={{ fontSize: 18 }} />
          <Typography variant="body2" fontWeight={600}>/{name}</Typography>
          <Typography variant="body2" sx={{ minWidth: 0 }}>{hint}</Typography>
        </ButtonBase>
        );
      })}
      <InputBase
        inputRef={field}
        autoFocus={window.matchMedia('(hover: hover)').matches}
        fullWidth
        multiline
        maxRows={10}
        placeholder={dragging ? 'Drop files to attach them' : busy ? 'Add to what Chaski is doing' : 'Message Chaski'}
        value={text}
        onChange={(e) => setText(e.target.value)}
        onPaste={(e) => { if (e.clipboardData.files.length) { e.preventDefault(); attach([...e.clipboardData.files]); } }}
        inputProps={{ 'aria-label': 'Message' }}
        onKeyDown={(e) => {
          if (e.key === 'Tab' && !e.shiftKey && completing) { e.preventDefault(); complete(suggested[0].name); return; }
          if (e.key !== 'Enter' || e.nativeEvent.isComposing) return;
          if (e.shiftKey && !e.altKey) return;
          e.preventDefault();
          submit(!busy ? 'queue' : !e.altKey ? 'steer' : e.shiftKey ? 'interrupt' : 'queue');
        }}
        sx={{ px: 1.25, py: 0.5, fontSize: 16 }}
      />
      {/* The pickers give way to the buttons: long labels are cut short, and on a phone the buttons get a row of their own. */}
      <Stack direction="row" alignItems="center" sx={{ mt: 0.5, columnGap: 0.25, rowGap: 0.5, flexWrap: { xs: 'wrap', md: 'nowrap' } }}>
        <Stack direction="row" alignItems="center" spacing={0.25} sx={{ minWidth: 0 }}>
          <Tooltip title="Attach images or files (or paste, or drop)">
            <IconButton size="small" aria-label="Attach files" loading={uploading > 0} onClick={() => input.current?.click()} sx={{ color: 'text.secondary' }}><AttachIcon sx={{ fontSize: 21 }} /></IconButton>
          </Tooltip>
          <input ref={input} type="file" multiple hidden onChange={(e) => { attach([...(e.target.files ?? [])]); e.target.value = ''; }} />
          {options}
        </Stack>
        <Stack direction="row" alignItems="center" spacing={0.25} sx={{ ml: 'auto', flexShrink: 0 }}>
          {busy && (
            <Tooltip title="Stop">
              <IconButton aria-label="Stop" onClick={onStop} sx={{ width: 44, height: 40, borderRadius: '14px', bgcolor: m3Tokens.secondaryContainer, color: m3Tokens.onSecondaryContainer, '&:hover': { bgcolor: m3Tokens.secondaryContainer } }}><StopIcon fontSize="small" /></IconButton>
            </Tooltip>
          )}
          {(!busy || canSend) && (
            <Tooltip title={sendLabel ? `${sendLabel} (Enter)` : busy ? '' : 'Send (Enter)'}>
              <span>
                {busy && !command ? (
                  <ButtonGroup variant="contained" disableElevation sx={{ ml: 0.5, height: 40, '& .MuiButton-root': { bgcolor: m3Tokens.accent, color: m3Tokens.onAccent, '&:hover': { bgcolor: m3Tokens.accent } }, '& > :first-of-type': { borderRadius: '20px 0 0 20px' }, '& > :last-of-type': { borderRadius: '0 20px 20px 0', px: 0.5, minWidth: 36 } }}>
                    <Tooltip title="Send with the next tool call (Enter)">
                      <Button aria-label="Send with the next tool call" onClick={() => submit('steer')}><SendIcon fontSize="small" /></Button>
                    </Tooltip>
                    <Tooltip title="When to send">
                      <Button aria-label="When to send" aria-haspopup="menu" onClick={(e) => setMenu(e.currentTarget)}><MoreIcon fontSize="small" /></Button>
                    </Tooltip>
                  </ButtonGroup>
                ) : (
                  <IconButton
                    aria-label={sendLabel ? sendLabel : 'Send message'}
                    disabled={!canSend}
                    onClick={() => submit('queue')}
                    sx={{ ml: 0.5, width: 56, height: 40, bgcolor: m3Tokens.accent, color: m3Tokens.onAccent, '&:hover': { bgcolor: m3Tokens.accent }, '&:hover svg': { transform: 'translateY(-2px)' }, '& svg': { transition: `transform ${motion.fast}` }, '&.Mui-disabled': { bgcolor: m3Tokens.surfaceContainerHighest, color: m3Tokens.outline } }}
                  >
                    <SendIcon fontSize="small" />
                  </IconButton>
                )}
              </span>
            </Tooltip>
          )}
        </Stack>
      </Stack>
      <Menu anchorEl={menu} open={Boolean(menu) && busy} onClose={() => setMenu(null)} anchorOrigin={{ vertical: 'top', horizontal: 'right' }} transformOrigin={{ vertical: 'bottom', horizontal: 'right' }}>
        {WHILE_BUSY.map(({ mode, label, keys }) => (
          <MenuItem key={mode} onClick={() => { setMenu(null); submit(mode); }}>
            <ListItemText sx={{ mr: 3 }}>{label}</ListItemText>
            <Typography variant="caption" color="text.secondary">{keys}</Typography>
          </MenuItem>
        ))}
      </Menu>
    </Paper>
  );
}
