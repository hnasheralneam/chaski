; Installer of the desktop app for Windows: iscc /DVersion=1.2.3 /DBinary=C:\path\chaski-client.exe /O<folder> chaski.iss
[Setup]
AppId={{6B0E2A53-5C0B-4C8E-9B53-0B7E0A6D8C41}
AppName=Chaski
AppVersion={#Version}
AppPublisher=Chaski
AppPublisherURL=https://mychaski.dev
; For this user only, so Windows does not ask for an administrator.
PrivilegesRequired=lowest
DefaultDirName={localappdata}\Programs\Chaski
DisableDirPage=yes
DisableProgramGroupPage=yes
DisableReadyPage=yes
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
SetupIconFile=chaski.ico
UninstallDisplayIcon={app}\chaski.ico
UninstallDisplayName=Chaski
OutputBaseFilename=Chaski-Setup
WizardStyle=modern
Compression=lzma2
SolidCompression=yes

[Files]
Source: "{#Binary}"; DestDir: "{app}"; DestName: "chaski-client.exe"; Flags: ignoreversion
Source: "chaski.ico"; DestDir: "{app}"
Source: "..\..\LICENSE"; DestDir: "{app}"

[Icons]
Name: "{autoprograms}\Chaski"; Filename: "{app}\chaski-client.exe"; IconFilename: "{app}\chaski.ico"

[Registry]
Root: HKCU; Subkey: "Software\Classes\chaski"; ValueType: string; ValueData: "URL:Chaski Protocol"; Flags: uninsdeletekey
Root: HKCU; Subkey: "Software\Classes\chaski"; ValueType: string; ValueName: "URL Protocol"; ValueData: ""
Root: HKCU; Subkey: "Software\Classes\chaski\shell\open\command"; ValueType: string; ValueData: """{app}\chaski-client.exe"" ""%1"""

[Run]
Filename: "{app}\chaski-client.exe"; Description: "Open Chaski"; Flags: nowait postinstall skipifsilent
