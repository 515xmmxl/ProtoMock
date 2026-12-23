; ProtoMock Windows 安装脚本（Inno Setup 6）
#define AppName "ProtoMock"
#ifndef AppVersion
  #define AppVersion "0.0.0"
#endif
#ifndef AppExe
  #define AppExe "..\..\dist\protomock.exe"
#endif

[Setup]
AppId={{8F3C5B1E-7A42-4D9B-A6E8-2C1D9F4B7E01}
AppName={#AppName}
AppVersion={#AppVersion}
AppPublisher=ProtoMock
AppPublisherURL=https://github.com/515xmmxl/ProtoMock
AppSupportURL=https://github.com/515xmmxl/ProtoMock/issues
DefaultDirName={autopf}\ProtoMock
DefaultGroupName=ProtoMock
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
OutputDir=..\..\dist
OutputBaseFilename=ProtoMock-Setup-{#AppVersion}-win-x64
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
SetupIconFile=protomock.ico
ArchitecturesAllowed=x64
ArchitecturesInstallIn64BitMode=x64
UninstallDisplayIcon={app}\protomock.exe

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"; GroupDescription: "附加任务:"

[Dirs]
; 默认用户配置目录（首次启动时服务端也会自动生成示例配置）
Name: "{userappdata}\ProtoMock"

[Files]
Source: "{#AppExe}"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\examples\protomock.yaml"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\examples\fixtures\users.json"; DestDir: "{app}\fixtures"; Flags: ignoreversion
Source: "..\..\README.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\ProtoMock"; Filename: "{app}\protomock.exe"; WorkingDir: "{userappdata}\ProtoMock"
Name: "{group}\卸载 ProtoMock"; Filename: "{uninstallexe}"
Name: "{autodesktop}\ProtoMock"; Filename: "{app}\protomock.exe"; WorkingDir: "{userappdata}\ProtoMock"; Tasks: desktopicon

[Run]
Filename: "{app}\protomock.exe"; WorkingDir: "{userappdata}\ProtoMock"; Description: "启动 ProtoMock（自动打开浏览器管理台）"; Flags: nowait postinstall skipifsilent
