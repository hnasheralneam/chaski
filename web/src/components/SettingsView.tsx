import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { Box, Button, FormControlLabel, Link, MenuItem, Stack, Switch, TextField, Typography } from '@mui/material';
import LogoutIcon from '@mui/icons-material/Logout';
import { api, type UpdateStatus, UnauthorizedError } from '../api';
import { m3Tokens, mono } from '../theme/m3';
import { rebase, toDraft, toSettings, type Draft, type Endpoint, type Limits, type SettingsResponse, type SystemInfo } from '../lib/settings';
import type { PluginSummary } from '../types';
import { AppearanceSetting } from './AppearanceSetting';
import { AccessTokenSetting } from './AccessTokenSetting';
import { ApprovalRules } from './ApprovalRules';
import { CredentialsSetting } from './CredentialsSetting';
import { DiscordSetting } from './DiscordSetting';
import { ModelSettings } from './ModelSettings';
import { NotificationSetting } from './NotificationSetting';
import { ServerLog } from './ServerLog';
import { SectionedPage, sectionProps } from './SectionedPage';
import { Loader } from './Shapes';

interface Props {
  updates?: UpdateStatus;
  plugins: PluginSummary[];
  /** Changes when the settings were changed anywhere. */
  version: number;
  onSaved: () => void;
  onError: (e: unknown) => void;
  onLogout?: () => void;
  onConfig?: (r: SettingsResponse) => void;
}

/** In the order they appear on the page. */
const SECTIONS = ['Updates', 'Appearance', 'Models', 'Sessions', 'Notifications', 'Discord', 'Permissions', 'Credentials', 'Compaction', 'Web access', 'System', 'Server problems'] as const;
type SectionTitle = (typeof SECTIONS)[number];

function Section({ title, hint, children }: { title: SectionTitle; hint?: string; children: ReactNode }) {
  return (
    <Box {...sectionProps(title)} sx={{ mb: 4 }}>
      <Typography component="h2" variant="subtitle2">{title}</Typography>
      {hint && <Typography variant="caption" color="text.secondary">{hint}</Typography>}
      <Box sx={{ mt: 1, p: 2.5, borderRadius: 6, bgcolor: m3Tokens.surfaceContainerLow }}>{children}</Box>
    </Box>
  );
}

function SystemRows({ system }: { system: SystemInfo }) {
  const rows: [string, ReactNode][] = [
    ...(system.managed ? [['Managed instance', (
      <>
        Managed by Chaski Enterprise{(system.enterprise_url || system.relay_url) ? <> — <Link href={`${system.enterprise_url || system.relay_url}/?return_to=${encodeURIComponent(window.location.pathname + window.location.hash)}`} underline="hover">Open Enterprise Console</Link></> : null}
      </>
    )] as [string, ReactNode]] : []),
    ['Address', `${system.listen_addr} (${system.loopback ? 'this machine only' : 'reachable from the network'})`],
    ['Access token', system.auth_required ? 'Required' : 'Not set, anyone who can reach the address has access'],
    ['Model gateway', `${system.gateway_url || 'Not set'} (${system.gateway_key_set ? 'key set' : 'no key'})`],
    ['Discord', system.discord_enabled ? 'Configured' : 'Not configured'],
    ['Workspace', system.workspace_path],
    ['Config folder', system.config_dir],
    ...Object.entries(system.unavailable_tools).map(([tool, reason]): [string, string] => [`${tool} unavailable`, reason]),
  ];
  return (
    <Box component="dl" sx={{ m: 0, display: 'grid', gridTemplateColumns: { xs: '1fr', md: '200px 1fr' }, columnGap: 2, rowGap: { xs: 0.25, md: 1.25 } }}>
      {rows.map(([label, value]) => (
        <Box key={label} sx={{ display: 'contents' }}>
          <Typography component="dt" variant="body2" color="text.secondary">{label}</Typography>
          <Typography component="dd" sx={{ m: 0, mb: { xs: 1.25, md: 0 }, fontFamily: mono, fontSize: 13, lineHeight: '20px', overflowWrap: 'anywhere' }}>{value}</Typography>
        </Box>
      ))}
    </Box>
  );
}

