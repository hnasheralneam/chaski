import { useEffect, useState } from 'react';
import { Box, Button, Link, List, ListItemButton, ListItemText, Stack, Typography } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import DoneIcon from '@mui/icons-material/CheckCircleOutline';
import ShieldIcon from '@mui/icons-material/ShieldOutlined';
import { api } from '../api';
import { aliasFor, contextLabel, listedContext, matchesQuery, type DiscoveredModel } from '../lib/models';
import type { Endpoint, SettingsResponse } from '../lib/settings';
import { m3Tokens } from '../theme/m3';
import { AccessTokenSetting } from './AccessTokenSetting';
import { EndpointDialog } from './EndpointDialog';
import { SearchField } from './SearchField';
import { Emblem, Loader } from './Shapes';

/** More rows than this are slow to draw, and nobody reads them. */
const SHOWN = 100;

interface Props {
  config: SettingsResponse;
  /** The model answered and is saved as the default. */
  onDone: (response: SettingsResponse) => void;
  /** Called when the access token is updated during onboarding. */
  onAuthChange?: (response: SettingsResponse) => void;
}

const message = (e: unknown) => (e instanceof Error ? e.message : 'Something went wrong');

/** Takes the place of the start page until there is a model that works: a service, one of its models, and a test. */
export function SetupPage({ config, onDone, onAuthChange }: Props) {
  const [endpoint, setEndpoint] = useState<Endpoint | null>(null);
  const [offered, setOffered] = useState<DiscoveredModel[]>();
  const [model, setModel] = useState<DiscoveredModel | null>(null);
  const [adding, setAdding] = useState(false);
  const [showTokenForm, setShowTokenForm] = useState(false);
  const [harness, setHarness] = useState(false);
  const step = harness ? 4 : !endpoint ? 1 : !model ? 2 : 3;

  return (
    <Stack sx={{ flex: 1, minHeight: 0, overflow: 'auto', '&::before, &::after': { content: '""', flex: '1 0 24px' }, '& > *': { flexShrink: 0 } }}>
      <Stack alignItems="center" spacing={1.5} sx={{ mb: 3, px: 2, textAlign: 'center' }}>
        <Emblem size={96} />
        <Typography component="h1" variant="h3" sx={{ fontSize: { xs: 30, md: 40 } }}>Welcome to Chaski</Typography>
        <Typography color="text.secondary">Choose the model that does the thinking. You can change it or add more later in <Link href="#/settings">Settings</Link>.</Typography>
      </Stack>
      <Box component="section" aria-labelledby="setup-step" sx={{ width: 'calc(100% - 24px)', maxWidth: 560, mx: 'auto', p: { xs: 2, md: 3 }, borderRadius: 7, bgcolor: m3Tokens.surfaceContainer }}>
        <Typography variant="caption" color="text.secondary">Step {step} of 4</Typography>
        <Typography id="setup-step" component="h2" variant="h6" sx={{ mb: 1.5, overflowWrap: 'anywhere' }}>
          {harness ? 'Connect your own coding harness (optional)' : !endpoint ? 'Connect a model service' : !model ? `Choose a model from ${endpoint.name}` : `Test ${model.id}`}
        </Typography>
        {!endpoint
          ? <Services config={config} onPick={(e) => { setOffered(undefined); setEndpoint(e); }} onAdd={() => setAdding(true)} />
          : !model
            ? <Models key={endpoint.id} endpoint={endpoint} initial={offered} onPick={setModel} onBack={() => setEndpoint(null)} />
            : <Test endpoint={endpoint} model={model} onDone={onDone} onBack={() => setModel(null)} harness={harness} setHarness={setHarness} config={config} />}
      </Box>
      {!config.system.managed && (
        <Box component="section" aria-label="Protect access" sx={{ width: 'calc(100% - 24px)', maxWidth: 560, mx: 'auto', mt: 2, p: { xs: 2, md: 2.5 }, borderRadius: 6, bgcolor: m3Tokens.surfaceContainerLow }}>
          {config.system.auth_required ? (
            <Stack direction="row" spacing={1.25} alignItems="center">
              <DoneIcon fontSize="small" sx={{ color: m3Tokens.primary }} />
              <Typography variant="body2" color="text.secondary">
                Access token is set. You can update or remove it anytime in <Link href="#/settings">Settings</Link>.
              </Typography>
            </Stack>
          ) : (
            <Stack spacing={1.5}>
              <Stack direction="row" spacing={1.25} alignItems="flex-start">
                <ShieldIcon fontSize="small" sx={{ color: m3Tokens.primary, mt: 0.25 }} />
                <Box sx={{ flex: 1, minWidth: 0 }}>
                  <Typography variant="body2" fontWeight={600}>Recommended: Set an access token</Typography>
                  <Typography variant="caption" color="text.secondary">
                    Anyone who can reach this address can use Chaski until a token is set. You can also do this later in Settings.
                  </Typography>
                </Box>
                {!showTokenForm && (
                  <Button size="small" variant="outlined" onClick={() => setShowTokenForm(true)} sx={{ flexShrink: 0 }}>
                    Set token
                  </Button>
                )}
              </Stack>
              {showTokenForm && (
                <AccessTokenSetting
                  compact
                  authRequired={false}
                  onChange={(r) => {
                    setShowTokenForm(false);
                    onAuthChange?.(r);
                  }}
                />
              )}
            </Stack>
          )}
        </Box>
      )}
      {adding && (
        <EndpointDialog
          endpoint={null} names={config.endpoints.map((e) => e.name)} onClose={() => setAdding(false)}
          onSaved={(id, list, models) => { setAdding(false); setOffered(models); setEndpoint(list.find((e) => e.id === id) ?? null); }}
        />
      )}
    </Stack>
  );
}

function Services({ config, onPick, onAdd }: { config: SettingsResponse; onPick: (e: Endpoint) => void; onAdd: () => void }) {
  const { endpoints, system } = config;
  return (
    <>
      <Typography variant="body2" color="text.secondary">
        {system.managed ? 'Your organization provides the models through Chaski Enterprise. If no models appear, ask your administrator to check your role and model access.' : 'Use a provider such as OpenAI, Anthropic, or OpenRouter with your own API key, or a server of your own such as Ollama.'}
      </Typography>
      {endpoints.length > 0 && (
        <List dense sx={{ mt: 1 }}>
          {endpoints.map((e) => (
            <ListItemButton key={e.id} onClick={() => onPick(e)} sx={{ borderRadius: 4 }}>
              <ListItemText primary={e.name} secondary={e.base_url} slotProps={{ secondary: { noWrap: true } }} />
            </ListItemButton>
          ))}
        </List>
      )}
      {!system.managed && <Button variant={endpoints.length ? 'outlined' : 'contained'} startIcon={<AddIcon />} onClick={onAdd} sx={{ mt: 2 }}>{endpoints.length ? 'Connect another service' : 'Connect a service'}</Button>}
    </>
  );
}

function Models({ endpoint, initial, onPick, onBack }: { endpoint: Endpoint; initial?: DiscoveredModel[]; onPick: (m: DiscoveredModel) => void; onBack: () => void }) {
  const [models, setModels] = useState<DiscoveredModel[] | null>(initial ?? null);
  const [query, setQuery] = useState('');
  const [error, setError] = useState('');
  useEffect(() => {
    if (initial) return;
    let current = true;
    api.discoverModels(endpoint.id).then((r) => { if (current) setModels(r.models ?? []); }, (e) => { if (current) setError(message(e)); });
    return () => { current = false; };
  }, [endpoint.id, initial]);

  const typed = query.trim();
  const shown = models?.filter((m) => matchesQuery(query, m.id)) ?? [];
  const about = (m: DiscoveredModel) => {
    const context = m.context_window || m.listed_context;
    return [context && `${contextLabel(context)} context`, m.supports_vision && 'sees images'].filter(Boolean).join(' · ');
  };
  return (
    <>
      <SearchField label="Search, or type a model name" value={query} onChange={setQuery} />
      {error && <Typography role="alert" variant="body2" color="error" sx={{ mt: 1.5, overflowWrap: 'anywhere' }}>{error}</Typography>}
      <List dense sx={{ height: 'min(320px, 40dvh)', overflow: 'auto', my: 1 }}>
        {!models && !error && <Box sx={{ display: 'grid', placeItems: 'center', py: 6 }}><Loader label="Loading models" /></Box>}
        {shown.slice(0, SHOWN).map((m) => (
          <ListItemButton key={m.id} onClick={() => onPick(m)} sx={{ borderRadius: 4 }}>
            <ListItemText primary={m.id} secondary={about(m)} slotProps={{ primary: { sx: { overflowWrap: 'anywhere' } } }} />
          </ListItemButton>
        ))}
        {shown.length > SHOWN && <Typography variant="body2" color="text.secondary" sx={{ px: 2, py: 1 }}>{shown.length - SHOWN} more. Search to narrow them down.</Typography>}
        {typed && (models || error) && !shown.some((m) => m.id === typed) && (
          <ListItemButton onClick={() => onPick({ id: typed, context_window: 0 })} sx={{ borderRadius: 4 }}>
            <ListItemText primary={`Use “${typed}”`} secondary="Not in the list of this service" slotProps={{ primary: { sx: { overflowWrap: 'anywhere' } } }} />
          </ListItemButton>
        )}
        {models?.length === 0 && !typed && <Typography variant="body2" color="text.secondary" sx={{ px: 2, py: 1 }}>This service does not list its models. Type the name of one.</Typography>}
      </List>
      <Button onClick={onBack}>Back</Button>
    </>
  );
}

interface TestProps {
  endpoint: Endpoint;
  model: DiscoveredModel;
  onDone: Props['onDone'];
  onBack: () => void;
  harness: boolean;
  setHarness: (show: boolean) => void;
  config: SettingsResponse;
}

function Test({ endpoint, model, onDone, onBack, harness, setHarness, config }: TestProps) {
  const [attempt, setAttempt] = useState(0);
  const [reply, setReply] = useState<string | null>(null);
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    const abort = new AbortController();
    setReply(null);
    setError('');
    api.testModel(endpoint.id, model.id, abort.signal).then(
      (r) => { if (!abort.signal.aborted) setReply(r.reply); },
      (e) => { if (!abort.signal.aborted) setError(message(e)); },
    );
    return () => abort.abort();
  }, [endpoint.id, model.id, attempt]);

  const save = async () => {
    setSaving(true);
    setError('');
    try {
      const { settings } = await api.getSettings();
      const same = Object.entries(settings.models).find(([, m]) => m.endpoint === endpoint.id && m.model === model.id)?.[0];
      const alias = same ?? aliasFor(model.id, endpoint.id, (a) => Object.hasOwn(settings.models, a));
      const added = { endpoint: endpoint.id, model: model.id, context_window: listedContext(model), text_only: model.supports_vision === false };
      onDone(await api.putSettings({ ...settings, models: same ? settings.models : { ...settings.models, [alias]: added }, default_alias: alias, coding_agent_model_alias: alias }));
    } catch (e) {
      setError(message(e));
      setSaving(false);
    }
  };

  if (harness) {
    return (
      <Stack spacing={2}>
        <Typography>Install a coding CLI on the machine running Chaski and sign in as the account that runs Chaski. Make sure the command is on its PATH.</Typography>
        <List>
          {[
            ['pi', 'Pi', 'https://pi.dev'],
            ['claude_code', 'Claude Code', 'https://code.claude.com/docs/en/overview'],
            ['codex', 'Codex', 'https://developers.openai.com/codex/cli/'],
            ['vibe', 'Mistral Vibe', 'https://docs.mistral.ai/vibe/code/cli/work-with-cli'],
            ['opencode', 'OpenCode', 'https://opencode.ai/docs/'],
          ].map(([id, name, url]) => (
            <ListItemButton key={id} component="a" href={url} target="_blank" rel="noreferrer">
              <ListItemText primary={name} secondary={config.system.installed_harnesses?.includes(id) ? 'Detected' : 'Installation guide'} />
            </ListItemButton>
          ))}
        </List>
        <Typography>Try asking “Use OpenCode to fix the failing tests.” Pi is the default. You can connect a harness later.</Typography>
        {error && <Typography role="alert" color="error">{error}</Typography>}
        <Button onClick={() => setHarness(false)} disabled={saving}>Back</Button>
        <Button variant="contained" loading={saving} onClick={save}>Finish setup</Button>
      </Stack>
    );
  }

  return (
    <>
      <Box role="status" sx={{ minHeight: error ? 0 : 72, display: 'flex', alignItems: 'center', gap: 2 }}>
        {reply === null && !error && <><Loader label="Testing the model" /><Typography variant="body2" color="text.secondary">Saying hello. A model on your own hardware may take a minute to load.</Typography></>}
        {reply !== null && (
          <>
            <DoneIcon sx={{ color: m3Tokens.primary }} />
            <Box sx={{ minWidth: 0 }}>
              <Typography variant="body2" fontWeight={600}>It works</Typography>
              {reply && <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>“{reply}”</Typography>}
            </Box>
          </>
        )}
      </Box>
      {error && <Typography role="alert" variant="body2" color="error" sx={{ mb: 2, overflowWrap: 'anywhere' }}>{error}</Typography>}
      <Stack direction="row" spacing={1}>
        <Button onClick={onBack} disabled={saving}>Back</Button>
        <Box sx={{ flex: 1 }} />
        {reply !== null
          ? <Button variant="contained" onClick={() => setHarness(true)}>Continue</Button>
          : error && <Button variant="contained" onClick={() => setAttempt((n) => n + 1)}>Try again</Button>}
      </Stack>
    </>
  );
}
