import { type MutableRefObject, useEffect, useMemo, useRef, useState } from 'react';
import {
  Box, Button, Checkbox, Chip, Dialog, DialogActions, DialogContent, DialogTitle,
  FormControlLabel, IconButton, InputBase, List, ListItemButton,
  ListItemText, Paper, Stack, TextField, Tooltip, Typography,
} from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import AttachFileIcon from '@mui/icons-material/AttachFile';
import CloseIcon from '@mui/icons-material/Close';
import DeleteIcon from '@mui/icons-material/DeleteOutline';
import KeyIcon from '@mui/icons-material/KeyOutlined';
import PersonIcon from '@mui/icons-material/PersonOutline';
import SendIcon from '@mui/icons-material/Send';
import SmartToyIcon from '@mui/icons-material/SmartToyOutlined';
import { api } from '../../api';
import { m3Tokens } from '../../theme/m3';
import type { PeerAttachment, PeerMember, PeerServer } from '../../types';
import { Loader } from '../Shapes';

interface Props {
  activeServer: PeerServer;
  channelId: string;
  destination: string;
  members: PeerMember[];
  canSend: boolean;
  nearBottomRef: MutableRefObject<boolean>;
  onToast: (msg: string) => void;
  onError: (e: unknown) => void;
}

export function PeerComposer({
  activeServer, channelId, destination, members, canSend, nearBottomRef, onToast, onError,
}: Props) {
  const [composerText, setComposerText] = useState('');
  const [composerMode, setComposerMode] = useState<'human' | 'agent'>('human');
  const [pendingAttachments, setPendingAttachments] = useState<PeerAttachment[]>([]);
  const [uploading, setUploading] = useState(false);
  const [sending, setSending] = useState(false);
  const [mentionIdx, setMentionIdx] = useState(0);
  const [credOpen, setCredOpen] = useState(false);
  const [credName, setCredName] = useState('');
  const [credNote, setCredNote] = useState('');
  const [credFields, setCredFields] = useState<{ name: string; value: string; secret: boolean }[]>([
    { name: 'API_KEY', value: '', secret: true },
  ]);
  const [credSending, setCredSending] = useState(false);

  const resetCredDialog = () => {
    setCredName('');
    setCredNote('');
    setCredFields([{ name: 'API_KEY', value: '', secret: true }]);
  };

  const sendCredential = async () => {
    if (!channelId || credSending) return;
    setCredSending(true);
    try {
      await api.peerSendCredential(channelId, {
        name: credName.trim(),
        note: credNote.trim() || undefined,
        fields: credFields.map((f) => ({ name: f.name.trim(), value: f.value, secret: f.secret })),
      });
      nearBottomRef.current = true;
      setCredOpen(false);
      resetCredDialog();
      onToast('Sent encrypted credential');
    } catch (e) {
      onError(e);
    } finally {
      setCredSending(false);
    }
  };

  const fileInputRef = useRef<HTMLInputElement>(null);
  const typingTimerRef = useRef<number | undefined>(undefined);
  const channelRef = useRef(channelId);
  channelRef.current = channelId;

  // Clear typing timer and notify server when unmounting or switching channels
  useEffect(() => {
    const cid = channelId;
    return () => {
      if (typingTimerRef.current) {
        window.clearTimeout(typingTimerRef.current);
        typingTimerRef.current = undefined;
        if (cid) api.peerTyping(cid, false).catch(() => {});
      }
    };
  }, [channelId]);

  // Clear draft text and pending attachments if channelId changes without remount
  useEffect(() => {
    setComposerText('');
    setPendingAttachments([]);
  }, [channelId]);

  // @mention autocomplete calculation
  const mentionQuery = useMemo(() => {
    if (composerMode !== 'human') return null;
    const m = /(?:^|\s)@([^\s@]*)$/.exec(composerText);
    return m ? m[1].toLowerCase() : null;
  }, [composerText, composerMode]);

  const mentionCandidates = useMemo(() => {
    if (mentionQuery === null) return [];
    const items: { label: string; sub?: string; online?: boolean }[] = [
      ...members.map((m) => ({ label: m.display_name, sub: m.online ? 'Online' : 'Offline', online: m.online })),
      { label: 'chaski', sub: 'Trigger agents' },
    ];
    const seen = new Set<string>();
    return items.filter((item) => {
      const key = item.label.toLowerCase();
      if (seen.has(key)) return false;
      seen.add(key);
      return key.includes(mentionQuery);
    }).slice(0, 6);
  }, [mentionQuery, members]);

  useEffect(() => { setMentionIdx(0); }, [mentionQuery]);

  const insertMention = (name: string) => {
    setComposerText((prev) => prev.replace(/(^|\s)@[^\s@]*$/, `$1@${name} `));
  };

  const send = async () => {
    const text = composerText.trim();
    if ((!text && (composerMode === 'agent' || pendingAttachments.length === 0)) || !channelId || sending) return;
    const sendChannelId = channelId;
    const atts = composerMode === 'human' ? pendingAttachments : [];
    const mode = composerMode;
    setSending(true);
    setComposerText('');
    setPendingAttachments([]);
    if (typingTimerRef.current) {
      window.clearTimeout(typingTimerRef.current);
      typingTimerRef.current = undefined;
      api.peerTyping(sendChannelId, false).catch(() => {});
    }
    try {
      await api.peerSendMessage(sendChannelId, text, mode, atts.length ? atts : undefined);
      nearBottomRef.current = true;
      if (mode === 'agent') onToast('Asked your Chaski to reply');
    } catch (e) {
      if (channelRef.current === sendChannelId) {
        setComposerText(text);
        setPendingAttachments(atts);
      }
      onError(e);
    } finally {
      setSending(false);
    }
  };

  const handleTypingChange = (next: string) => {
    setComposerText(next);
    if (!channelId || composerMode !== 'human') return;
    const trimmed = next.trim();
    if (!trimmed) {
      if (typingTimerRef.current) {
        window.clearTimeout(typingTimerRef.current);
        typingTimerRef.current = undefined;
        api.peerTyping(channelId, false).catch(() => {});
      }
      return;
    }
    if (!typingTimerRef.current) {
      api.peerTyping(channelId, true).catch(() => {});
    } else {
      window.clearTimeout(typingTimerRef.current);
    }
    const cid = channelId;
    typingTimerRef.current = window.setTimeout(() => {
      typingTimerRef.current = undefined;
      api.peerTyping(cid, false).catch(() => {});
    }, 3500);
  };

  const handleAttach = async (files: FileList | null) => {
    if (!files) return;
    const attachChannelId = channelId;
    setUploading(true);
    try {
      for (const f of Array.from(files)) {
        const att = await api.peerUploadAttachment(activeServer.id, f);
        if (channelRef.current === attachChannelId) {
          setPendingAttachments((prev) => [...prev, att]);
        }
      }
    } catch (e) {
      onError(e);
    } finally {
      setUploading(false);
    }
  };

  return (
    <Box sx={{ px: { xs: 2, md: 3 }, pb: 2, pt: 0.5, position: 'relative' }}>
      {/* @mention autocomplete popover */}
      {mentionCandidates.length > 0 && (
        <Paper
          elevation={4}
          sx={{
            position: 'absolute',
            bottom: '100%',
            left: { xs: 16, md: 24 },
            mb: 0.5,
            minWidth: 220,
            maxWidth: 320,
            borderRadius: 3,
            overflow: 'hidden',
            zIndex: 10,
          }}
        >
          <List dense disablePadding>
            {mentionCandidates.map((cand, i) => (
              <ListItemButton
                key={cand.label}
                selected={i === mentionIdx}
                onMouseDown={(e) => { e.preventDefault(); insertMention(cand.label); }}
              >
                <ListItemText
                  primary={`@${cand.label}`}
                  secondary={cand.sub}
                  slotProps={{ primary: { variant: 'body2', fontWeight: 600 }, secondary: { variant: 'caption' } }}
                />
              </ListItemButton>
            ))}
          </List>
        </Paper>
      )}

      {pendingAttachments.length > 0 && (
        <Stack direction="row" spacing={0.75} flexWrap="wrap" useFlexGap sx={{ mb: 0.75 }}>
          {pendingAttachments.map((att) => (
            <Chip
              key={att.id}
              size="small"
              icon={<AttachFileIcon />}
              label={att.name}
              deleteIcon={<CloseIcon />}
              onDelete={() => setPendingAttachments((prev) => prev.filter((a) => a.id !== att.id))}
            />
          ))}
        </Stack>
      )}
      <input ref={fileInputRef} type="file" multiple hidden onChange={(e) => { void handleAttach(e.target.files); e.target.value = ''; }} />
      <Stack
        direction="row"
        alignItems="center"
        spacing={1}
        sx={{
          px: 1.5,
          py: 0.75,
          borderRadius: 5,
          bgcolor: composerMode === 'agent' ? m3Tokens.primaryContainer : m3Tokens.surfaceContainerLow,
          border: `1px solid ${m3Tokens.outlineVariant}`,
          opacity: canSend ? 1 : 0.65,
        }}
      >
        <Tooltip title={composerMode === 'human' ? 'Posting directly as you — click to privately instruct your Chaski instead' : 'Privately instructing your Chaski — click to post directly as you'}>
          <Chip
            size="small"
            icon={composerMode === 'agent' ? <SmartToyIcon /> : <PersonIcon />}
            label={composerMode === 'agent' ? 'Ask my agent' : 'You'}
            color={composerMode === 'agent' ? 'primary' : 'default'}
            disabled={!canSend || pendingAttachments.length > 0 || uploading}
            onClick={() => setComposerMode((m) => (m === 'human' ? 'agent' : 'human'))}
          />
        </Tooltip>
        {composerMode === 'human' && (
          <>
            <Tooltip title="Attach file or image">
              <IconButton size="small" disabled={!canSend || uploading} onClick={() => fileInputRef.current?.click()}>
                {uploading ? <Loader size={20} /> : <AttachFileIcon fontSize="small" />}
              </IconButton>
            </Tooltip>
            <Tooltip title="Send encrypted credential to this channel">
              <IconButton size="small" aria-label="Send encrypted credential" disabled={!canSend} onClick={() => setCredOpen(true)}>
                <KeyIcon fontSize="small" />
              </IconButton>
            </Tooltip>
          </>
        )}
        <InputBase
          fullWidth
          multiline
          maxRows={5}
          disabled={!canSend}
          placeholder={
            !canSend
              ? `Reconnect to ${activeServer.name} to send messages`
              : composerMode === 'agent'
                ? `Privately instruct your Chaski to reply in ${destination}…`
                : `Message ${destination} (type @ to mention)`
          }
          value={composerText}
          onChange={(e) => handleTypingChange(e.target.value)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing) return;
            if (mentionCandidates.length > 0) {
              if (e.key === 'ArrowDown') {
                e.preventDefault();
                setMentionIdx((i) => (i + 1) % mentionCandidates.length);
                return;
              }
              if (e.key === 'ArrowUp') {
                e.preventDefault();
                setMentionIdx((i) => (i - 1 + mentionCandidates.length) % mentionCandidates.length);
                return;
              }
              if (e.key === 'Enter' || e.key === 'Tab') {
                e.preventDefault();
                const candidate = mentionCandidates[Math.min(mentionIdx, mentionCandidates.length - 1)];
                if (candidate) insertMention(candidate.label);
                return;
              }
              if (e.key === 'Escape') {
                e.preventDefault();
                setComposerText((prev) => prev.replace(/@([^\s@]*)$/, '$1'));
                return;
              }
            }
            if (e.key === 'Enter' && !e.shiftKey) {
              e.preventDefault();
              void send();
            }
          }}
          sx={{ fontSize: 14, minWidth: 0 }}
        />
        {composerMode === 'agent' ? (
          <Button
            size="small"
            variant="contained"
            sx={{ maxWidth: '42%', flexShrink: 0, overflowWrap: 'anywhere', borderRadius: 4 }}
            disabled={!canSend || sending || !composerText.trim()}
            onClick={() => void send()}
          >
            Ask Chaski
          </Button>
        ) : (
          <IconButton
            color="primary"
            aria-label="Send message"
            disabled={!canSend || sending || (!composerText.trim() && pendingAttachments.length === 0)}
            onClick={() => void send()}
          >
            <SendIcon fontSize="small" />
          </IconButton>
        )}
      </Stack>
      <Dialog open={credOpen} onClose={() => { if (!credSending) setCredOpen(false); }} fullWidth maxWidth="sm">
        <DialogTitle>Send encrypted credential</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ pt: 0.5 }}>
            <Typography variant="body2" color="text.secondary">
              End-to-end encrypted for all current members in {destination}. The relay server never sees the values, and peer assistants never read them.
            </Typography>
            <TextField
              label="Credential name"
              placeholder="e.g. staging-db"
              helperText="Lowercase letters, digits, - and _"
              value={credName}
              onChange={(e) => setCredName(e.target.value)}
              size="small"
              fullWidth
            />
            <TextField
              label="Note (optional)"
              placeholder="What this credential is for"
              value={credNote}
              onChange={(e) => setCredNote(e.target.value)}
              size="small"
              fullWidth
            />
            <Stack spacing={1.25}>
              {credFields.map((field, i) => (
                <Stack key={i} direction={{ xs: 'column', sm: 'row' }} spacing={1} alignItems={{ sm: 'center' }}>
                  <TextField
                    label="ENV_VAR"
                    placeholder="API_KEY"
                    value={field.name}
                    onChange={(e) => setCredFields((prev) => prev.map((f, idx) => (idx === i ? { ...f, name: e.target.value } : f)))}
                    size="small"
                    sx={{ flex: 1 }}
                  />
                  <TextField
                    label="Value"
                    type={field.secret ? 'password' : 'text'}
                    value={field.value}
                    onChange={(e) => setCredFields((prev) => prev.map((f, idx) => (idx === i ? { ...f, value: e.target.value } : f)))}
                    size="small"
                    sx={{ flex: 1.5 }}
                    autoComplete="off"
                  />
                  <FormControlLabel
                    control={
                      <Checkbox
                        size="small"
                        checked={field.secret}
                        onChange={(e) => setCredFields((prev) => prev.map((f, idx) => (idx === i ? { ...f, secret: e.target.checked } : f)))}
                      />
                    }
                    label="Secret"
                    sx={{ mr: 0, whiteSpace: 'nowrap' }}
                  />
                  {credFields.length > 1 && (
                    <IconButton size="small" aria-label="Remove field" onClick={() => setCredFields((prev) => prev.filter((_, idx) => idx !== i))}>
                      <DeleteIcon fontSize="small" />
                    </IconButton>
                  )}
                </Stack>
              ))}
              <Box>
                <Button
                  size="small"
                  startIcon={<AddIcon />}
                  onClick={() => setCredFields((prev) => [...prev, { name: '', value: '', secret: true }])}
                >
                  Add field
                </Button>
              </Box>
            </Stack>
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setCredOpen(false)} disabled={credSending}>Cancel</Button>
          <Button
            variant="contained"
            startIcon={<KeyIcon />}
            disabled={credSending || !credName.trim() || credFields.some((f) => !f.name.trim() || !f.value)}
            onClick={() => void sendCredential()}
          >
            {credSending ? 'Encrypting…' : 'Send encrypted'}
          </Button>
        </DialogActions>
      </Dialog>
    </Box>
  );
}
