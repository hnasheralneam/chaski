import { useCallback, useEffect, useRef, useState } from 'react';
import { Box, Button, Link, Stack, TextField, Typography } from '@mui/material';
import { api, type UpdateStatus, UnauthorizedError } from '../api';
import { filterSettingsSections, rebase, SETTINGS_SECTION_KEYWORDS, SETTINGS_SECTIONS, toDraft, toSettings, type Draft, type Endpoint, type Limits, type SettingsResponse, type SettingsSectionTitle, type SystemInfo } from '../lib/settings';
import type { PluginSummary } from '../types';
import { AppearanceSetting } from './AppearanceSetting';
import { ApprovalRules } from './ApprovalRules';
import { BackupSetting } from './BackupSetting';
import { CredentialsSetting } from './CredentialsSetting';
import { DiscordSetting } from './DiscordSetting';
import { ModelSettings } from './ModelSettings';
import { NotificationSetting } from './NotificationSetting';
import { SearchField } from './SearchField';
import { SectionedPage } from './SectionedPage';
import { ServerLog } from './ServerLog';
import { ServerStats } from './ServerStats';
import { Choice, NumberStepper, PercentRow, Pick, Section, SettingGroup, SettingRow, SwitchRow } from './SettingRows';
import { Loader } from './Shapes';
import { SystemSetting } from './SystemSetting';
import { UpdateSetting } from './UpdateSetting';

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

const TITLES: { value: Draft['titles']; label: string }[] = [{ value: 'start', label: 'First message' }, { value: 'completion', label: 'First answer' }, { value: 'off', label: 'Never' }];

const STEP_CHECKS: { value: Draft['stepCheck']; label: string }[] = [{ value: 'off', label: 'Keep working without a limit' }, { value: 'remind', label: 'Remind the model to check its progress' }, { value: 'pause', label: 'Pause and wait for me' }];
const STEPS_LABEL = { off: '', remind: 'Remind every this many steps', pause: 'Pause after this many steps' };

