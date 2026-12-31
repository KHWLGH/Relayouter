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
!include "nsDialogs.nsh"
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
UninstPage custom un.AgentPage
!define MUI_UNCONFIRMPAGE_TEXT_TOP "$(RemoveProgram)"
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
LangString Busy ${LANG_ENGLISH} "Finish any pending update, then close the review window or quit Relayouter from the system tray."
LangString Busy ${LANG_SIMPCHINESE} "请先完成待处理的更新，再关闭检查窗口或从托盘退出 Relayouter。"
LangString AgentTitle ${LANG_ENGLISH} "Review Agent connections"
LangString AgentTitle ${LANG_SIMPCHINESE} "卸载前检查 Agent 接入"
LangString AgentSubtitle ${LANG_ENGLISH} "Continue to keep your current settings and user data."
LangString AgentSubtitle ${LANG_SIMPCHINESE} "直接继续可保留当前配置和用户数据。"
LangString AgentNote ${LANG_ENGLISH} "Agents still using the local gateway may stop working after uninstall. Preview and confirm each disconnection in Relayouter. Keep connections you still use with Magpie.$\r$\n$\r$\nIf Relayouter is already running, choose Agents > Disconnect. Restore manually configured clients in their own settings."
LangString AgentNote ${LANG_SIMPCHINESE} "卸载后，仍指向本机网关的 Agent 可能无法使用。可在 Relayouter 中逐个预览并确认断开，仍通过 Magpie 使用的接入可以保留。$\r$\n$\r$\n若已打开主窗口，请到「Agents」选择「断开接入」。手动填写的地址和密钥请在对应客户端中改回。"
LangString AgentReview ${LANG_ENGLISH} "Open Relayouter to review connections"
LangString AgentReview ${LANG_SIMPCHINESE} "打开 Relayouter 检查接入"
LangString AgentFailed ${LANG_ENGLISH} "Could not open Relayouter. Cancel uninstall to check your Agent settings first."
LangString AgentFailed ${LANG_SIMPCHINESE} "无法打开 Relayouter。可取消卸载，先检查 Agent 配置。"
LangString RemoveProgram ${LANG_ENGLISH} "Close the review window or quit Relayouter from the tray first.$\r$\n$\r$\nUninstall removes the program and keeps user data, shared Magpie data and current Agent settings."
LangString RemoveProgram ${LANG_SIMPCHINESE} "请先关闭检查窗口，或从托盘退出 Relayouter。$\r$\n$\r$\n卸载将移除程序，保留用户数据、共用的 Magpie 数据和当前 Agent 配置。"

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

; Check again at removal, since the review can outlive an update.
Function un.CheckInstallation
  ReadRegStr $0 HKCU "${UNINSTALL_KEY}" "InstallLocation"
  StrCmp $0 "$INSTDIR" 0 refused
  IfFileExists "$INSTDIR\portable.txt" refused
  IfFileExists "$INSTDIR\.relayouter-previous\release.json" refused
  ClearErrors
  Return
refused:
  SetErrors
FunctionEnd

Function un.AgentPage
  IfSilent done
  !insertmacro MUI_HEADER_TEXT "$(AgentTitle)" "$(AgentSubtitle)"
  nsDialogs::Create 1018
  Pop $0
  StrCmp $0 error 0 +2
    Abort
  ${NSD_CreateLabel} 0 0 100% 76u "$(AgentNote)"
  Pop $0
  ${NSD_CreateButton} 0 82u 100% 20u "$(AgentReview)"
  Pop $0
  ${NSD_OnClick} $0 un.OpenAgentReview
  nsDialogs::Show
done:
FunctionEnd

Function un.OpenAgentReview
  Pop $0
  IfSilent done
  Call un.CheckInstallation
  IfErrors failed
  Exec '"$INSTDIR\Relayouter.exe" --review-uninstall'
  IfErrors 0 done
failed:
  MessageBox MB_OK|MB_ICONSTOP "$(AgentFailed)" /SD IDOK
done:
FunctionEnd

Section "Uninstall"
  Call un.CheckInstallation
  IfErrors refused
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
