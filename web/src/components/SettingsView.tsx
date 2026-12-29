import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { Box, Button, CircularProgress, Collapse, FormControlLabel, Link, MenuItem, Stack, Switch, TextField, Typography } from '@mui/material';
import LogoutIcon from '@mui/icons-material/Logout';
import InstallIcon from '@mui/icons-material/InstallMobileOutlined';
import { api, type UpdateStatus, UnauthorizedError } from '../api';
import { useExperience, type ExperienceProfile } from '../lib/experience';
import { useInstallPrompt } from '../hooks/useInstallPrompt';
import { m3Tokens, mono } from '../theme/m3';
import { filterSettingsSections, rebase, SETTINGS_SECTION_KEYWORDS, SETTINGS_SECTIONS, toDraft, toSettings, type Draft, type Endpoint, type Limits, type SettingsResponse, type SettingsSectionTitle, type SystemInfo } from '../lib/settings';
import type { PluginSummary } from '../types';
import { AppearanceSetting } from './AppearanceSetting';
import { AccessTokenSetting } from './AccessTokenSetting';
import { ApprovalRules } from './ApprovalRules';
import { BackupSetting } from './BackupSetting';
import { CopyButton } from './CopyButton';
import { CredentialsSetting } from './CredentialsSetting';
import { DiscordSetting } from './DiscordSetting';
import { Markdown } from './Markdown';
import { ModelSettings } from './ModelSettings';
import { NotificationSetting } from './NotificationSetting';
import { SearchField } from './SearchField';
import { ServerLog } from './ServerLog';
import { ServerStats } from './ServerStats';
import { SectionedPage, sectionProps } from './SectionedPage';
import { Loader } from './Shapes';

interface Props {
  updates?: UpdateStatus;
  plugins: PluginSummary[];
  /** Changes when the settings were changed anywhere. */
  version: number;
  /** Section requested from global search; scrolls to it when `key` changes. */
  focusSection?: { section: SettingsSectionTitle; key: number };
  onSaved: () => void;
  onError: (e: unknown) => void;
  onLogout?: () => void;
  onConfig?: (r: SettingsResponse) => void;
  onUpdates?: (status: UpdateStatus) => void;
  onStartChat?: (prompt: string, title?: string) => void;
}

