import { type MutableRefObject, useEffect, useMemo, useRef, useState } from 'react';
import {
  Box, Button, Chip, IconButton, InputBase, List, ListItemButton,
  ListItemText, Paper, Stack, Tooltip,
} from '@mui/material';
import AttachFileIcon from '@mui/icons-material/AttachFile';
import CloseIcon from '@mui/icons-material/Close';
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
          <Tooltip title="Attach file or image">
            <IconButton size="small" disabled={!canSend || uploading} onClick={() => fileInputRef.current?.click()}>
              {uploading ? <Loader size={20} /> : <AttachFileIcon fontSize="small" />}
            </IconButton>
          </Tooltip>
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
    </Box>
  );
}
