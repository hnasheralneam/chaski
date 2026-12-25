import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, Link, List, ListItemButton, ListItemText, Stack, TextField, Typography } from '@mui/material';
import { api, type Provider } from '../api';
import { matchesQuery, type DiscoveredModel } from '../lib/models';
import type { Endpoint } from '../lib/settings';
import { SearchField } from './SearchField';
import { Loader } from './Shapes';

interface Props {
  /** The endpoint to edit, or null to add one. */
  endpoint: Endpoint | null;
  /** Names in use, so that a second key for the same service gets one of its own. */
  names: string[];
  onSaved: (id: string, endpoints: Endpoint[], models: DiscoveredModel[]) => void;
  onClose: () => void;
}

const CUSTOM: Provider = { id: '', name: '', base_url: '', popular: false };

/** Adds a model service: first which one, from the public list, and then its key. */
export function EndpointDialog({ endpoint, names, onSaved, onClose }: Props) {
  const [provider, setProvider] = useState<Provider | null>(endpoint ? CUSTOM : null);
  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="sm">
      {provider
        ? <EndpointForm provider={provider} endpoint={endpoint} names={names} onSaved={onSaved} onClose={onClose} onBack={endpoint ? undefined : () => setProvider(null)} />
        : <ProviderList onPick={setProvider} onClose={onClose} />}
    </Dialog>
  );
}

function ProviderList({ onPick, onClose }: { onPick: (p: Provider) => void; onClose: () => void }) {
  const [providers, setProviders] = useState<Provider[] | null>(null);
  const [problem, setProblem] = useState('');
  const [query, setQuery] = useState('');
  useEffect(() => {
    let current = true;
    api.providers().then(
      (r) => { if (current) { setProviders(r.providers); setProblem(r.problem ?? ''); } },
      (e) => { if (current) { setProviders([]); setProblem(e.message); } },
    );
    return () => { current = false; };
  }, []);
  const shown = useMemo(() => providers?.filter((p) => matchesQuery(query, p.name, p.id, p.base_url)), [providers, query]);

  return (
    <>
      <DialogTitle>Add a model endpoint</DialogTitle>
      <DialogContent sx={{ pb: 0 }}>
        <Box sx={{ pt: 0.5 }}><SearchField label="Search providers" value={query} onChange={setQuery} /></Box>
        {problem && <Typography role="alert" variant="caption" color="error" component="p" sx={{ mt: 1 }}>Only a few providers are shown. {problem}</Typography>}
        <List dense sx={{ height: 'min(420px, 50dvh)', overflow: 'auto', my: 1 }}>
          <ListItemButton onClick={() => onPick(CUSTOM)}>
            <ListItemText primary="Other address" secondary="Ollama, vLLM, LiteLLM, or anything else that speaks the OpenAI API" />
          </ListItemButton>
          {!shown && <Box sx={{ display: 'grid', placeItems: 'center', py: 6 }}><Loader label="Loading providers" /></Box>}
          {shown?.map((p) => (
            <ListItemButton key={p.id} onClick={() => onPick(p)}>
              <ListItemText primary={p.name} secondary={p.base_url} slotProps={{ secondary: { noWrap: true } }} />
            </ListItemButton>
          ))}
          {shown?.length === 0 && <Typography variant="body2" color="text.secondary" sx={{ px: 2, py: 1 }}>No provider matches. You can still add it by its address.</Typography>}
        </List>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Typography variant="caption" color="text.secondary" sx={{ flex: 1 }}>Provider list from <Link href="https://models.dev" target="_blank" rel="noreferrer">models.dev</Link></Typography>
        <Button onClick={onClose}>Cancel</Button>
      </DialogActions>
    </>
  );
}

function freeName(name: string, names: string[]): string {
  if (!name || !names.includes(name)) return name;
  for (let n = 2; ; n++) if (!names.includes(`${name} ${n}`)) return `${name} ${n}`;
}

function EndpointForm({ provider, endpoint, names, onSaved, onClose, onBack }: Props & { provider: Provider; onBack?: () => void }) {
  const [name, setName] = useState(endpoint?.name ?? freeName(provider.name, names));
  const [url, setUrl] = useState(endpoint?.base_url ?? provider.base_url);
  const [key, setKey] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const blanks = [...url.matchAll(/\$\{(\w+)\}/g)].map((m) => m[1]);
  const known = Boolean(provider.id);

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError('');
    try {
      const r = await api.saveEndpoint(endpoint?.id ?? '', { provider: provider.id, name: name.trim(), base_url: url.trim(), api_key: key.trim() });
      onSaved(r.id, r.endpoints, r.models ?? []);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not save the endpoint');
      setSaving(false);
    }
  };

  return (
    <Box component="form" onSubmit={save}>
      <DialogTitle>{endpoint ? `Edit ${endpoint.name}` : known ? `Connect ${provider.name}` : 'Connect another address'}</DialogTitle>
      <DialogContent>
        <Stack spacing={2.5} sx={{ pt: 1 }}>
          <TextField fullWidth size="small" label="Name" autoFocus={!known} value={name} onChange={(e) => setName(e.target.value)} helperText="Tells this endpoint apart from others, such as a second key for the same service." />
          <TextField
            fullWidth size="small" label="Address" value={url} placeholder="http://localhost:11434/v1" onChange={(e) => setUrl(e.target.value)}
            helperText={blanks.length ? `Replace ${blanks.map((b) => `\${${b}}`).join(' and ')} with your own.` : 'The part before /chat/completions, with its version.'}
          />
          <TextField
            fullWidth size="small" type="password" label="API key" autoFocus={known} autoComplete="new-password" value={key} onChange={(e) => setKey(e.target.value)}
            placeholder={endpoint?.key_set ? 'Leave empty to keep the saved key' : provider.key_name} slotProps={{ inputLabel: { shrink: true } }}
            helperText={<>Stored on the machine that runs Chaski and never shown again.{provider.doc && <> <Link href={provider.doc} target="_blank" rel="noreferrer">About {provider.name}</Link></>}</>}
          />
          {error && <Typography role="alert" variant="body2" color="error" sx={{ overflowWrap: 'anywhere' }}>{error}</Typography>}
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        {onBack && <Button onClick={onBack} disabled={saving} sx={{ mr: 'auto' }}>Back</Button>}
        <Button onClick={onClose}>Cancel</Button>
        <Button type="submit" variant="contained" loading={saving} disabled={!name.trim() || !url.trim() || blanks.length > 0}>{endpoint ? 'Save' : 'Connect'}</Button>
      </DialogActions>
    </Box>
  );
}
