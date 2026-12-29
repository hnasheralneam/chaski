import { useState } from 'react';
import { Button, Link, Stack } from '@mui/material';
import ComputerIcon from '@mui/icons-material/ComputerOutlined';
import InstallIcon from '@mui/icons-material/InstallMobileOutlined';
import LogoutIcon from '@mui/icons-material/Logout';
import { useInstallPrompt } from '../hooks/useInstallPrompt';
import { acceptsComputers } from '../lib/desktopApp';
import type { SettingsResponse, SystemInfo } from '../lib/settings';
import { AccessTokenSetting } from './AccessTokenSetting';
import { ConnectComputerDialog, thisSystem } from './ConnectComputerDialog';
import { FactList, SettingGroup, SettingRow } from './SettingRows';
import { ShapeIcon } from './Shapes';

interface Props {
  system: SystemInfo;
  onToken: (r: SettingsResponse) => void;
  onLogout?: () => void;
  onError: (e: unknown) => void;
}

/** The apps, access to this server, and what only its files can change. */
export function SystemSetting({ system, onToken, onLogout, onError }: Props) {
  const [connecting, setConnecting] = useState(false);
  const install = useInstallPrompt();
  const installable = install.canInstall || install.isIos || (!install.isInstalled && !install.isSecureContext);
  const computers = !system.managed && acceptsComputers(location.hostname) && thisSystem();
  const consoleURL = system.managed ? system.enterprise_url || system.relay_url : undefined;

  return (
    <Stack spacing={3}>
      {(installable || computers) && (
        <SettingGroup label="Apps">
          {installable && (
            <SettingRow
              title="Install Chaski" leading={<ShapeIcon size={40}><InstallIcon /></ShapeIcon>}
              hint={install.canInstall
                ? 'Add Chaski to your home screen or desktop for faster access and a full-screen window.'
                : install.isIos
                  ? 'On iOS Safari, tap Share and choose “Add to Home Screen”.'
                  : 'Open Chaski over HTTPS (or localhost) to install it as an app.'}
              wide={install.canInstall} control={install.canInstall && <Button variant="tonal" onClick={() => void install.promptInstall()}>Install app</Button>}
            />
          )}
          {computers && (
            <SettingRow
              title="Desktop app" hint="Lets Chaski run commands on your computer, after you approve it there." leading={<ShapeIcon size={40}><ComputerIcon /></ShapeIcon>}
              wide control={<Button variant="tonal" onClick={() => setConnecting(true)}>Get the app</Button>}
            />
          )}
        </SettingGroup>
      )}
      {(!system.managed || onLogout) && (
        <SettingGroup label="Access">
          {!system.managed && (
            <SettingRow
              title="Access token"
              hint={system.auth_required
                ? 'Required to open Chaski. Changing it signs out other browsers and keeps this one signed in.'
                : 'Not set, so anyone who can reach this address has access. Set one to protect your sessions and API.'}
            >
              <AccessTokenSetting authRequired={system.auth_required} onChange={onToken} onError={onError} />
            </SettingRow>
          )}
          {onLogout && <SettingRow title="This browser" hint="Signed in" control={<Button variant="tonal" startIcon={<LogoutIcon />} onClick={onLogout}>Sign out</Button>} />}
        </SettingGroup>
      )}
      <SettingGroup label="Configuration" hint="Read-only here. Change these in config.yaml or .env, then restart Chaski.">
        {system.managed && (
          <SettingRow title="Managed instance" hint="Managed by Chaski Enterprise." wide control={consoleURL && (
            <Button variant="tonal" component={Link} href={`${consoleURL}/?return_to=${encodeURIComponent(window.location.pathname + window.location.hash)}`}>Open Enterprise Console</Button>
          )} />
        )}
        <FactList rows={[
          ['Address', `${system.listen_addr} (${system.loopback ? 'this machine only' : 'reachable from the network'})`],
          ...(system.managed ? [['Access token', system.auth_required ? 'Required' : 'Not set, anyone who can reach the address has access'] as [string, string]] : []),
          ['Model gateway', `${system.gateway_url || 'Not set'} (${system.gateway_key_set ? 'key set' : 'no key'})`],
          ['Discord', system.discord_enabled ? 'Configured' : 'Not configured'],
          ['Workspace', system.workspace_path],
          ['Config folder', system.config_dir],
          ...Object.entries(system.unavailable_tools).map(([tool, reason]): [string, string] => [`${tool} unavailable`, reason]),
        ]} />
      </SettingGroup>
      <ConnectComputerDialog open={connecting} onClose={() => setConnecting(false)} />
    </Stack>
  );
}
