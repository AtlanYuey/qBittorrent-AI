; AY-Anime 安装程序。由 build.sh 调用：makensis -DVERSION=0.0.1 -DBIN=文件夹 -DOUT=...
; 装过 1.x（追番助手）的电脑会直接转换过来，不用先卸载。
Unicode true
SetCompressor /SOLID lzma
ManifestDPIAware true
!include "MUI2.nsh"
!include "x64.nsh"
!include "FileFunc.nsh"
!include "WinVer.nsh"

!define NAME "AY-Anime"
!define UNINST "Software\Microsoft\Windows\CurrentVersion\Uninstall"
!define KEY "${UNINST}\AY-Anime"
!define RUN "Software\Microsoft\Windows\CurrentVersion\Run"
!define OLDNAME "追番助手"
!define OLDKEY "${UNINST}\ZhuiFan"
!ifndef S
  !define S "/"
!endif

Name "${NAME}"
OutFile "${OUT}"
InstallDir "$PROGRAMFILES64\AY-Anime"
RequestExecutionLevel admin
BrandingText "${NAME} ${VERSION}"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "${NAME}"
VIAddVersionKey "FileDescription" "${NAME} 安装程序"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "AtlanYuey"

Var Old      ; 1.x 的安装位置，没装过为空
Var Restart  ; 安装前后台程序正在运行，装完要接着运行
Var Desk     ; 1.x 在桌面放了图标
Var Hello
Var Tray     ; 连接端的托盘图标正在运行
Var Hold     ; 安装期间占着的互斥体

!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TEXT "$Hello"
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_TEXT "打开 ${NAME}"
!define MUI_FINISHPAGE_RUN_FUNCTION Launch

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "SimpChinese"

; 后台程序是否在运行：看它的互斥体。
!macro Alive NAME
  System::Call 'kernel32::OpenMutexW(i 0x100000, i 0, w "${NAME}") p .r0'
  ${If} $0 P<> 0
    StrCpy $Restart 1
    System::Call 'kernel32::CloseHandle(p r0)'
  ${EndIf}
!macroend

Function .onInit
  ${IfNot} ${RunningX64}
  ${OrIfNot} ${AtLeastWin10}
    MessageBox MB_ICONSTOP "${NAME} 需要 64 位的 Windows 10 或更新版本。" /SD IDOK
    Abort
  ${EndIf}
  SetRegView 64
  StrCpy $Hello "这会在这台电脑上安装 ${NAME}。$\r$\n$\r$\n长期开机的电脑和平时用的电脑都装这一个。第一次打开时会问这台电脑是主端还是连接端。$\r$\n$\r$\n点“下一步”继续。"
  ReadRegStr $Old HKLM "${OLDKEY}" "InstallLocation"
  ReadRegStr $0 HKLM "${KEY}" "InstallLocation"
  ${If} $0 != ""
    StrCpy $INSTDIR $0
  ${ElseIf} $Old != ""
    ; 装在旧版旁边：D:\软件\ZhuiFan → D:\软件\AY-Anime
    ${GetParent} "$Old" $1
    ${If} $1 != ""
      StrCpy $INSTDIR "$1\AY-Anime"
    ${EndIf}
  ${EndIf}
  ${If} $Old != ""
    StrCpy $Hello "这台电脑上装有${OLDNAME}，会直接升级成 ${NAME}。$\r$\n$\r$\n在追的番、设置、Telegram 登录和已下载的文件都会保留，不需要先卸载。$\r$\n$\r$\n点“下一步”继续。"
  ${EndIf}
  StrCpy $Restart 0
  !insertmacro Alive "Local\AYAnimeCore"
  !insertmacro Alive "Local\ZhuiFanAssistant"
FunctionEnd

Function un.onInit
  SetRegView 64
FunctionEnd

; 通过资源管理器启动，避免程序带着管理员权限运行。
Function Launch
  Exec '"$WINDIR\explorer.exe" "$INSTDIR\AY-Anime.exe"'
FunctionEnd