function Section({ title, hint, children }: { title: SettingsSectionTitle; hint?: string; children: ReactNode }) {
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

export function SettingsView({ updates, plugins, version, focusSection, onSaved, onError, onLogout, onConfig, onUpdates, onStartChat }: Props) {
  const [saved, setSaved] = useState<Draft | null>(null);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [system, setSystem] = useState<SystemInfo | null>(null);
  const [limits, setLimits] = useState<Limits>({});
  const [endpoints, setEndpoints] = useState<Endpoint[]>([]);
  const [saving, setSaving] = useState(false);
  const [checkingUpdates, setCheckingUpdates] = useState(false);
  const [upgradeBusy, setUpgradeBusy] = useState(false);
  const [showNotes, setShowNotes] = useState(false);
  const [error, setError] = useState('');
  const [query, setQuery] = useState('');
  const install = useInstallPrompt();

  const checkForUpdates = async () => {
    setCheckingUpdates(true);
    try {
      const status = await api.checkUpdates();
      onUpdates?.(status);
    } catch (e) {
      onError(e);
    } finally {
      setCheckingUpdates(false);
    }
  };

  const startUpgrade = async (opts: { interrupt?: boolean; version?: string } = {}) => {
    setUpgradeBusy(true);
    try {
      const status = await api.startUpgrade(opts);
      onUpdates?.(status);
    } catch (e) {
      onError(e);
    } finally {
      setUpgradeBusy(false);
    }
  };

  const cancelUpgrade = async () => {
    setUpgradeBusy(true);
    try {
      const status = await api.cancelUpgrade();
      onUpdates?.(status);
    } catch (e) {
      onError(e);
    } finally {
      setUpgradeBusy(false);
    }
  };

  const savedRef = useRef<Draft | null>(null);
  const { profile, setProfile } = useExperience();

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

  useEffect(() => {
    if (focusSection) setQuery('');
  }, [focusSection]);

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

  const toggle = (label: string, key: 'showThinking' | 'autoMemory' | 'autoContinue' | 'autoResume', hint: string) => (
    <Box>
      <FormControlLabel control={<Switch checked={draft[key]} onChange={(e) => set({ [key]: e.target.checked })} />} label={label} />
      <Typography variant="caption" color="text.secondary" sx={{ display: 'block' }}>{hint}</Typography>
    </Box>
  );

  const availableSections = SETTINGS_SECTIONS.filter((s) => (s !== 'Updates' || updates) && (s !== 'Backup' || !system.managed));
  const dynamicKeywords: Partial<Record<SettingsSectionTitle, string>> = {
    ...SETTINGS_SECTION_KEYWORDS,
    Models: [
      SETTINGS_SECTION_KEYWORDS.Models,
      ...endpoints.flatMap((e) => [e.name, e.base_url, e.provider]),
      ...draft.models.flatMap((m) => [m.alias, m.model]),
    ].join(' '),
    System: [
      SETTINGS_SECTION_KEYWORDS.System,
      system.listen_addr,
      system.gateway_url,
      system.workspace_path,
      system.config_dir,
      ...Object.keys(system.unavailable_tools),
    ].join(' '),
  };
  const visibleSections = filterSettingsSections(availableSections, query, dynamicKeywords);
  const show = (title: SettingsSectionTitle) => visibleSections.includes(title);
  const trimmedQuery = query.trim();

  const actions = (
    <>
      {dirty && <Button disabled={saving} onClick={() => { setDraft(saved); setError(''); }}>Discard</Button>}
      <Button variant="contained" disabled={!dirty || saving} onClick={save}>Save</Button>
    </>
  );

  const toolbar = (
    <Stack direction="row" alignItems="center" spacing={1.5} sx={{ pb: 1.5 }}>
      <Box component="search" aria-label="Search settings" sx={{ flex: 1, maxWidth: 440 }}>
        <SearchField
          label="Search settings"
          value={query}
          onChange={setQuery}
          onKeyDown={(e) => {
            if (e.key === 'Escape' && query) {
              e.preventDefault();
              setQuery('');
            }
          }}
          autoFocus={false}
          clearable
        />
      </Box>
      {trimmedQuery && visibleSections.length > 0 && (
        <Typography role="status" variant="caption" color="text.secondary" sx={{ whiteSpace: 'nowrap' }}>
          {visibleSections.length} {visibleSections.length === 1 ? 'section' : 'sections'}
        </Typography>
      )}
    </Stack>
  );

  return (
    <SectionedPage title="Settings" sections={visibleSections} actions={actions} toolbar={toolbar} scrollTo={focusSection} error={error}>
      <Box component="fieldset" disabled={saving} sx={{ minWidth: 0, m: 0, p: 0, border: 0 }}>
        {visibleSections.length === 0 && (
          <Stack role="status" alignItems="center" spacing={1.5} sx={{ py: 8, textAlign: 'center' }}>
            <Typography variant="body1" color="text.secondary">
              No settings match “{trimmedQuery}”.
            </Typography>
            <Button size="small" onClick={() => setQuery('')}>Clear search</Button>
          </Stack>
        )}
        {updates && show('Updates') && (() => {
          const upgrade = updates.upgrade;
          const upgrading = upgrade?.state === 'downloading' || upgrade?.state === 'waiting' || upgrade?.state === 'restarting';
          const canUpgrade = Boolean(
            updates.available
            && updates.channel === 'release'
            && (!upgrade || upgrade.state === 'idle' || upgrade.state === 'failed'),
          );
          const repo = updates.repo || 'hnasheralneam/chaski';
          const target = upgrade?.target || updates.available;
          return (
            <Section title="Updates">
              <Stack spacing={1}>
                <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>
                  Installed {updates.installed} · {updates.channel === 'git' ? 'Git main' : 'Versioned releases'} · Automatic patches {updates.automatic ? 'on' : 'off'}
                </Typography>
                {updates.pin && <Typography variant="body2">Pinned to {updates.pin}. Set CHASKI_VERSION=latest when running the installer to unpin.</Typography>}
                {updates.available ? <>
                  <Link href={`https://github.com/${repo}/${updates.channel === 'git' ? 'commit/' : 'releases/tag/'}${updates.available}`} target="_blank" rel="noopener noreferrer" sx={{ overflowWrap: 'anywhere' }}>
                    Available {updates.available}
                  </Link>
                  {updates.automatic && updates.patch && <Typography variant="body2">Next automatic patch is {updates.patch}.</Typography>}
                  {!updates.upgrade_command && (
                    <Typography variant="body2">{updates.channel === 'git'
                      ? 'Pull the main image and recreate the Chaski service, or rebuild the binary from main and restart.'
                      : 'Run install.sh with the same CHASKI_DIR to upgrade. Restart Chaski if you run it directly.'}</Typography>
                  )}
                </> : <Typography variant="body2">{{
                  current: 'Up to date', unknown: 'Unable to compare this build', disabled: 'Update checks disabled',
                  checking: updates.failed ? 'Waiting to retry' : 'Checking for updates…', available: '',
                }[updates.state]}</Typography>}
                {updates.upgrade_command && (
                  <Stack direction="row" alignItems="center" spacing={1} sx={{ px: 1.5, py: 0.75, borderRadius: 2, bgcolor: m3Tokens.surfaceContainerHigh }}>
                    <Typography component="code" sx={{ flex: 1, minWidth: 0, fontFamily: mono, fontSize: 12.5, overflowWrap: 'anywhere' }}>
                      {updates.upgrade_command}
                    </Typography>
                    <CopyButton label="Copy upgrade command" text={() => updates.upgrade_command!} />
                  </Stack>
                )}
                {upgrade?.state === 'downloading' && (
                  <Stack direction="row" alignItems="center" spacing={1} role="status">
                    <CircularProgress size={16} />
                    <Typography variant="body2">Downloading {target}…</Typography>
                  </Stack>
                )}
                {upgrade?.state === 'waiting' && (
                  <Stack spacing={1} role="status">
                    <Stack direction="row" alignItems="center" spacing={1}>
                      <CircularProgress size={16} />
                      <Typography variant="body2">
                        Waiting for {upgrade.active_sessions || 'active'} session{upgrade.active_sessions === 1 ? '' : 's'} to finish before restarting into {target}…
                      </Typography>
                    </Stack>
                    <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                      <Button size="small" variant="contained" color="warning" disabled={upgradeBusy} onClick={() => void startUpgrade({ interrupt: true, version: upgrade.target })}>
                        Interrupt &amp; restart now
                      </Button>
                      <Button size="small" variant="outlined" disabled={upgradeBusy} onClick={() => void cancelUpgrade()}>
                        Cancel upgrade
                      </Button>
                    </Stack>
                  </Stack>
                )}
                {upgrade?.state === 'restarting' && (
                  <Stack direction="row" alignItems="center" spacing={1} role="status">
                    <CircularProgress size={16} />
                    <Typography variant="body2">{upgrade.message || `Restarting into ${target}…`}</Typography>
                  </Stack>
                )}
                {upgrade?.state === 'failed' && (
                  <Typography variant="body2" color="error" role="alert">
                    {upgrade.error || 'Upgrade failed.'}
                  </Typography>
                )}
                {updates.notes && (
                  <Box>
                    <Button size="small" variant="text" onClick={() => setShowNotes((v) => !v)} aria-expanded={showNotes} sx={{ px: 0.5 }}>
                      {showNotes ? 'Hide release notes' : 'Release notes'}
                    </Button>
                    <Collapse in={showNotes}>
                      <Box sx={{ mt: 1, p: 2, borderRadius: 3, bgcolor: m3Tokens.surfaceContainer }}>
                        <Markdown text={updates.notes} />
                      </Box>
                    </Collapse>
                  </Box>
                )}
                {updates.checked && <Typography variant="caption">Last checked {new Date(updates.checked).toLocaleString()}</Typography>}
                {updates.failed && <Typography variant="body2">The latest check failed. Chaski will retry automatically.</Typography>}
                {updates.outcome && <Typography variant="body2">{updates.outcome}</Typography>}
                {(canUpgrade || (updates.state !== 'disabled' && updates.state !== 'unknown')) && (
                  <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap sx={{ pt: 0.5 }}>
                    {canUpgrade && (
                      <Button size="small" variant="contained" disabled={upgradeBusy || checkingUpdates} onClick={() => void startUpgrade({ version: updates.available })}>
                        Upgrade to {updates.available}
                      </Button>
                    )}
                    {updates.state !== 'disabled' && updates.state !== 'unknown' && (
                      <Button size="small" variant="outlined" onClick={checkForUpdates} disabled={checkingUpdates || upgrading || upgradeBusy}>
                        {checkingUpdates ? 'Checking…' : 'Check for updates'}
                      </Button>
                    )}
                  </Stack>
                )}
              </Stack>
            </Section>
          );
        })()}
        {show('Appearance') && (
          <Section title="Appearance">
            <Box sx={{ mb: 2.5, pb: 2, borderBottom: `1px solid ${m3Tokens.outlineVariant}` }}>
              <TextField
                select
                size="small"
                label="Interface style"
                value={profile}
                onChange={(e) => setProfile(e.target.value as ExperienceProfile)}
                helperText="General hides technical stats and groups maintenance items under Advanced. Coding tools still work when you ask."
                sx={{ minWidth: 220, maxWidth: 420 }}
              >
                <MenuItem value="general">General</MenuItem>
                <MenuItem value="developer">Developer</MenuItem>
              </TextField>
            </Box>
            <AppearanceSetting plugins={plugins} />
          </Section>
        )}

        {show('Models') && <Section title="Models" hint={`${system.managed ? 'Choose which models to offer.' : 'Connect any number of services, each with its own key, and choose which of their models to offer. Endpoints are saved as you add them; models with the Save button.'} Leave context empty to use the limit the endpoint reports.`}>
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
        </Section>}

        {show('Sessions') && <Section title="Sessions">
          <Stack direction={{ xs: 'column', md: 'row' }} spacing={2}>
            <TextField select fullWidth size="small" label="Name sessions automatically" value={draft.titles} onChange={(e) => set({ titles: e.target.value as Draft['titles'] })}>
              <MenuItem value="start">When the first message is sent</MenuItem>
              <MenuItem value="completion">After the first answer</MenuItem>
              <MenuItem value="off">Never</MenuItem>
            </TextField>
            {text('Subagents at the same time', 'maxSubagents', 'The others wait for their turn.')}
          </Stack>
          <Stack direction={{ xs: 'column', md: 'row' }} spacing={2} sx={{ mt: 2 }}>
            <TextField select fullWidth size="small" label="During long runs" value={draft.stepCheck} helperText="Chaski always pauses when it keeps repeating itself." onChange={(e) => set({ stepCheck: e.target.value as Draft['stepCheck'] })}>
              <MenuItem value="off">Keep working without a limit</MenuItem>
              <MenuItem value="remind">Remind the model to check its progress</MenuItem>
              <MenuItem value="pause">Pause and wait for me</MenuItem>
            </TextField>
            {draft.stepCheck !== 'off' && text(draft.stepCheck === 'pause' ? 'Pause after this many steps' : 'Remind every this many steps', 'maxSteps', 'A step is one answer from the model, usually with a tool call.')}
          </Stack>
          <Stack spacing={1.5} sx={{ mt: 2 }}>
            {draft.stepCheck === 'pause' && toggle('Keep going while the plan is unfinished', 'autoContinue', 'Instead of pausing, Chaski goes on by itself if its plan moved and has items left, at most five times per message.')}
            {toggle('Continue sessions stopped by restart', 'autoResume', 'When Chaski starts back up, sessions interrupted by a restart pick up where they left off.')}
            {toggle('Show the model’s thinking', 'showThinking', 'Adds a folded “Thought” row before answers.')}
            {toggle('Remember lasting facts about me', 'autoMemory', 'After a session goes quiet, Chaski may add a line to the wiki page “user”. Most sessions add nothing.')}
            <Typography variant="caption" color="text.secondary" sx={{ ml: 6, mt: -1 }}>
              <Link href="#/wiki/user">What Chaski remembers</Link>
            </Typography>
          </Stack>
        </Section>}

        {show('Notifications') && <Section title="Notifications"><NotificationSetting onError={onError} /></Section>}

        {show('Discord') && <Section title="Discord" hint="Run Chaski sessions from a Discord channel with threaded replies, slash commands, and approval buttons. Changes connect right away.">
          <DiscordSetting onError={onError} onChanged={onSaved} />
        </Section>}

        {show('Permissions') && <Section title="Permissions" hint="Checked from top to bottom; the first match decides, and anything else is allowed. Sessions with full access skip the questions but still obey Deny.">
          <ApprovalRules rules={draft.approvals} onChange={(approvals) => set({ approvals })} />
        </Section>}

        {show('Credentials') && <Section title="Credentials" hint="Logins you gave Chaski for its commands. The values stay on the server and are not shown to the model.">
          <CredentialsSetting version={version} onError={onError} />
        </Section>}

        {show('Compaction') && <Section title="Compaction" hint="Older messages are summarized when a session nears its model's context limit.">
          <Stack direction={{ xs: 'column', md: 'row' }} spacing={2}>
            {text('Start at (% of context)', 'thresholdPct', 'Between 10 and 95.')}
            {text('Recent messages to keep (% of context)', 'keepPct', 'The newest messages stay next to the summary.')}
            {text('Shorten tool results over (bytes)', 'pruneBytes', 'Applies to older messages.')}
          </Stack>
        </Section>}

        {show('Web access') && <Section title="Web access" hint="Leave an address empty to turn its tool off for new sessions.">
          <Stack direction={{ xs: 'column', md: 'row' }} spacing={2}>
            {text('SearXNG address', 'searxng', 'Used by web_search.', 'url')}
            {text('Firecrawl address', 'firecrawl', 'Used by web_read.', 'url')}
          </Stack>
        </Section>}

        {show('Backup') && <Section title="Backup" hint="Everything in one zip file: sessions, settings, tools, plugins, wiki, and the workspace. Use it to move Chaski to another machine.">
          <BackupSetting onError={onError} />
        </Section>}

        {show('System') && <Section title="System" hint="Access token changes apply immediately. Other settings are read-only — change them in config.yaml or .env, then restart Chaski.">
          {(install.canInstall || install.isIos || (!install.isInstalled && !install.isSecureContext)) && (
            <Stack direction={{ xs: 'column', sm: 'row' }} alignItems={{ xs: 'flex-start', sm: 'center' }} spacing={1.5} sx={{ mb: 2.5, pb: 2, borderBottom: `1px solid ${m3Tokens.outlineVariant}` }}>
              <Box sx={{ flex: 1 }}>
                <Typography component="h3" variant="body2" fontWeight={600}>Install Chaski</Typography>
                <Typography variant="caption" color="text.secondary">
                  {install.canInstall
                    ? 'Add Chaski to your home screen or desktop for faster access and a full-screen window.'
                    : install.isIos
                      ? 'On iOS Safari, tap Share and choose “Add to Home Screen”.'
                      : 'Open Chaski over HTTPS (or localhost) to install it as an app.'}
                </Typography>
              </Box>
              {install.canInstall && (
                <Button variant="contained" size="small" startIcon={<InstallIcon />} onClick={() => void install.promptInstall()}>
                  Install app
                </Button>
              )}
            </Stack>
          )}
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
        </Section>}

        {show('Server stats') && <Section title="Server stats" hint="Live CPU, memory, disk, and process usage for this Chaski server."><ServerStats onError={onError} /></Section>}

        {show('Server problems') && <Section title="Server problems" hint="What went wrong on the server recently, newest first. Kept across restarts."><ServerLog onError={onError} onInvestigate={onStartChat} /></Section>}
      </Box>
    </SectionedPage>
  );
}
