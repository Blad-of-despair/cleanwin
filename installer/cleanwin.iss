; Inno Setup 6 installer script for CleanWin
; Builds a single per-user Windows installer (no admin required to install).

#define MyAppName "CleanWin"
#define MyAppVersion "2.0.0"
#define MyAppPublisher "CleanWin Contributors"
#define MyAppURL "https://github.com/Blad-of-despair/cleanwin"
#define MyAppExeName "cleanwin-explorer.exe"
#define MyTransferExeName "cleanwin-transfer.exe"
#define MyCLIExeName "cleanwin.exe"

[Setup]
AppId={{8C9EC9AE-1AB9-4FCE-BCAA-928B51FB0E8A}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
AppPublisher={#MyAppPublisher}
AppPublisherURL={#MyAppURL}
AppSupportURL={#MyAppURL}/issues
AppUpdatesURL={#MyAppURL}/releases
DefaultDirName={autopf}\{#MyAppName}
DefaultGroupName={#MyAppName}
AllowNoIcons=yes
LicenseFile=..\LICENSE
OutputDir=..\dist\installer
OutputBaseFilename=CleanWin-Setup-{#MyAppVersion}
SetupIconFile=..\assets\cleanwin.ico
UninstallDisplayIcon={app}\cleanwin.ico
Compression=lzma2/ultra64
SolidCompression=yes
WizardStyle=modern
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
CloseApplications=yes
RestartApplications=no
ChangesEnvironment=yes

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "Create a &Desktop shortcut for CleanWin Explorer"; GroupDescription: "Additional icons:"; Flags: unchecked
Name: "addtopath"; Description: "Add &cleanwin CLI to your user PATH"; GroupDescription: "Command-line tools:"

[Files]
Source: "..\cleanwin-explorer.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\cleanwin-transfer.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\cleanwin.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\assets\cleanwin.ico"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\README.md"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\{#MyAppName}\CleanWin Explorer"; Filename: "{app}\{#MyAppExeName}"; IconFilename: "{app}\cleanwin.ico"; Comment: "Fast Windows file manager, search, and storage cleanup"
Name: "{autoprograms}\{#MyAppName}\CleanWin Fast Transfer"; Filename: "{app}\{#MyTransferExeName}"; IconFilename: "{app}\cleanwin.ico"; Comment: "Lightweight drag-and-drop fast file copy and move tool"
Name: "{autoprograms}\{#MyAppName}\Uninstall CleanWin"; Filename: "{uninstallexe}"
Name: "{autodesktop}\CleanWin Explorer"; Filename: "{app}\{#MyAppExeName}"; IconFilename: "{app}\cleanwin.ico"; Tasks: desktopicon

[Run]
Filename: "{app}\{#MyAppExeName}"; Description: "Launch CleanWin Explorer"; Flags: nowait postinstall skipifsilent

[Code]
procedure AddDirToUserPath(DirToAdd: String);
var
  OldPath: String;
begin
  if not RegQueryStringValue(HKCU, 'Environment', 'Path', OldPath) then
    OldPath := '';
  if Pos(';' + LowerCase(DirToAdd) + ';', ';' + LowerCase(OldPath) + ';') > 0 then
    exit;
  if (OldPath <> '') and (Copy(OldPath, Length(OldPath), 1) <> ';') then
    OldPath := OldPath + ';';
  RegWriteExpandStringValue(HKCU, 'Environment', 'Path', OldPath + DirToAdd);
end;

procedure RemoveDirFromUserPath(DirToRemove: String);
var
  OldPath, NewPath, Part, LowerTarget: String;
  P: Integer;
begin
  if not RegQueryStringValue(HKCU, 'Environment', 'Path', OldPath) then
    exit;
  LowerTarget := LowerCase(DirToRemove);
  NewPath := '';
  while OldPath <> '' do
  begin
    P := Pos(';', OldPath);
    if P > 0 then
    begin
      Part := Copy(OldPath, 1, P - 1);
      Delete(OldPath, 1, P);
    end
    else
    begin
      Part := OldPath;
      OldPath := '';
    end;
    if (Part <> '') and (LowerCase(Part) <> LowerTarget) then
    begin
      if NewPath <> '' then
        NewPath := NewPath + ';';
      NewPath := NewPath + Part;
    end;
  end;
  RegWriteExpandStringValue(HKCU, 'Environment', 'Path', NewPath);
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if (CurStep = ssPostInstall) and WizardIsTaskSelected('addtopath') then
    AddDirToUserPath(ExpandConstant('{app}'));
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usPostUninstall then
    RemoveDirFromUserPath(ExpandConstant('{app}'));
end;
