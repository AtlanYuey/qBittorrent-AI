; 追番助手安装程序。由 build.sh 调用：makensis -DVERSION=1.0.0 -DEXE=... -DOUT=...
Unicode true
SetCompressor /SOLID lzma
ManifestDPIAware true
!include "MUI2.nsh"
!include "x64.nsh"
!include "FileFunc.nsh"

!define NAME "追番助手"
!define KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\ZhuiFan"
!define RUN "Software\Microsoft\Windows\CurrentVersion\Run"

Name "${NAME}"
OutFile "${OUT}"
InstallDir "$PROGRAMFILES64\ZhuiFan"
RequestExecutionLevel admin
BrandingText "${NAME} ${VERSION}"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "${NAME}"
VIAddVersionKey "FileDescription" "${NAME} 安装程序"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "AtlanYuey"

!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TEXT "这会在这台电脑上安装${NAME}。$\r$\n$\r$\n安装前请确认已经装好 qBittorrent，并在它的“工具 → 选项 → Web UI”里勾选了启用。$\r$\n$\r$\n点“下一步”继续。"
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_TEXT "启动${NAME}"
!define MUI_FINISHPAGE_RUN_FUNCTION Launch

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "SimpChinese"

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP "${NAME}需要 64 位的 Windows 10 或更新版本。" /SD IDOK
    Abort
  ${EndIf}
  SetRegView 64
  ReadRegStr $0 HKLM "${KEY}" "InstallLocation"
  ${If} $0 != ""
    StrCpy $INSTDIR $0
  ${EndIf}
FunctionEnd

Function un.onInit
  SetRegView 64
FunctionEnd

; 通过资源管理器启动，避免程序带着管理员权限运行。
Function Launch
  Exec '"$WINDIR\explorer.exe" "$INSTDIR\ZhuiFan.exe"'
FunctionEnd

Section "${NAME}" SecMain
  SectionIn RO
  nsExec::Exec 'taskkill /F /IM ZhuiFan.exe'
  Pop $0
  Sleep 800
  SetOutPath "$INSTDIR"
  File "/oname=ZhuiFan.exe" "${EXE}"
  SetOutPath "$INSTDIR\fonts"
  File "/oname=AtlanYueySansRSC-SemiBold.ttf" "${FONT}"
  File "/oname=OFL.txt" "${FONTLIC}"
  SetOutPath "$INSTDIR"
  WriteUninstaller "$INSTDIR\uninstall.exe"
  CreateShortcut "$SMPROGRAMS\${NAME}.lnk" "$INSTDIR\ZhuiFan.exe"

  WriteRegStr HKLM "${KEY}" "DisplayName" "${NAME}"
  WriteRegStr HKLM "${KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${KEY}" "DisplayIcon" "$INSTDIR\ZhuiFan.exe"
  WriteRegStr HKLM "${KEY}" "Publisher" "AtlanYuey"
  WriteRegStr HKLM "${KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKLM "${KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKLM "${KEY}" "NoModify" 1
  WriteRegDWORD HKLM "${KEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  IntFmt $0 "0x%08X" $0
  WriteRegDWORD HKLM "${KEY}" "EstimatedSize" "$0"
SectionEnd

Section "安装字幕字体（AtlanYuey 圆体）" SecFont
  ; 与 AY-Fonts 自带的安装脚本用同样的文件名和登记名，两边可以互相覆盖升级。
  ; 已经装过就不动它。
  IfFileExists "$FONTS\AtlanYueySansRSC-SemiBold.ttf" fontdone
  CopyFiles /SILENT "$INSTDIR\fonts\AtlanYueySansRSC-SemiBold.ttf" "$FONTS\AtlanYueySansRSC-SemiBold.ttf"
  WriteRegStr HKLM "SOFTWARE\Microsoft\Windows NT\CurrentVersion\Fonts" "AtlanYueySansRSC-SemiBold (TrueType)" "AtlanYueySansRSC-SemiBold.ttf"
  System::Call 'gdi32::AddFontResourceW(w "$FONTS\AtlanYueySansRSC-SemiBold.ttf") i .r0'
  SendMessage ${HWND_BROADCAST} ${WM_FONTCHANGE} 0 0 /TIMEOUT=3000
  fontdone:
SectionEnd

Section "允许局域网访问（添加防火墙规则）" SecFire
  nsExec::Exec 'netsh advfirewall firewall delete rule name="ZhuiFan"'
  Pop $0
  ; 只放行同一局域网的设备，不对外网开放。
  nsExec::Exec 'netsh advfirewall firewall add rule name="ZhuiFan" dir=in action=allow program="$INSTDIR\ZhuiFan.exe" protocol=TCP remoteip=localsubnet profile=any enable=yes'
  Pop $0
  DetailPrint "防火墙规则：$0"
SectionEnd

Section "开机后自动启动" SecAuto
  WriteRegStr HKCU "${RUN}" "ZhuiFan" '"$INSTDIR\ZhuiFan.exe" --tray'
SectionEnd

Section "桌面快捷方式" SecDesk
  CreateShortcut "$DESKTOP\${NAME}.lnk" "$INSTDIR\ZhuiFan.exe"
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SecMain} "主程序"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecFont} "字幕默认用的字体，来自 AY-Fonts。卸载本程序时会保留。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecFire} "让家里其他电脑和手机能打开管理页面。只对同一局域网放行。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecAuto} "登录 Windows 后在托盘里自动运行。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecDesk} "在桌面放一个图标。"
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Section "Uninstall"
  nsExec::Exec 'taskkill /F /IM ZhuiFan.exe'
  Pop $0
  Sleep 800
  nsExec::Exec 'netsh advfirewall firewall delete rule name="ZhuiFan"'
  Pop $0
  Delete "$INSTDIR\ZhuiFan.exe"
  Delete "$INSTDIR\uninstall.exe"
  Delete "$INSTDIR\fonts\AtlanYueySansRSC-SemiBold.ttf"
  Delete "$INSTDIR\fonts\OFL.txt"
  RMDir "$INSTDIR\fonts"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\${NAME}.lnk"
  Delete "$DESKTOP\${NAME}.lnk"
  DeleteRegValue HKCU "${RUN}" "ZhuiFan"
  DeleteRegKey HKLM "${KEY}"
  MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "要同时删除追番记录和设置吗？$\r$\n$\r$\n已下载的视频和字幕不会被删除。" /SD IDNO IDNO keep
  RMDir /r "$APPDATA\ZhuiFan"
  keep:
SectionEnd