export function SettingsView({ updates, plugins, version, onSaved, onError, onLogout, onConfig }: Props) {
  const [saved, setSaved] = useState<Draft | null>(null);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [system, setSystem] = useState<SystemInfo | null>(null);
  const [limits, setLimits] = useState<Limits>({});
  const [endpoints, setEndpoints] = useState<Endpoint[]>([]);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  const savedRef = useRef<Draft | null>(null);

  const accept = useCallback((r: SettingsResponse, keepEdits = false) => {
    const d = toDraft(r.settings);
    const before = savedRef.current;
    savedRef.current = d;
    setSaved(d);
    setDraft((draft) => (keepEdits && draft && before ? rebase(draft, before, d) : d));
    setSystem(r.system);
    setLimits(r.context_limits ?? {});
    setEndpoints(r.endpoints);
  }, []);

  // A session or another tab may change the settings while this page is open.
  useEffect(() => {
    let current = true;
    api.getSettings().then((r) => { if (current) accept(r, true); }).catch(onError);
    return () => { current = false; };
  }, [version, accept, onError]);

  if (!draft || !system) {
    return <Box sx={{ flex: 1, display: 'grid', placeItems: 'center' }}><Loader label="Loading settings" /></Box>;
  }

  const dirty = JSON.stringify(draft) !== JSON.stringify(saved);
  const set = (change: Partial<Draft>) => setDraft((d) => d && { ...d, ...change });

  // Model edits not saved yet would otherwise bring back the endpoint's models.
  const dropEndpoint = (id: string, r: SettingsResponse) => {
    setDraft((d) => {
      const edited = d && JSON.stringify(d.models) !== JSON.stringify(savedRef.current?.models);
      return edited ? { ...d, models: d.models.filter((m) => m.endpoint !== id) } : d;
    });
    accept(r, true);
  };

  const save = async () => {
    setSaving(true);
    setError('');
    try {
      accept(await api.putSettings(toSettings(draft)));
      onSaved();
    } catch (e) {
      if (e instanceof UnauthorizedError) onError(e);
      else setError(e instanceof Error ? e.message : 'Could not save settings');
    } finally {
      setSaving(false);
    }
  };

  const text = (label: string, key: 'maxSteps' | 'maxSubagents' | 'thresholdPct' | 'keepPct' | 'pruneBytes' | 'searxng' | 'firecrawl', helperText: string, type = 'number') => (
    <TextField fullWidth size="small" type={type} label={label} value={draft[key]} helperText={helperText} onChange={(e) => set({ [key]: e.target.value })} />
  );

  const toggle = (label: string, key: 'showThinking' | 'autoMemory' | 'autoContinue', hint: string) => (
    <Box>
      <FormControlLabel control={<Switch checked={draft[key]} onChange={(e) => set({ [key]: e.target.checked })} />} label={label} />
      <Typography variant="caption" color="text.secondary" sx={{ display: 'block' }}>{hint}</Typography>
    </Box>
  );

  const actions = (
    <>
      {dirty && <Button disabled={saving} onClick={() => { setDraft(saved); setError(''); }}>Discard</Button>}
      <Button variant="contained" disabled={!dirty || saving} onClick={save}>Save</Button>
    </>
  );

  return (
    <SectionedPage title="Settings" sections={updates ? SECTIONS : SECTIONS.slice(1)} actions={actions} error={error}>
      <Box component="fieldset" disabled={saving} sx={{ minWidth: 0, m: 0, p: 0, border: 0 }}>
        {updates && <Section title="Updates">
          <Stack spacing={1}>
            <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>
              Installed {updates.installed} · {updates.channel === 'git' ? 'Git main' : 'Versioned releases'} · Automatic patches {updates.automatic ? 'on' : 'off'}
            </Typography>
            {updates.pin && <Typography variant="body2">Pinned to {updates.pin}. Set CHASKI_VERSION=latest when running the installer to unpin.</Typography>}
            {updates.available ? <>
              <Link href={`https://github.com/hnasheralneam/chaski/${updates.channel === 'git' ? 'commit/' : 'releases/tag/'}${updates.available}`} target="_blank" rel="noopener noreferrer" sx={{ overflowWrap: 'anywhere' }}>
                Available {updates.available}
              </Link>
              {updates.automatic && updates.patch && <Typography variant="body2">Next automatic patch is {updates.patch}.</Typography>}
              <Typography variant="body2">{updates.channel === 'git'
                ? 'Pull the main image and recreate the Chaski service, or rebuild the binary from main and restart.'
                : 'Run install.sh with the same CHASKI_DIR to upgrade. Restart Chaski if you run it directly.'}</Typography>
            </> : <Typography variant="body2">{{
              current: 'Up to date', unknown: 'Unable to compare this build', disabled: 'Update checks disabled',
              checking: updates.failed ? 'Waiting to retry' : 'Checking for updates…', available: '',
            }[updates.state]}</Typography>}
            {updates.checked && <Typography variant="caption">Last checked {new Date(updates.checked).toLocaleString()}</Typography>}
            {updates.failed && <Typography variant="body2">The latest check failed. Chaski will retry automatically.</Typography>}
            {updates.outcome && <Typography variant="body2">{updates.outcome}</Typography>}
          </Stack>
        </Section>}
        <Section title="Appearance"><AppearanceSetting plugins={plugins} /></Section>

        <Section title="Models" hint={`${system.managed ? 'Choose which models to offer.' : 'Connect any number of services, each with its own key, and choose which of their models to offer. Endpoints are saved as you add them; models with the Save button.'} Leave context empty to use the limit the endpoint reports.`}>
          <ModelSettings
            endpoints={endpoints} limits={limits} managed={system.managed ? { dashboard: (system.enterprise_url || system.relay_url) } : undefined} onEndpoints={setEndpoints}
            onLimits={(id, next) => setLimits((prev) => ({ ...prev, [id]: { ...prev[id], ...next } }))}
            onRemoved={dropEndpoint}
            gateways={<Stack>
              <label><input type="checkbox" checked={draft.claudeGateway} onChange={(e) => set({ claudeGateway: e.target.checked })} /> Allow Claude Code to retry through the gateway after a login failure</label>
              <label><input type="checkbox" checked={draft.codexGateway} onChange={(e) => set({ codexGateway: e.target.checked })} /> Allow Codex to retry through the gateway after a login failure</label>
            </Stack>}
            rows={draft.models} defaultAlias={draft.defaultAlias} codingAlias={draft.codingAlias} fallbacks={draft.fallbacks} onRows={(models) => set({ models })} onDefault={(defaultAlias) => set({ defaultAlias })} onCoding={(codingAlias) => set({ codingAlias })}
            onFallbacks={(fallbacks) => set({ fallbacks })}
          />
        </Section>

        <Section title="Sessions">
          <Stack direction={{ xs: 'column', md: 'row' }} spacing={2}>
            <TextField select fullWidth size="small" label="Name sessions automatically" value={draft.titles} onChange={(e) => set({ titles: e.target.value as Draft['titles'] })}>
              <MenuItem value="start">When the first message is sent</MenuItem>
              <MenuItem value="completion">After the first answer</MenuItem>
              <MenuItem value="off">Never</MenuItem>
            </TextField>
            {text('Steps per turn', 'maxSteps', 'The agent stops after this many model calls.')}
            {text('Subagents at the same time', 'maxSubagents', 'The others wait for their turn.')}
          </Stack>
          <Stack spacing={1.5} sx={{ mt: 2 }}>
            {toggle('Keep going while the plan is unfinished', 'autoContinue', 'At the step limit, Chaski goes on by itself if its plan moved and has items left, at most five times per message.')}
            {toggle('Show the model’s thinking', 'showThinking', 'Adds a folded “Thought” row before answers.')}
            {toggle('Remember lasting facts about me', 'autoMemory', 'After a session goes quiet, Chaski may add a line to the wiki page “user”. Most sessions add nothing.')}
          </Stack>
        </Section>

        <Section title="Notifications"><NotificationSetting onError={onError} /></Section>

        <Section title="Discord" hint="Run Chaski sessions from a Discord channel with threaded replies, slash commands, and approval buttons. Changes connect right away.">
          <DiscordSetting onError={onError} onChanged={onSaved} />
        </Section>

        <Section title="Permissions" hint="Checked from top to bottom; the first match decides, and anything else is allowed. Sessions with full access skip the questions but still obey Deny.">
          <ApprovalRules rules={draft.approvals} onChange={(approvals) => set({ approvals })} />
        </Section>

        <Section title="Credentials" hint="Logins you gave Chaski for its commands. The values stay on the server and are not shown to the model.">
          <CredentialsSetting version={version} onError={onError} />
        </Section>

        <Section title="Compaction" hint="Older messages are summarized when a session nears its model's context limit.">
          <Stack direction={{ xs: 'column', md: 'row' }} spacing={2}>
            {text('Start at (% of context)', 'thresholdPct', 'Between 10 and 95.')}
            {text('Recent messages to keep (% of context)', 'keepPct', 'The newest messages stay next to the summary.')}
            {text('Shorten tool results over (bytes)', 'pruneBytes', 'Applies to older messages.')}
          </Stack>
        </Section>

        <Section title="Web access" hint="Leave an address empty to turn its tool off for new sessions.">
          <Stack direction={{ xs: 'column', md: 'row' }} spacing={2}>
            {text('SearXNG address', 'searxng', 'Used by web_search.', 'url')}
            {text('Firecrawl address', 'firecrawl', 'Used by web_read.', 'url')}
          </Stack>
        </Section>

        <Section title="System" hint="Access token changes apply immediately. Other settings are read-only — change them in config.yaml or .env, then restart Chaski.">
          <SystemRows system={system} />
          {!system.managed && (
            <Box sx={{ mt: 2.5, pt: 2, borderTop: `1px solid ${m3Tokens.outlineVariant}` }}>
              <Typography component="h3" variant="body2" fontWeight={600} sx={{ mb: 0.75 }}>Access token</Typography>
              <AccessTokenSetting
                authRequired={system.auth_required}
                onChange={(r) => {
                  accept(r, true);
                  onConfig?.(r);
                }}
                onError={onError}
              />
            </Box>
          )}
          {onLogout && (
            <Stack direction="row" spacing={1.5} sx={{ mt: 2 }}>
              <Button variant="outlined" size="small" startIcon={<LogoutIcon />} onClick={onLogout}>
                Sign out
              </Button>
              {system.managed && (system.enterprise_url || system.relay_url) && (
                <Button variant="text" size="small" component="a" href={(system.enterprise_url || system.relay_url)}>
                  Open Enterprise Console
                </Button>
              )}
            </Stack>
          )}
        </Section>

        <Section title="Server problems" hint="What went wrong on the server recently, newest first. Kept across restarts."><ServerLog onError={onError} /></Section>
      </Box>
    </SectionedPage>
  );
}
