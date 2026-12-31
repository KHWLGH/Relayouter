Unicode true
ManifestDPIAware true
RequestExecutionLevel user
SetCompressor /SOLID lzma
AllowSkipFiles off
Name "Relayouter"
OutFile "${OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\Relayouter"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\io.github.khwlgh.relayouter"
InstallDirRegKey HKCU "${UNINSTALL_KEY}" "InstallLocation"
VIProductVersion "${NUMERIC_VERSION}"
VIAddVersionKey "ProductName" "Relayouter"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "Relayouter Setup (${ARCH})"
VIAddVersionKey "LegalCopyright" "Copyright (c) 2026 KHWLGH and Relayouter contributors"

!include "MUI2.nsh"
!include "FileFunc.nsh"
!include "x64.nsh"
!define MUI_ICON "..\..\assets\relayouter.ico"
!define MUI_UNICON "..\..\assets\relayouter.ico"
!define MUI_FINISHPAGE_RUN "$INSTDIR\Relayouter.exe"
!define MUI_FINISHPAGE_SHOWREADME
!define MUI_FINISHPAGE_SHOWREADME_TEXT "$(Shortcut)"
!define MUI_FINISHPAGE_SHOWREADME_FUNCTION CreateDesktopShortcut
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "SimpChinese"
LangString Shortcut ${LANG_ENGLISH} "Create a desktop shortcut"
LangString Shortcut ${LANG_SIMPCHINESE} "创建桌面快捷方式"
LangString WrongArch ${LANG_ENGLISH} "Choose the Relayouter installer for your processor (x64 or ARM64)."
LangString WrongArch ${LANG_SIMPCHINESE} "请选择适合这台电脑的 Relayouter 安装包（x64 或 ARM64）。"
LangString Occupied ${LANG_ENGLISH} "Choose an empty folder or the existing Relayouter installation."
LangString Occupied ${LANG_SIMPCHINESE} "请选择空目录或现有的 Relayouter 安装目录。"
LangString Busy ${LANG_ENGLISH} "Quit Relayouter from the system tray and finish any pending update first."
LangString Busy ${LANG_SIMPCHINESE} "请先完成待处理的更新，再从托盘退出 Relayouter。"

Function .onInit
  !if "${ARCH}" == "arm64"
    ${IfNot} ${IsNativeARM64}
  !else
    ${IfNot} ${IsNativeAMD64}
  !endif
    MessageBox MB_OK|MB_ICONSTOP "$(WrongArch)" /SD IDOK
    Abort
  ${EndIf}
FunctionEnd

Function CreateDesktopShortcut
  CreateShortcut "$DESKTOP\Relayouter.lnk" "$INSTDIR\Relayouter.exe"
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "DesktopShortcut" 1
FunctionEnd

; Reinstall from a complete, local staging directory. Only swap files that
; belong to the app, leaving other entries in the chosen folder alone.
!macro ReplaceEntry name
  IfFileExists "$INSTDIR\${name}" 0 +3
    Rename "$INSTDIR\${name}" "$R0\old\${name}"
    IfErrors rollback
  Rename "$R0\new\${name}" "$INSTDIR\${name}"
  IfErrors rollback
!macroend

!macro RestoreEntry name
  IfFileExists "$R0\new\${name}" +2
    Rename "$INSTDIR\${name}" "$R0\new\${name}"
  IfFileExists "$R0\old\${name}" 0 +2
    Rename "$R0\old\${name}" "$INSTDIR\${name}"
!macroend

; Only replace an existing installation. A ZIP user can also have an
; executable named Relayouter.exe and a private data folder next to it.
Section
  ReadRegStr $0 HKCU "${UNINSTALL_KEY}" "InstallLocation"
  IfFileExists "$INSTDIR\portable.txt" occupied
  IfFileExists "$INSTDIR\data\*.*" occupied
  IfFileExists "$INSTDIR\.relayouter-previous\release.json" busy
  ${DirState} "$INSTDIR" $1
  StrCmp $1 1 0 install
  StrCmp $0 "$INSTDIR" 0 occupied
  IfFileExists "$INSTDIR\Uninstall.exe" 0 occupied
  Goto install
occupied:
  MessageBox MB_OK|MB_ICONSTOP "$(Occupied)" /SD IDOK
  Abort
busy:
  MessageBox MB_OK|MB_ICONSTOP "$(Busy)" /SD IDOK
  Abort
install:
  ClearErrors
  SetOutPath "$INSTDIR"
  IfErrors busy
  GetTempFileName $R0 "$INSTDIR"
  IfErrors busy
  Delete "$R0"
  CreateDirectory "$R0\old"
  SetOutPath "$R0\new"
  IfErrors busy
  File "${PAYLOAD}\Relayouter.exe"
  File "${PAYLOAD}\.mygo-files"
  File /r "${PAYLOAD}\Relayouter-Guide"
  WriteUninstaller "$R0\new\Uninstall.exe"
  SetOutPath "$INSTDIR"
  IfErrors busy
  ; Windows allows a running EXE to be renamed. Check for a lock first.
  IfFileExists "$INSTDIR\Relayouter.exe" 0 swap
    FileOpen $1 "$INSTDIR\Relayouter.exe" a
    IfErrors locked
    FileClose $1
swap:
  !insertmacro ReplaceEntry "Relayouter.exe"
  !insertmacro ReplaceEntry "Relayouter-Guide"
  !insertmacro ReplaceEntry ".mygo-files"
  !insertmacro ReplaceEntry "Uninstall.exe"
  RMDir /r "$R0"
  CreateShortcut "$SMPROGRAMS\Relayouter.lnk" "$INSTDIR\Relayouter.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "Relayouter"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "KHWLGH"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\Relayouter.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  Goto done
rollback:
  ClearErrors
  !insertmacro RestoreEntry "Uninstall.exe"
  !insertmacro RestoreEntry ".mygo-files"
  !insertmacro RestoreEntry "Relayouter-Guide"
  !insertmacro RestoreEntry "Relayouter.exe"
  IfErrors busy
locked:
  RMDir /r "$R0"
  Goto busy
done:
SectionEnd

Section "Uninstall"
  ReadRegStr $0 HKCU "${UNINSTALL_KEY}" "InstallLocation"
  StrCmp $0 "$INSTDIR" 0 refused
  IfFileExists "$INSTDIR\portable.txt" refused
  IfFileExists "$INSTDIR\.relayouter-previous\release.json" refused
  ClearErrors
  Delete "$INSTDIR\Relayouter.exe"
  IfErrors 0 removed
refused:
  MessageBox MB_OK|MB_ICONSTOP "$(Busy)" /SD IDOK
  Abort
removed:
  ReadRegDWORD $0 HKCU "${UNINSTALL_KEY}" "DesktopShortcut"
  ${If} $0 == 1
    Delete "$DESKTOP\Relayouter.lnk"
  ${EndIf}
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
  Delete "$SMPROGRAMS\Relayouter.lnk"
  ReadRegStr $0 HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "Relayouter"
  ${If} $0 == '"$INSTDIR\Relayouter.exe" --mygo-opened-at-login'
    DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "Relayouter"
    DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run" "Relayouter"
  ${EndIf}
  Delete "$INSTDIR\.mygo-files"
  RMDir /r "$INSTDIR\Relayouter-Guide"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd
