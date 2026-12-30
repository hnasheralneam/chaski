import { useEffect, useState } from 'react';
import { Box, Button, ButtonBase, Collapse, Link, List, ListItemButton, ListItemText, Stack, Typography } from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import DoneIcon from '@mui/icons-material/CheckCircleOutline';
import ShieldIcon from '@mui/icons-material/ShieldOutlined';
import ExpandIcon from '@mui/icons-material/ExpandMore';
import { api } from '../api';
import { useExperience, type ExperienceProfile } from '../lib/experience';
import { aliasFor, contextLabel, listedContext, matchesQuery, type DiscoveredModel } from '../lib/models';
import { pluginIcon } from '../lib/pluginIcons';
import { recommendedPlugins } from '../lib/recommendedPlugins';
import type { Endpoint, SettingsResponse } from '../lib/settings';
import { m3Tokens } from '../theme/m3';
import type { PluginCatalogEntry, PluginSummary } from '../types';
import { AccessTokenSetting } from './AccessTokenSetting';
import { EndpointDialog } from './EndpointDialog';
import { PluginAccessDialog } from './PluginAccessDialog';
import { SearchField } from './SearchField';
import { Emblem, Loader, ShapeIcon } from './Shapes';

/** More rows than this are slow to draw, and nobody reads them. */
const SHOWN = 100;
const SETUP_STATE_KEY = 'chaski.setupState';

interface SavedSetup {
  endpointId?: string;
  model?: DiscoveredModel | null;
}

function readSetupState(): SavedSetup {
  try {
    return JSON.parse(sessionStorage.getItem(SETUP_STATE_KEY) || '{}') as SavedSetup;
  } catch {
    return {};
  }
}

function writeSetupState(next: SavedSetup) {
  try {
    sessionStorage.setItem(SETUP_STATE_KEY, JSON.stringify(next));
  } catch {
    // Ignore storage errors.
  }
}

function clearSetupState() {
  try {
    sessionStorage.removeItem(SETUP_STATE_KEY);
  } catch {
    // Ignore storage errors.
  }
}

interface Props {
  config: SettingsResponse;
  plugins: PluginSummary[];
  onPluginsChange: (plugins: PluginSummary[]) => void;
  /** The model answered and is saved as the default. */
  onDone: (response: SettingsResponse) => void;
  /** Called when the access token is updated during onboarding. */
  onAuthChange?: (response: SettingsResponse) => void;
}

const message = (e: unknown) => (e instanceof Error ? e.message : 'Something went wrong');

/** Takes the place of the start page until there is a model that works: a service, one of its models, a test, and plugins. */
export function SetupPage({ config, plugins, onPluginsChange, onDone, onAuthChange }: Props) {
  const [endpoint, setEndpoint] = useState<Endpoint | null>(() => {
    const saved = readSetupState();
    if (!saved.endpointId) return null;
    return config.endpoints.find((e) => e.id === saved.endpointId) ?? null;
  });
  const [offered, setOffered] = useState<DiscoveredModel[]>();
  const [model, setModel] = useState<DiscoveredModel | null>(() => {
    const saved = readSetupState();
    return saved.endpointId && config.endpoints.some((e) => e.id === saved.endpointId) ? (saved.model ?? null) : null;
  });
  const [adding, setAdding] = useState(false);
  const [showTokenForm, setShowTokenForm] = useState(false);
  const [showHarness, setShowHarness] = useState(false);
  const [tested, setTested] = useState(false);
  const step = !endpoint ? 1 : !model ? 2 : !tested ? 3 : 4;

  useEffect(() => {
    writeSetupState({ endpointId: endpoint?.id, model });
  }, [endpoint, model]);

  const finish = (response: SettingsResponse) => {
    clearSetupState();
    onDone(response);
  };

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
          {!endpoint ? 'Connect a model service' : !model ? `Choose a model from ${endpoint.name}` : !tested ? `Test ${model.id}` : 'Add recommended plugins'}
        </Typography>
        {!endpoint
          ? <Services config={config} onPick={(e) => { setOffered(undefined); setEndpoint(e); }} onAdd={() => setAdding(true)} />
          : !model
            ? <Models key={endpoint.id} endpoint={endpoint} initial={offered} onPick={setModel} onBack={() => setEndpoint(null)} />
            : !tested
              ? <Test endpoint={endpoint} model={model} onNext={() => setTested(true)} onBack={() => setModel(null)} showHarness={showHarness} setShowHarness={setShowHarness} config={config} />
              : <Plugins endpoint={endpoint} model={model} managed={Boolean(config.system.managed)} plugins={plugins} onPluginsChange={onPluginsChange} onDone={finish} onBack={() => setTested(false)} />}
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
  onNext: () => void;
  onBack: () => void;
  showHarness: boolean;
  setShowHarness: (show: boolean) => void;
  config: SettingsResponse;
}

const PROFILE_OPTIONS: { value: ExperienceProfile; title: string; desc: string }[] = [
  { value: 'general', title: 'General', desc: 'Simpler chat layout without technical stats. Coding tools still work when you ask.' },
  { value: 'developer', title: 'Developer', desc: 'Shows token stats, raw tool details, and maintenance controls up front.' },
];

function Test({ endpoint, model, onNext, onBack, showHarness, setShowHarness, config }: TestProps) {
  const { profile, setProfile } = useExperience();
  const [attempt, setAttempt] = useState(0);
  const [reply, setReply] = useState<string | null>(null);
  const [error, setError] = useState('');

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

  return (
    <Stack spacing={2}>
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
      {reply !== null && (
        <Box>
          <Typography variant="body2" fontWeight={600} sx={{ mb: 1 }}>How will you mostly use Chaski?</Typography>
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1}>
            {PROFILE_OPTIONS.map((opt) => {
              const active = profile === opt.value;
              return (
                <ButtonBase
                  key={opt.value}
                  onClick={() => setProfile(opt.value)}
                  aria-pressed={active}
                  sx={{
                    flex: 1,
                    display: 'block',
                    textAlign: 'left',
                    p: 1.5,
                    borderRadius: 4,
                    border: `2px solid ${active ? m3Tokens.primary : m3Tokens.outlineVariant}`,
                    bgcolor: active ? m3Tokens.primaryContainer : m3Tokens.surfaceContainerLow,
                  }}
                >
                  <Typography variant="body2" fontWeight={600}>{opt.title}</Typography>
                  <Typography variant="caption" color="text.secondary" component="p" sx={{ mt: 0.25 }}>{opt.desc}</Typography>
                </ButtonBase>
              );
            })}
          </Stack>
          <Typography variant="caption" color="text.secondary" component="p" sx={{ mt: 0.75 }}>
            You can switch this anytime in Settings.
          </Typography>
        </Box>
      )}
      {error && <Typography role="alert" variant="body2" color="error" sx={{ overflowWrap: 'anywhere' }}>{error}</Typography>}
      <Stack direction="row" spacing={1}>
        <Button onClick={onBack}>Back</Button>
        <Box sx={{ flex: 1 }} />
        {reply !== null
          ? <Button variant="contained" onClick={onNext}>Continue</Button>
          : error && <Button variant="contained" onClick={() => setAttempt((n) => n + 1)}>Try again</Button>}
      </Stack>
      {reply !== null && (
        <Box sx={{ pt: 1, borderTop: `1px solid ${m3Tokens.outlineVariant}` }}>
          <Button
            size="small"
            color="inherit"
            onClick={() => setShowHarness(!showHarness)}
            aria-expanded={showHarness}
            endIcon={<ExpandIcon fontSize="small" sx={{ transform: showHarness ? 'rotate(180deg)' : 'none', transition: 'transform 150ms' }} />}
            sx={{ color: 'text.secondary', px: 0 }}
          >
            Optional: Connect a coding harness
          </Button>
          <Collapse in={showHarness} unmountOnExit>
            <Stack spacing={1} sx={{ pt: 1 }}>
              <Typography variant="caption" color="text.secondary">
                Not required. If you install a coding CLI on the machine running Chaski (and make sure it is on PATH), Chaski can use it when building larger software or artifacts.
              </Typography>
              <List dense>
                {[
                  ['pi', 'Pi', 'https://pi.dev'],
                  ['claude_code', 'Claude Code', 'https://code.claude.com/docs/en/overview'],
                  ['codex', 'Codex', 'https://developers.openai.com/codex/cli/'],
                  ['vibe', 'Mistral Vibe', 'https://docs.mistral.ai/vibe/code/cli/work-with-cli'],
                  ['opencode', 'OpenCode', 'https://opencode.ai/docs/'],
                ].map(([id, name, url]) => (
                  <ListItemButton key={id} component="a" href={url} target="_blank" rel="noreferrer" sx={{ borderRadius: 3 }}>
                    <ListItemText primary={name} secondary={config.system.installed_harnesses?.includes(id) ? 'Detected' : 'Installation guide'} />
                  </ListItemButton>
                ))}
              </List>
            </Stack>
          </Collapse>
        </Box>
      )}
    </Stack>
  );
}

interface PluginsProps extends Pick<Props, 'plugins' | 'onPluginsChange' | 'onDone'> {
  endpoint: Endpoint;
  model: DiscoveredModel;
  managed: boolean;
  onBack: () => void;
}

/** Offers the core plugins. All of them are optional, so setup can be finished whatever happens here. */
function Plugins({ endpoint, model, managed, plugins, onPluginsChange, onDone, onBack }: PluginsProps) {
  const [catalog, setCatalog] = useState<PluginCatalogEntry[] | null>(null);
  const [offline, setOffline] = useState('');
  const [attempt, setAttempt] = useState(0);
  const [installing, setInstalling] = useState('');
  const [asking, setAsking] = useState('');
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const asked = plugins.find((p) => p.id === asking);

  useEffect(() => {
    let current = true;
    setOffline('');
    api.pluginCatalog().then((r) => { if (current) setCatalog(r.plugins); }, (e) => { if (current) setOffline(message(e)); });
    return () => { current = false; };
  }, [attempt]);

  const install = async (id: string) => {
    setInstalling(id);
    setError('');
    try {
      const list = (await api.installPlugin(id)).plugins;
      onPluginsChange(list);
      if (list.some((p) => p.id === id && p.enabled && p.access?.pending)) setAsking(id);
    } catch (e) {
      setError(message(e));
    } finally {
      setInstalling('');
    }
  };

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

  const offered = catalog && recommendedPlugins(catalog, managed);
  return (
    <Stack spacing={2}>
      <Typography variant="body2" color="text.secondary">
        Plugins give Chaski more tools and pages. All of these are optional, and you can add or remove plugins later on the Tools page.
      </Typography>
      {!catalog && !offline && <Box sx={{ display: 'grid', placeItems: 'center', py: 4 }}><Loader label="Loading plugins" /></Box>}
      {offline && (
        <Stack direction="row" spacing={1} alignItems="center">
          <Typography role="alert" variant="body2" color="text.secondary" sx={{ flex: 1, minWidth: 0, overflowWrap: 'anywhere' }}>The plugins could not be loaded: {offline}</Typography>
          <Button onClick={() => setAttempt((n) => n + 1)}>Try again</Button>
        </Stack>
      )}
      {offered?.length === 0 && <Typography variant="body2" color="text.secondary">There is nothing to recommend right now.</Typography>}
      {offered && offered.length > 0 && (
        <Stack component="ul" spacing={2} sx={{ m: 0, p: 0, listStyle: 'none' }}>
          {offered.map(({ entry, needs }) => {
            const mine = plugins.find((p) => p.id === entry.id);
            const Icon = pluginIcon(entry.icon);
            return (
              <Stack key={entry.id} component="li" direction="row" spacing={1.5} alignItems="center">
                <ShapeIcon size={44} tone={mine ? 'secondary' : 'neutral'}><Icon /></ShapeIcon>
                <Box sx={{ flex: 1, minWidth: 0 }}>
                  <Typography variant="body2" fontWeight={600}>{entry.name}</Typography>
                  <Typography variant="body2" color="text.secondary">{entry.description}</Typography>
                  {needs && !mine && <Typography variant="caption" color="text.secondary" component="p" sx={{ mt: 0.25, overflowWrap: 'anywhere' }}>{needs}</Typography>}
                </Box>
                {!mine
                  ? <Button variant="tonal" aria-label={`Install ${entry.name}`} loading={installing === entry.id} disabled={saving || Boolean(installing)} onClick={() => void install(entry.id)} sx={{ flexShrink: 0 }}>Install</Button>
                  : mine.enabled && mine.access?.pending
                    ? <Button aria-label={`Review access for ${entry.name}`} disabled={saving} onClick={() => setAsking(entry.id)} sx={{ flexShrink: 0 }}>Review access</Button>
                    : <Stack direction="row" spacing={0.5} alignItems="center" sx={{ flexShrink: 0 }}><DoneIcon fontSize="small" sx={{ color: m3Tokens.primary }} /><Typography variant="body2">Installed</Typography></Stack>}
              </Stack>
            );
          })}
        </Stack>
      )}
      {error && <Typography role="alert" variant="body2" color="error" sx={{ overflowWrap: 'anywhere' }}>{error}</Typography>}
      <Stack direction="row" spacing={1}>
        <Button onClick={onBack} disabled={saving || Boolean(installing)}>Back</Button>
        <Box sx={{ flex: 1 }} />
        <Button variant="contained" loading={saving} disabled={Boolean(installing)} onClick={save}>Start using Chaski</Button>
      </Stack>
      {asked?.access && <PluginAccessDialog plugin={asked} access={asked.access} onUpdated={onPluginsChange} onClose={() => setAsking('')} />}
    </Stack>
  );
}