!macro Stop
  ; 请连接端的托盘图标自己收起来。
  FindWindow $0 "AYAnimeTray"
  ${If} $0 P<> 0
    SendMessage $0 ${WM_CLOSE} 0 0 /TIMEOUT=2000
  ${EndIf}
  ; 先请界面自己关，它会记住窗口大小。
  nsExec::Exec 'taskkill /IM AY-Anime.exe'
  Pop $0
  Sleep 500
  nsExec::Exec 'taskkill /F /IM AY-Anime.exe'
  Pop $0
  nsExec::Exec 'taskkill /F /IM ay-core.exe'
  Pop $0
  nsExec::Exec 'taskkill /F /IM ay-tray.exe'
  Pop $0
!macroend

!macro Unfire
  nsExec::Exec 'netsh advfirewall firewall delete rule name="AY-Anime"'
  Pop $0
!macroend

Section "${NAME}" SecMain
  SectionIn RO
  FindWindow $0 "AYAnimeTray"
  ${If} $0 P<> 0
    StrCpy $Tray 1
  ${EndIf}
  !insertmacro Stop
  ; 替换文件期间占住后台程序的互斥体，免得开机启动任务这时把它拉起来。
  System::Call 'kernel32::CreateMutexW(p 0, i 0, w "Local\AYAnimeCore") p .r1'
  StrCpy $Hold $1
  nsExec::Exec 'taskkill /F /IM ZhuiFan.exe'
  Pop $0
  Sleep 800
  SetOutPath "$INSTDIR"
  File "/oname=AY-Anime.exe" "${BIN}${S}AY-Anime.exe"
  File "/oname=ay-core.exe" "${BIN}${S}ay-core.exe"
  File "/oname=ay-tray.exe" "${BIN}${S}ay-tray.exe"
  File "/oname=licenses.txt" "${BIN}${S}licenses.txt"
  SetOutPath "$INSTDIR\fonts"
  File "/oname=AtlanYueySansSC-Regular.ttf" "${BIN}${S}fonts${S}AtlanYueySansSC-Regular.ttf"
  File "/oname=AtlanYueySansSC-SemiBold.ttf" "${BIN}${S}fonts${S}AtlanYueySansSC-SemiBold.ttf"
  File "/oname=AtlanYueySansRSC-SemiBold.ttf" "${BIN}${S}fonts${S}AtlanYueySansRSC-SemiBold.ttf"
  File "/oname=OFL.txt" "${BIN}${S}fonts${S}OFL.txt"
  SetOutPath "$INSTDIR"
  WriteUninstaller "$INSTDIR\uninstall.exe"
  CreateShortcut "$SMPROGRAMS\${NAME}.lnk" "$INSTDIR\AY-Anime.exe"
  ; 带参数启动后台程序用，经资源管理器打开时不会带管理员权限。
  CreateShortcut "$INSTDIR\ay-core.lnk" "$INSTDIR\ay-core.exe" "--tray"

  WriteRegStr HKLM "${KEY}" "DisplayName" "${NAME}"
  WriteRegStr HKLM "${KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${KEY}" "DisplayIcon" "$INSTDIR\AY-Anime.exe"
  WriteRegStr HKLM "${KEY}" "Publisher" "AtlanYuey"
  WriteRegStr HKLM "${KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKLM "${KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKLM "${KEY}" "NoModify" 1
  WriteRegDWORD HKLM "${KEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  IntFmt $0 "0x%08X" $0
  WriteRegDWORD HKLM "${KEY}" "EstimatedSize" "$0"

  ; ---- 从 1.x 转换 ----
  ${If} $Old != ""
  ${AndIf} ${FileExists} "$INSTDIR\ay-core.exe"
    DetailPrint "正在从${OLDNAME}转换"
    ReadRegStr $0 HKCU "${RUN}" "ZhuiFan"
    ${If} $0 != ""
      WriteRegStr HKCU "${RUN}" "AY-Anime" '"$INSTDIR\ay-core.exe" --tray'
      DeleteRegValue HKCU "${RUN}" "ZhuiFan"
    ${EndIf}
    ${If} ${FileExists} "$DESKTOP\${OLDNAME}.lnk"
      StrCpy $Desk 1
      Delete "$DESKTOP\${OLDNAME}.lnk"
    ${EndIf}
    Delete "$SMPROGRAMS\${OLDNAME}.lnk"
    nsExec::Exec 'netsh advfirewall firewall delete rule name="ZhuiFan"'
    Pop $0
    Delete "$Old\ZhuiFan.exe"
    Delete "$Old\uninstall.exe"
    Delete "$Old\fonts\AtlanYueySansRSC-SemiBold.ttf"
    Delete "$Old\fonts\OFL.txt"
    ; 只删空文件夹，里面有别的文件时会留着。
    RMDir "$Old\fonts"
    RMDir "$Old"
    DeleteRegKey HKLM "${OLDKEY}"
  ${EndIf}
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

Section "允许同一局域网里的设备互联" SecFire
  !insertmacro Unfire
  ; 只放行同一局域网的设备，不对外网开放。UDP 用来让两台电脑自动找到对方。
  nsExec::Exec 'netsh advfirewall firewall add rule name="AY-Anime" dir=in action=allow program="$INSTDIR\ay-core.exe" protocol=TCP remoteip=localsubnet profile=any enable=yes'
  Pop $0
  DetailPrint "防火墙规则：$0"
  nsExec::Exec 'netsh advfirewall firewall add rule name="AY-Anime" dir=in action=allow program="$INSTDIR\ay-core.exe" protocol=UDP remoteip=localsubnet profile=any enable=yes'
  Pop $0
  nsExec::Exec 'netsh advfirewall firewall add rule name="AY-Anime" dir=in action=allow program="$INSTDIR\AY-Anime.exe" protocol=UDP remoteip=localsubnet profile=any enable=yes'
  Pop $0
  nsExec::Exec 'netsh advfirewall firewall add rule name="AY-Anime" dir=in action=allow program="$INSTDIR\ay-tray.exe" protocol=UDP remoteip=localsubnet profile=any enable=yes'
  Pop $0
SectionEnd

Section "桌面快捷方式" SecDesk
  StrCpy $Desk 1
SectionEnd

Section "-收尾"
  ${If} $Desk == 1
    CreateShortcut "$DESKTOP\${NAME}.lnk" "$INSTDIR\AY-Anime.exe"
  ${EndIf}
  ; 让桌面和任务栏重新读图标，否则还显示旧版的。
  nsExec::Exec /TIMEOUT=15000 '"$INSTDIR\ay-core.exe" --icons'
  Pop $0
  System::Call 'kernel32::CloseHandle(p $Hold)'
  ; 安装前后台程序在运行的话，装好后马上接着运行，不用等下次开机。
  ${If} $Restart == 1
    Exec '"$WINDIR\explorer.exe" "$INSTDIR\ay-core.lnk"'
  ${EndIf}
  ${If} $Tray == 1
    Exec '"$WINDIR\explorer.exe" "$INSTDIR\ay-tray.exe"'
  ${EndIf}
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SecMain} "主程序。主端和连接端用的是同一个。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecFont} "字幕默认用的字体，来自 AY-Fonts。卸载本程序时会保留。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecFire} "让家里的电脑能互相找到并连接。只对同一局域网放行。"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecDesk} "在桌面放一个图标。"
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Section "Uninstall"
  nsExec::Exec 'schtasks /delete /f /tn AY-Anime'
  Pop $0
  !insertmacro Stop
  Sleep 800
  !insertmacro Unfire
  Delete "$INSTDIR\AY-Anime.exe"
  Delete "$INSTDIR\ay-core.exe"
  Delete "$INSTDIR\ay-tray.exe"
  Delete "$INSTDIR\ay-core.lnk"
  Delete "$INSTDIR\licenses.txt"
  Delete "$INSTDIR\uninstall.exe"
  Delete "$INSTDIR\fonts\AtlanYueySansSC-Regular.ttf"
  Delete "$INSTDIR\fonts\AtlanYueySansSC-SemiBold.ttf"
  Delete "$INSTDIR\fonts\AtlanYueySansRSC-SemiBold.ttf"
  Delete "$INSTDIR\fonts\OFL.txt"
  RMDir "$INSTDIR\fonts"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\${NAME}.lnk"
  Delete "$DESKTOP\${NAME}.lnk"
  DeleteRegValue HKCU "${RUN}" "AY-Anime"
  DeleteRegKey HKLM "${KEY}"
  MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "要同时删除追番记录和设置吗？$\r$\n$\r$\n已下载的视频和字幕不会被删除。" /SD IDNO IDNO keep
  RMDir /r "$APPDATA\AY-Anime"
  keep:
SectionEnd
