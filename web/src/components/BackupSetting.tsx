import { useEffect, useRef, useState } from 'react';
import { Button, Stack, Typography } from '@mui/material';
import ExportIcon from '@mui/icons-material/FileDownloadOutlined';
import ImportIcon from '@mui/icons-material/FileUploadOutlined';
import { api, backupURL, type ImportResult, UnauthorizedError } from '../api';
import { ConfirmDialog } from './ConfirmDialog';
import { SettingGroup, SettingRow } from './SettingRows';
import { Loader, ShapeIcon } from './Shapes';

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
    <>
      <SettingGroup>
        <SettingRow
          title="Export" leading={<ShapeIcon size={40}><ExportIcon /></ShapeIcon>} wide
          hint="The file contains your API keys and saved logins, so keep it private. It includes the workspace with all uploads, and the project and site folders elsewhere that sessions, schedules, and sites use, so it can be large."
          control={<Button variant="contained" component="a" href={backupURL} download disabled={Boolean(stage)}>Export zip</Button>}
        />
        <SettingRow
          title="Import" leading={<ShapeIcon size={40}><ImportIcon /></ShapeIcon>} wide
          hint="Replaces what is here. A project folder that is already on this machine is never changed; missing ones are put in the workspace. If two copies run at once, both run your scheduled tasks and answer on Discord."
          control={<Button variant="tonal" disabled={Boolean(stage)} onClick={() => input.current?.click()}>Import zip…</Button>}
        >
          {stage ? <Stack direction="row" spacing={1.5} alignItems="center" role="status"><Loader size={24} /><Typography variant="body2">{stage}</Typography></Stack> : last && (
            <Typography variant="body2" color={last.error ? 'error' : 'text.secondary'} sx={{ overflowWrap: 'anywhere' }}>
              {last.error
                ? `The import on ${new Date(last.at).toLocaleString()} failed: ${last.error}`
                : `Last import: ${new Date(last.at).toLocaleString()}. What was here before is in ${last.before}.`}
            </Typography>
          )}
        </SettingRow>
      </SettingGroup>
      <input ref={input} type="file" accept=".zip,application/zip" hidden onChange={(e) => { setFile(e.target.files?.[0] ?? null); e.target.value = ''; }} />
      <ConfirmDialog
        open={Boolean(file)}
        title="Replace everything with this backup?"
        body={`Sessions, settings, tools, plugins, and the workspace are replaced with those in ${file?.name ?? ''}. Running work stops and Chaski restarts. What is here now is saved on the server first. The access token stays the same.`}
        confirmLabel="Import"
        onConfirm={() => { if (file) void run(file); }}
        onClose={() => setFile(null)}
      />
    </>
  );
}
