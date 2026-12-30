import { memo, type MutableRefObject, useEffect, useRef, useState } from 'react';
import {
  Box, Button, Chip, Divider, IconButton, Stack, Tooltip, Typography,
} from '@mui/material';
import AttachFileIcon from '@mui/icons-material/AttachFile';
import CheckCircleIcon from '@mui/icons-material/CheckCircleOutline';
import ContentCopyIcon from '@mui/icons-material/ContentCopyOutlined';
import ForumIcon from '@mui/icons-material/ForumOutlined';
import KeyboardArrowDownIcon from '@mui/icons-material/KeyboardArrowDown';
import LockIcon from '@mui/icons-material/LockOutlined';
import MenuBookIcon from '@mui/icons-material/MenuBookOutlined';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import SmartToyIcon from '@mui/icons-material/SmartToyOutlined';
import WebAssetIcon from '@mui/icons-material/WebAssetOutlined';
import { api } from '../../api';
import { copyText } from '../../lib/clipboard';
import { m3Tokens } from '../../theme/m3';
import type { PeerChannel, PeerMessage, PeerServer } from '../../types';
import { Markdown } from '../Markdown';
import { extractSiteUrls, extractWikiRefs, formatDayLabel, formatTime, sameDay, withinMinutes } from './helpers';
import { Loader } from '../Shapes';

interface Props {
  activeServer: PeerServer;
  activeChannel: PeerChannel;
  destination: string;
  target: [string, string, string];
  messages: PeerMessage[];
  requestsCount: number;
  loadingMessages: boolean;
  nearBottomRef: MutableRefObject<boolean>;
  unreadBelow: boolean;
  setUnreadBelow: (v: boolean) => void;
  initialScrollDoneForRef: MutableRefObject<string>;
  onOpenWiki?: (slug: string) => void;
  onOpenSite?: (url: string) => void;
  onDiscuss?: (msg: PeerMessage) => void;
  onToast: (msg: string) => void;
}

export const PeerMessageStream = memo(function PeerMessageStream({
  activeServer, activeChannel, destination, target, messages, requestsCount,
  loadingMessages, nearBottomRef, unreadBelow, setUnreadBelow,
  initialScrollDoneForRef, onOpenWiki, onOpenSite, onDiscuss, onToast,
}: Props) {
  const streamRef = useRef<HTMLDivElement>(null);
  const endRef = useRef<HTMLDivElement>(null);
  const channelId = activeChannel.id;
  const [savingCredId, setSavingCredId] = useState<string | null>(null);
  const [savedCredIds, setSavedCredIds] = useState<Record<string, string>>({});

  const handleSaveCredential = async (msgId: string) => {
    if (savingCredId) return;
    setSavingCredId(msgId);
    try {
      const res = await api.peerSaveCredential(channelId, msgId);
      setSavedCredIds((prev) => ({ ...prev, [msgId]: res.name }));
      onToast(`Saved credential "${res.name}" — your agent can now use it`);
    } catch (e) {
      onToast(e instanceof Error ? e.message : 'Could not save credential');
    } finally {
      setSavingCredId(null);
    }
  };

  const handleStreamScroll = () => {
    const el = streamRef.current;
    if (!el) return;
    const dist = el.scrollHeight - el.scrollTop - el.clientHeight;
    nearBottomRef.current = dist < 140;
    if (nearBottomRef.current && unreadBelow) setUnreadBelow(false);
  };

  // Smart scrolling: instant on channel open, smooth on new messages only if near bottom
  useEffect(() => {
    if (!channelId || loadingMessages) return;
    if (activeServer.fingerprint === target[0] && activeChannel.remote_id === target[1] && target[2]) {
      const sourceEl = document.getElementById('peer-' + target[2]);
      if (sourceEl && sourceEl.dataset.focused !== 'true') {
        sourceEl.dataset.focused = 'true';
        sourceEl.scrollIntoView({ block: 'center' });
        initialScrollDoneForRef.current = channelId;
      } else if (!sourceEl && messages.length > 0 && initialScrollDoneForRef.current !== channelId) {
        initialScrollDoneForRef.current = channelId;
        onToast('Source message unavailable');
      }
      return;
    }
    if (initialScrollDoneForRef.current !== channelId) {
      initialScrollDoneForRef.current = channelId;
      endRef.current?.scrollIntoView({ behavior: 'auto' });
      nearBottomRef.current = true;
      setUnreadBelow(false);
    } else if (nearBottomRef.current) {
      endRef.current?.scrollIntoView({ behavior: 'smooth' });
    }
  }, [messages.length, requestsCount, channelId, loadingMessages, target, activeServer.fingerprint, activeChannel.remote_id, initialScrollDoneForRef, nearBottomRef, setUnreadBelow, onToast]);

  return (
    <>
      <Box
        ref={streamRef}
        onScroll={handleStreamScroll}
        sx={{ flex: 1, overflow: 'auto', px: { xs: 2, md: 3 }, py: 2 }}
      >
        {loadingMessages && messages.length === 0 ? (
          <Stack alignItems="center" justifyContent="center" sx={{ py: 6 }}>
            <Loader size={28} />
          </Stack>
        ) : (
          <Stack spacing={0.75}>
            {messages.map((m, idx) => {
              const prev = idx > 0 ? messages[idx - 1] : null;
              const showDay = !prev || !sameDay(prev.created_at, m.created_at);
              const grouped = Boolean(
                !showDay && prev &&
                prev.sender_id === m.sender_id &&
                prev.sender_type === m.sender_type &&
                withinMinutes(prev.created_at, m.created_at, 5),
              );
              const wikiRefs = extractWikiRefs(m.body || '');
              const siteUrls = extractSiteUrls(m.body || '');
              const highlighted = String(m.remote_seq) === target[2] && activeChannel.remote_id === target[1];

              return (
                <Box key={m.id}>
                  {showDay && (
                    <Divider sx={{ my: 1.5 }}>
                      <Typography variant="caption" color="text.secondary" fontWeight={600}>
                        {formatDayLabel(m.created_at)}
                      </Typography>
                    </Divider>
                  )}
                  <Stack
                    id={'peer-' + m.remote_seq}
                    alignItems={m.is_self ? 'flex-end' : 'flex-start'}
                    sx={{
                      mt: grouped ? 0.25 : 1.25,
                      p: highlighted ? 0.75 : 0,
                      borderRadius: 3,
                      outline: highlighted ? '2px solid' : undefined,
                      outlineColor: 'primary.main',
                      '& .msg-actions': { opacity: 0, transition: 'opacity 120ms ease' },
                      '&:hover .msg-actions, &:focus-within .msg-actions': { opacity: 1 },
                    }}
                  >
                    {!grouped && (
                      <Stack direction="row" alignItems="center" spacing={0.75} sx={{ mb: 0.35, px: 0.5 }}>
                        <Typography variant="caption" fontWeight={700}>{m.sender_name}</Typography>
                        {m.sender_type === 'agent' && (
                          <Chip
                            size="small"
                            icon={<SmartToyIcon sx={{ fontSize: 12 }} />}
                            label="Agent"
                            sx={{ height: 18, fontSize: 10 }}
                          />
                        )}
                        <Tooltip title={new Date(m.created_at).toLocaleString()}>
                          <Typography variant="caption" color="text.secondary" sx={{ fontSize: 11 }}>
                            {formatTime(m.created_at)}
                          </Typography>
                        </Tooltip>
                      </Stack>
                    )}
                    <Stack direction={m.is_self ? 'row-reverse' : 'row'} alignItems="center" spacing={0.5} sx={{ maxWidth: '85%' }}>
                      <Box
                        sx={{
                          px: 2,
                          py: 1,
                          borderRadius: m.is_self ? '18px 18px 6px 18px' : '18px 18px 18px 6px',
                          bgcolor: m.is_self ? m3Tokens.secondaryContainer : m3Tokens.surfaceContainerHigh,
                          color: m.is_self ? m3Tokens.onSecondaryContainer : m3Tokens.onSurface,
                          wordBreak: 'break-word',
                          '& > div': { fontSize: 14, lineHeight: 1.5 },
                          '& p': { my: 0.35 },
                          '& p:first-of-type': { mt: 0 },
                          '& p:last-of-type': { mb: 0 },
                          '& pre': { my: 0.75 },
                          '& ul, & ol': { my: 0.5, pl: 2.5 },
                        }}
                      >
                        {m.credential ? (
                          <Stack spacing={1} sx={{ minWidth: 220, maxWidth: 340 }}>
                            <Stack direction="row" spacing={0.75} alignItems="center">
                              <LockIcon sx={{ fontSize: 16, color: 'primary.main' }} />
                              <Typography variant="body2" fontWeight={700}>
                                {m.credential.can_decrypt && m.credential.name
                                  ? m.credential.name
                                  : 'Encrypted credential'}
                              </Typography>
                            </Stack>
                            {m.credential.can_decrypt ? (
                              <>
                                {m.credential.note && (
                                  <Typography variant="caption" color="text.secondary">
                                    {m.credential.note}
                                  </Typography>
                                )}
                                {m.credential.field_names && m.credential.field_names.length > 0 && (
                                  <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap>
                                    {m.credential.field_names.map((fn) => (
                                      <Chip key={fn} size="small" variant="outlined" label={fn} sx={{ height: 20, fontSize: 10, fontFamily: 'monospace' }} />
                                    ))}
                                  </Stack>
                                )}
                                <Stack direction="row" spacing={1} alignItems="center" sx={{ pt: 0.25 }}>
                                  {savedCredIds[m.id] || m.credential.saved ? (
                                    <Chip
                                      size="small"
                                      color="success"
                                      variant="outlined"
                                      icon={<CheckCircleIcon sx={{ fontSize: 14 }} />}
                                      label="Saved for your agent"
                                      sx={{ height: 24, fontSize: 11 }}
                                    />
                                  ) : (
                                    <Button
                                      size="small"
                                      variant="contained"
                                      disabled={savingCredId === m.id}
                                      onClick={() => void handleSaveCredential(m.id)}
                                      sx={{ py: 0.25, minHeight: 26, fontSize: 11 }}
                                    >
                                      {savingCredId === m.id ? 'Saving…' : 'Save credential'}
                                    </Button>
                                  )}
                                  <Typography variant="caption" color="text.secondary">
                                    E2E encrypted
                                  </Typography>
                                </Stack>
                              </>
                            ) : (
                              <Typography variant="caption" color="text.secondary">
                                Encrypted for {m.credential.recipients} recipient{m.credential.recipients === 1 ? '' : 's'} — not addressed to your key.
                              </Typography>
                            )}
                          </Stack>
                        ) : (
                          m.body && <Markdown text={m.body} />
                        )}
                        {m.attachments && m.attachments.length > 0 && (
                          <Stack spacing={1} sx={{ mt: m.body ? 1 : 0 }}>
                            {m.attachments.map((att) => {
                              const url = api.peerAttachmentURL(activeServer.id, att.id);
                              return att.content_type.startsWith('image/') ? (
                                <Box key={att.id} component="a" href={url} target="_blank" rel="noreferrer" sx={{ display: 'block', minWidth: 24, minHeight: 24 }}>
                                  <Box component="img" src={url} alt={att.name} sx={{ maxWidth: 280, maxHeight: 220, borderRadius: 2, display: 'block' }} />
                                </Box>
                              ) : (
                                <Chip key={att.id} component="a" href={url} target="_blank" rel="noreferrer" clickable size="small" icon={<AttachFileIcon />} label={att.name} />
                              );
                            })}
                          </Stack>
                        )}
                        {wikiRefs.length > 0 && onOpenWiki && (
                          <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap sx={{ mt: 0.75 }}>
                            {wikiRefs.map((slug) => (
                              <Chip key={slug} size="small" variant="outlined" icon={<MenuBookIcon sx={{ fontSize: 14 }} />} label={slug} onClick={() => onOpenWiki(slug)} sx={{ height: 22, fontSize: 11 }} />
                            ))}
                          </Stack>
                        )}
                        {siteUrls.length > 0 && (
                          <Stack spacing={0.75} sx={{ mt: 0.75 }}>
                            {siteUrls.map((url) => (
                              <Stack
                                key={url}
                                direction="row"
                                alignItems="center"
                                spacing={1}
                                sx={{ px: 1.25, py: 0.75, borderRadius: 2, border: `1px solid ${m3Tokens.outlineVariant}`, bgcolor: m3Tokens.surfaceContainerLow }}
                              >
                                <WebAssetIcon sx={{ fontSize: 16, color: 'primary.main' }} />
                                <Typography variant="caption" sx={{ flex: 1, minWidth: 0 }} noWrap>{url}</Typography>
                                {onOpenSite && (
                                  <Button size="small" variant="outlined" onClick={() => onOpenSite(url)} sx={{ py: 0.25, minHeight: 26, fontSize: 11 }}>
                                    Open beside chat
                                  </Button>
                                )}
                                <Tooltip title="Open full page">
                                  <IconButton size="small" onClick={() => window.open(url, '_blank', 'noopener,noreferrer')}>
                                    <OpenInNewIcon sx={{ fontSize: 14 }} />
                                  </IconButton>
                                </Tooltip>
                              </Stack>
                            ))}
                          </Stack>
                        )}
                      </Box>
                      <Stack direction="row" className="msg-actions" sx={{ flexShrink: 0 }}>
                        {m.body && (
                          <Tooltip title="Copy">
                            <IconButton
                              size="small"
                              aria-label="Copy message"
                              onClick={() => {
                                void copyText(m.body).then((ok) => { if (ok) onToast('Copied'); });
                              }}
                            >
                              <ContentCopyIcon sx={{ fontSize: 14 }} />
                            </IconButton>
                          </Tooltip>
                        )}
                        {onDiscuss && (
                          <Tooltip title="Discuss privately with Chaski">
                            <IconButton
                              size="small"
                              aria-label="Discuss privately"
                              onClick={() => onDiscuss(m)}
                            >
                              <ForumIcon sx={{ fontSize: 14 }} />
                            </IconButton>
                          </Tooltip>
                        )}
                      </Stack>
                    </Stack>
                  </Stack>
                </Box>
              );
            })}
            {messages.length === 0 && (
              <Stack alignItems="center" spacing={0.75} sx={{ py: 6, textAlign: 'center' }}>
                <Typography variant="body2" color="text.secondary">
                  No messages yet in {destination}.
                </Typography>
                <Typography variant="caption" color="text.secondary">
                  Mention <code>@{activeServer.display_name}</code> or <code>@chaski</code> to summon agents, or switch to “Ask my agent” to privately instruct yours.
                </Typography>
              </Stack>
            )}
            <div ref={endRef} />
          </Stack>
        )}
      </Box>

      {/* Jump to latest pill when scrolled up */}
      {unreadBelow && (
        <Button
          size="small"
          variant="contained"
          endIcon={<KeyboardArrowDownIcon />}
          onClick={() => {
            nearBottomRef.current = true;
            setUnreadBelow(false);
            endRef.current?.scrollIntoView({ behavior: 'smooth' });
          }}
          sx={{ position: 'absolute', bottom: 88, left: '50%', transform: 'translateX(-50%)', borderRadius: 5, zIndex: 2 }}
        >
          New messages
        </Button>
      )}
    </>
  );
});
