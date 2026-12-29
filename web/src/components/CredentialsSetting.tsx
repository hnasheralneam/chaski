import { useEffect, useState } from 'react';
import { Button } from '@mui/material';
import KeyIcon from '@mui/icons-material/KeyOutlined';
import { api } from '../api';
import type { SavedCredential } from '../types';
import { ConfirmDialog } from './ConfirmDialog';
import { SettingGroup, SettingRow } from './SettingRows';
import { ShapeIcon } from './Shapes';

/** Lists saved credentials without their values, and removes them. */
export function CredentialsSetting({ version, onError }: { version: number; onError: (e: unknown) => void }) {
  const [list, setList] = useState<SavedCredential[]>();
  const [removing, setRemoving] = useState('');

  useEffect(() => {
    let current = true;
    api.credentials().then((r) => { if (current) setList(r.credentials); }).catch(onError);
    return () => { current = false; };
  }, [version, onError]);

  const remove = async (name: string) => {
    setRemoving('');
    try {
      await api.removeCredential(name);
      setList((prev) => prev?.filter((c) => c.name !== name));
    } catch (e) {
      onError(e);
    }
  };

  const key = <ShapeIcon size={40} tone={list?.length ? 'secondary' : 'neutral'}><KeyIcon /></ShapeIcon>;
  return (
    <>
      <SettingGroup>
        {list?.length === 0 && <SettingRow leading={key} title="None saved" hint="Chaski asks for one when a task needs it." />}
        {list?.map((c) => (
          <SettingRow
            key={c.name} leading={key} title={c.name} hint={c.fields.join(', ')}
            control={<Button color="error" aria-label={`Remove ${c.name}`} onClick={() => setRemoving(c.name)}>Remove</Button>}
          />
        ))}
      </SettingGroup>
      <ConfirmDialog
        open={Boolean(removing)}
        title={`Remove ${removing}?`}
        body="Its values are deleted from this server. Commands that are already running keep them until they end."
        confirmLabel="Remove"
        onConfirm={() => remove(removing)}
        onClose={() => setRemoving('')}
      />
    </>
  );
}