export function SettingsView({ updates, plugins, version, focusSection, onSaved, onError, onLogout, onConfig, onUpdates, onStartChat }: Props) {
  const [saved, setSaved] = useState<Draft | null>(null);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [system, setSystem] = useState<SystemInfo | null>(null);
  const [limits, setLimits] = useState<Limits>({});
  const [endpoints, setEndpoints] = useState<Endpoint[]>([]);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [query, setQuery] = useState('');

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

  const address = (title: string, key: 'searxng' | 'firecrawl', hint: string) => (
    <SettingRow wide title={title} hint={hint} control={(ids) => (
      <TextField
        variant="filled" hiddenLabel size="small" type="url" placeholder="https://…" value={draft[key]} onChange={(e) => set({ [key]: e.target.value })}
        slotProps={{ htmlInput: { 'aria-label': title, 'aria-describedby': ids['aria-describedby'] } }} sx={{ width: { xs: '100%', sm: 340 } }}
      />
    )} />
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
        {updates && show('Updates') && <Section title="Updates"><UpdateSetting updates={updates} consoleURL={system.enterprise_url || system.relay_url} onUpdates={onUpdates} onError={onError} /></Section>}

        {show('Appearance') && <Section title="Appearance" hint="Applies right away. Everything but the interface style syncs across browsers and devices.">
          <AppearanceSetting plugins={plugins} />
        </Section>}

        {show('Models') && <Section title="Models" hint={system.managed ? 'Choose which models to offer.' : 'Connect any number of services, each with its own key, and choose which of their models to offer. Endpoints are saved as you add them; models with the Save button.'}>
          <ModelSettings
            endpoints={endpoints} limits={limits} managed={system.managed ? { dashboard: (system.enterprise_url || system.relay_url) } : undefined} onEndpoints={setEndpoints}
            onLimits={(id, next) => setLimits((prev) => ({ ...prev, [id]: { ...prev[id], ...next } }))}
            onRemoved={dropEndpoint} revision={JSON.stringify(saved?.models)}
            claudeGateway={draft.claudeGateway} codexGateway={draft.codexGateway} onGateways={set}
            rows={draft.models} defaultAlias={draft.defaultAlias} codingAlias={draft.codingAlias} fallbacks={draft.fallbacks} onRows={(models) => set({ models })} onDefault={(defaultAlias) => set({ defaultAlias })} onCoding={(codingAlias) => set({ codingAlias })}
            onFallbacks={(fallbacks) => set({ fallbacks })}
          />
        </Section>}

        {show('Sessions') && <Section title="Sessions">
          <Stack spacing={3}>
            <SettingGroup>
              <SettingRow wide title="Name sessions automatically" hint="After the first message is sent, or once it is answered." control={(ids) => <Choice {...ids} value={draft.titles} options={TITLES} onChange={(titles) => set({ titles })} />} />
              <SwitchRow title="Show the model’s thinking" hint="Adds a folded “Thought” row before answers." checked={draft.showThinking} onChange={(showThinking) => set({ showThinking })} />
              <SwitchRow title="Remember lasting facts about me" hint="After a session goes quiet, Chaski may add a line to the wiki page “user”. Most sessions add nothing." checked={draft.autoMemory} onChange={(autoMemory) => set({ autoMemory })}>
                <Link variant="body2" href="#/wiki/user">What Chaski remembers</Link>
              </SwitchRow>
              <SwitchRow title="Sites" hint="Publish, preview, and share web apps built in sessions. Existing sites stay on disk when off." checked={draft.sitesEnabled} onChange={(sitesEnabled) => set({ sitesEnabled })} />
            </SettingGroup>
            <SettingGroup label="Long work">
              <SettingRow wide title="During long runs" hint="Chaski always pauses when it keeps repeating itself." control={(ids) => <Pick {...ids} value={draft.stepCheck} options={STEP_CHECKS} placeholder="Choose" onChange={(v) => set({ stepCheck: v as Draft['stepCheck'] })} />} />
              {draft.stepCheck !== 'off' && <SettingRow wide title={STEPS_LABEL[draft.stepCheck]} hint="A step is one answer from the model, usually with a tool call." control={(ids) => <NumberStepper {...ids} label={STEPS_LABEL[draft.stepCheck]} value={draft.maxSteps} min={1} max={1000} step={5} onChange={(maxSteps) => set({ maxSteps })} />} />}
              {draft.stepCheck === 'pause' && <SwitchRow title="Keep going while the plan is unfinished" hint="Instead of pausing, Chaski goes on by itself if its plan moved and has items left, at most five times per message." checked={draft.autoContinue} onChange={(autoContinue) => set({ autoContinue })} />}
              <SettingRow wide title="Subagents at the same time" hint="The others wait for their turn." control={(ids) => <NumberStepper {...ids} label="Subagents at the same time" value={draft.maxSubagents} min={1} max={100} onChange={(maxSubagents) => set({ maxSubagents })} />} />
              <SwitchRow title="Continue sessions stopped by restart" hint="When Chaski starts back up, sessions interrupted by a restart pick up where they left off." checked={draft.autoResume} onChange={(autoResume) => set({ autoResume })} />
            </SettingGroup>
          </Stack>
        </Section>}

        {show('Notifications') && <Section title="Notifications" hint="For this browser only. Applies right away."><NotificationSetting onError={onError} /></Section>}

        {show('Discord') && <Section title="Discord" hint="Run Chaski sessions from a Discord channel with threaded replies, slash commands, and approval buttons. Changes connect right away.">
          <DiscordSetting onError={onError} onChanged={onSaved} />
        </Section>}

        {show('Permissions') && <Section title="Permissions" hint="Checked from top to bottom; the first match decides, and anything else is allowed. Sessions with full access skip the questions but still obey Deny.">
          <ApprovalRules rules={draft.approvals} onChange={(approvals) => set({ approvals })} />
        </Section>}

        {show('Credentials') && <Section title="Credentials" hint="Logins you gave Chaski for its commands. The values stay on the server and are not shown to the model.">
          <CredentialsSetting version={version} onError={onError} />
        </Section>}

        {show('Compaction') && <Section title="Compaction" hint="Older messages are summarized when a session nears its model’s context limit.">
          <SettingGroup>
            <PercentRow title="Start at" hint="How full the context is when older messages are summarized." value={draft.thresholdPct} min={10} max={95} onChange={(thresholdPct) => set({ thresholdPct })} />
            <PercentRow title="Recent messages to keep" hint="Share of the context. The newest messages stay next to the summary." value={draft.keepPct} min={1} max={40} onChange={(keepPct) => set({ keepPct })} />
            <SettingRow wide title="Shorten tool results over" hint="In bytes. Applies to older messages." control={(ids) => <NumberStepper {...ids} label="Shorten tool results over" value={draft.pruneBytes} min={0} max={Number.MAX_SAFE_INTEGER} step={512} width={96} onChange={(pruneBytes) => set({ pruneBytes })} />} />
          </SettingGroup>
        </Section>}

        {show('Web access') && <Section title="Web access" hint="Leave SearXNG empty to search with DuckDuckGo. Leave Firecrawl empty to fetch pages directly.">
          <SettingGroup>
            {address('SearXNG address', 'searxng', 'Used by web_search. Falls back to DuckDuckGo when empty.')}
            {address('Firecrawl address', 'firecrawl', 'Used by web_read. Fetches pages directly when empty.')}
          </SettingGroup>
        </Section>}

        {show('Backup') && <Section title="Backup" hint="Everything in one zip file: sessions, settings, tools, plugins, wiki, and the workspace. Use it to move Chaski to another machine.">
          <BackupSetting onError={onError} />
        </Section>}

        {show('System') && <Section title="System">
          <SystemSetting system={system} onLogout={onLogout} onError={onError} onToken={(r) => { accept(r, true); onConfig?.(r); }} />
        </Section>}

        {show('Server stats') && <Section title="Server stats" hint="Live CPU, memory, disk, and process usage for this Chaski server."><ServerStats onError={onError} /></Section>}

        {show('Server problems') && <Section title="Server problems" hint="What went wrong on the server recently, newest first. Kept across restarts."><ServerLog onError={onError} onInvestigate={onStartChat} /></Section>}
      </Box>
    </SectionedPage>
  );
}
