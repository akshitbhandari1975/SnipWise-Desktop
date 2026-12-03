; Compile only from scripts/build-windows-installer.sh. The release bundle and
; WebView2 bootstrapper are explicit inputs, never fetched during compilation.
#ifndef MyVersion
  #error MyVersion is required
#endif
#ifndef BundleDir
  #error BundleDir is required
#endif
#ifndef WebView2Bootstrapper
  #error WebView2Bootstrapper is required
#endif
#ifndef OutputDir
  #error OutputDir is required
#endif

[Setup]
AppId={{C4E22C68-3D05-4B6F-A048-228C426E33D9}
AppName=SnipWise
AppVersion={#MyVersion}
AppPublisher=SnipWise
DefaultDirName={localappdata}\Programs\SnipWise
DefaultGroupName=SnipWise
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
OutputDir={#OutputDir}
OutputBaseFilename=SnipWise-Setup-{#MyVersion}-x64
SetupIconFile=..\agent\cmd\snipwise-agent\snipwise.ico
UninstallDisplayIcon={app}\SnipWise.exe
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
CloseApplications=yes
DisableWelcomePage=no
DisableDirPage=no
DisableProgramGroupPage=yes
DisableReadyPage=no
DisableFinishedPage=no
InfoBeforeFile=tester-setup.txt

[Files]
Source: "{#BundleDir}\SnipWise.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#BundleDir}\www\*"; DestDir: "{app}\www"; Flags: ignoreversion recursesubdirs createallsubdirs
Source: "{#WebView2Bootstrapper}"; DestDir: "{tmp}"; DestName: "MicrosoftEdgeWebView2Setup.exe"; Flags: deleteafterinstall

[Icons]
Name: "{group}\SnipWise"; Filename: "{app}\SnipWise.exe"
Name: "{autodesktop}\SnipWise"; Filename: "{app}\SnipWise.exe"; Tasks: desktopicon

[Tasks]
Name: "desktopicon"; Description: "Create a desktop shortcut"; GroupDescription: "Additional shortcuts:"; Flags: unchecked

[Run]
Filename: "{tmp}\MicrosoftEdgeWebView2Setup.exe"; Parameters: "/silent /install"; StatusMsg: "Installing Microsoft Edge WebView2 Runtime..."; Flags: waituntilterminated; Check: not WebView2Installed
Filename: "{app}\SnipWise.exe"; Description: "Launch SnipWise"; Flags: nowait postinstall skipifsilent
Filename: "{app}\SnipWise.exe"; Flags: nowait skipifnotsilent; Check: ShouldLaunchAfterSilentInstall

[Code]
function ShouldLaunchAfterSilentInstall: Boolean;
begin
  Result := CompareText(ExpandConstant('{param:NoLaunch|0}'), '1') <> 0;
end;

function WebView2Installed: Boolean;
var
  Version: string;
  Key: string;
begin
  Key := 'Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}';
  Result := (RegQueryStringValue(HKCU, Key, 'pv', Version) and (Version <> '') and (Version <> '0.0.0.0')) or
    (RegQueryStringValue(HKLM32, Key, 'pv', Version) and (Version <> '') and (Version <> '0.0.0.0'));
end;
