import { useEffect, useRef, useState } from 'react';
import { Button, CircularProgress, Stack, Typography } from '@mui/material';
import { api, backupURL, type ImportResult, UnauthorizedError } from '../api';
import { ConfirmDialog } from './ConfirmDialog';

/** Waits for the restarted server to report an import other than the previous one. */
async function importDone(previous: string | undefined): Promise<ImportResult> {
  for (;;) {
    await new Promise((resolve) => setTimeout(resolve, 1500));
    try {
      const last = await api.lastImport();
      if (last && last.at !== previous) return last;
    } catch (e) {
      if (e instanceof UnauthorizedError) throw e;
      // It is restarting.
    }
  }
}

export function BackupSetting({ onError }: { onError: (e: unknown) => void }) {
  const input = useRef<HTMLInputElement>(null);
  const [file, setFile] = useState<File | null>(null);
  const [stage, setStage] = useState<'' | 'Uploading and checking the backup…' | 'Importing. Chaski restarts and this page reloads when it is done…'>('');
  const [last, setLast] = useState<ImportResult | null>(null);

  useEffect(() => { api.lastImport().then(setLast).catch(onError); }, [onError]);

  const run = async (backup: File) => {
    setFile(null);
    setStage('Uploading and checking the backup…');
    try {
      const previous = (await api.lastImport())?.at;
      await api.importBackup(backup);
      setStage('Importing. Chaski restarts and this page reloads when it is done…');
      const result = await importDone(previous);
      if (!result.error) {
        window.location.reload();
        return;
      }
      setLast(result);
    } catch (e) {
      onError(e);
    }
    setStage('');
  };

  return (
    <Stack spacing={1.5} alignItems="flex-start">
      <Stack direction="row" spacing={1}>
        <Button variant="contained" size="small" component="a" href={backupURL} download disabled={Boolean(stage)}>Export zip</Button>
        <Button variant="outlined" size="small" disabled={Boolean(stage)} onClick={() => input.current?.click()}>Import zip…</Button>
        <input ref={input} type="file" accept=".zip,application/zip" hidden onChange={(e) => { setFile(e.target.files?.[0] ?? null); e.target.value = ''; }} />
      </Stack>
      {stage && <Stack direction="row" spacing={1} alignItems="center" role="status"><CircularProgress size={16} /><Typography variant="body2">{stage}</Typography></Stack>}
      {!stage && last && (
        <Typography variant="body2" color={last.error ? 'error' : 'text.secondary'} sx={{ overflowWrap: 'anywhere' }}>
          {last.error
            ? `The import on ${new Date(last.at).toLocaleString()} failed: ${last.error}`
            : `Last import: ${new Date(last.at).toLocaleString()}. What was here before is in ${last.before}.`}
        </Typography>
      )}
      <Typography variant="caption" color="text.secondary">
        The file contains your API keys and saved logins, so keep it private. Project folders outside the workspace are not included. If two copies run at once, both run your scheduled tasks and answer on Discord.
      </Typography>
      <ConfirmDialog
        open={Boolean(file)}
        title="Replace everything with this backup?"
        body={`Sessions, settings, tools, plugins, and the workspace are replaced with those in ${file?.name ?? ''}. Running work stops and Chaski restarts. What is here now is saved on the server first. The access token stays the same.`}
        confirmLabel="Import"
        onConfirm={() => { if (file) void run(file); }}
        onClose={() => setFile(null)}
      />
    </Stack>
  );
}
