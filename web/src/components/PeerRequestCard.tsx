import { useState } from 'react';
import { Box, Button, Chip, Stack, TextField, Typography } from '@mui/material';
import type { PeerRequest } from '../types';
import { m3Tokens } from '../theme/m3';

interface Props {
  request: PeerRequest;
  isDM: boolean;
  serverName: string;
  onResolve: (id: string, body: { action: string; slugs?: string[]; custom_text?: string }) => Promise<void>;
}

export function PeerRequestCard({ request, isDM, serverName, onResolve }: Props) {
  const [selectedSlugs, setSelectedSlugs] = useState<string[]>(request.candidate_slugs || []);
  const [replyText, setReplyText] = useState(request.draft_answer || '');
  const [busy, setBusy] = useState(false);

  const toggleSlug = (slug: string) => {
    setSelectedSlugs((prev) => (prev.includes(slug) ? prev.filter((s) => s !== slug) : [...prev, slug]));
  };

  const act = async (action: string, custom_text?: string) => {
    setBusy(true);
    try {
      await onResolve(request.id, { action, slugs: selectedSlugs, custom_text });
    } finally {
      setBusy(false);
    }
  };

  return (
    <Box sx={{ p: 2, borderRadius: 4, bgcolor: m3Tokens.primaryContainer, color: m3Tokens.onPrimaryContainer }}>
      <Stack spacing={1.25}>
        <Typography variant="subtitle2" fontWeight={700}>
          Chaski wants to share info with {request.requester_name}
        </Typography>
        <Typography variant="body2">
          Asked: “{request.question}”
        </Typography>
        {request.candidate_slugs?.length > 0 && (
          <Stack direction="row" alignItems="center" flexWrap="wrap" gap={0.75}>
            <Typography variant="caption" fontWeight={600}>Wiki pages:</Typography>
            {request.candidate_slugs.map((sl) => (
              <Chip
                key={sl}
                size="small"
                label={sl}
                color={selectedSlugs.includes(sl) ? 'primary' : 'default'}
                variant={selectedSlugs.includes(sl) ? 'filled' : 'outlined'}
                onClick={() => toggleSlug(sl)}
              />
            ))}
          </Stack>
        )}
        <TextField
          size="small"
          multiline
          maxRows={4}
          fullWidth
          placeholder="Optional one-time reply (edit draft or write a custom note without sharing a full page)"
          value={replyText}
          onChange={(e) => setReplyText(e.target.value)}
          sx={{ bgcolor: m3Tokens.surface, borderRadius: 2 }}
        />
        <Stack direction="row" flexWrap="wrap" gap={1}>
          {replyText.trim() && (
            <Button size="small" variant="contained" disabled={busy} onClick={() => act('reply_custom', replyText.trim())}>
              Send note once
            </Button>
          )}
          {selectedSlugs.length > 0 && (
            <>
              <Button size="small" variant="outlined" disabled={busy} onClick={() => act('allow_once')}>
                Allow page once
              </Button>
              {isDM && (
                <Button size="small" variant="outlined" disabled={busy} onClick={() => act('allow_user')}>
                  Always for {request.requester_name}
                </Button>
              )}
              <Button size="small" variant="outlined" disabled={busy} onClick={() => act('allow_server')}>
                Always for {serverName}
              </Button>
            </>
          )}
          <Button size="small" color="inherit" disabled={busy} onClick={() => act('deny')}>
            Deny
          </Button>
        </Stack>
      </Stack>
    </Box>
  );
}
