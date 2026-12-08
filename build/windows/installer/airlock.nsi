Unicode true
RequestExecutionLevel admin
ManifestDPIAware true

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "x64.nsh"

!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Airlock"

Name "Airlock"
Caption "Airlock ${VERSION} 安装向导"
OutFile "${SETUP_OUTPUT}"
InstallDir ""
SetCompressor /SOLID lzma

VIProductVersion "${VERSION}.0"
VIAddVersionKey /LANG=2052 "ProductName" "Airlock"
VIAddVersionKey /LANG=2052 "ProductVersion" "${VERSION}"
VIAddVersionKey /LANG=2052 "CompanyName" "Tangvyn"
VIAddVersionKey /LANG=2052 "FileDescription" "Airlock 安装程序"
VIAddVersionKey /LANG=2052 "FileVersion" "${VERSION}.0"
VIAddVersionKey /LANG=2052 "LegalCopyright" "Copyright © 2026 Tangvyn"

!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
!define MUI_ABORTWARNING
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "SimpChinese"

Var PreviousInstallDir

Function .onInit
    ${IfNot} ${IsNativeAMD64}
        MessageBox MB_OK|MB_ICONSTOP "此版本需要 Windows x64。" /SD IDOK
        SetErrorLevel 2
        Abort
    ${EndIf}

    SetRegView 64
    SetShellVarContext all
    ReadRegStr $PreviousInstallDir HKLM "${UNINSTALL_KEY}" "InstallLocation"
    ${If} $INSTDIR == ""
        ${If} $PreviousInstallDir != ""
            StrCpy $INSTDIR $PreviousInstallDir
        ${Else}
            StrCpy $INSTDIR "$PROGRAMFILES64\Airlock"
        ${EndIf}
    ${EndIf}
FunctionEnd

Function un.onInit
    SetRegView 64
    SetShellVarContext all
FunctionEnd

!macro CheckInUse filename
    ${If} ${FileExists} "$INSTDIR\${filename}"
        StrCpy $0 "$INSTDIR\${filename}"
        System::Call 'kernel32::CreateFileW(w r0, i 0x40000000, i 0, p 0, i 3, i 0x80, p 0) p .r1'
        ${If} $1 = -1
            MessageBox MB_OK|MB_ICONSTOP "${filename} 正在使用或无法写入。请先通过托盘安全退出 Airlock，再重试。" /SD IDOK
            SetErrorLevel 2
            Abort
        ${EndIf}
        System::Call 'kernel32::CloseHandle(p r1)'
    ${EndIf}
!macroend

!macro CheckRuntimeFiles
    !insertmacro CheckInUse "Airlock.exe"
    !insertmacro CheckInUse "mihomo.exe"
    !insertmacro CheckInUse "WinDivert.dll"
    !insertmacro CheckInUse "WinDivert64.sys"
!macroend

Section "Airlock"
    ${If} $PreviousInstallDir != ""
    ${AndIf} $INSTDIR != $PreviousInstallDir
    ${AndIf} ${FileExists} "$PreviousInstallDir\Uninstall.exe"
        MessageBox MB_OK|MB_ICONSTOP "Airlock 已安装在 $PreviousInstallDir。更换目录前请先卸载旧版本。" /SD IDOK
        SetErrorLevel 2
        Abort
    ${EndIf}
    !insertmacro CheckRuntimeFiles
    !insertmacro CheckInUse "Uninstall.exe"

    ClearErrors
    SetOutPath "$INSTDIR"
    File "/oname=Airlock.exe" "${APP_BINARY}"
    File "${RUNTIME_DIR}\mihomo.exe"
    File "${RUNTIME_DIR}\WinDivert.dll"
    File "${RUNTIME_DIR}\WinDivert64.sys"

    SetOutPath "$INSTDIR\licenses"
    File "/oname=Airlock-LICENSE.txt" "..\..\..\LICENSE"
    File "licenses\mihomo-LICENSE.txt"
    File "licenses\WinDivert-LICENSE.txt"
    File "licenses\THIRD-PARTY-NOTICES.txt"
    IfErrors install_error

    SetOutPath "$INSTDIR"
    ClearErrors
    WriteUninstaller "$INSTDIR\Uninstall.exe"
    IfErrors install_error
    CreateShortCut "$DESKTOP\Airlock.lnk" "$INSTDIR\Airlock.exe"
    IfErrors install_error
    CreateShortCut "$SMPROGRAMS\Airlock.lnk" "$INSTDIR\Airlock.exe"
    IfErrors install_error

    WriteRegStr HKLM "${UNINSTALL_KEY}" "DisplayName" "Airlock"
    WriteRegStr HKLM "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
    WriteRegStr HKLM "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\Airlock.exe,0"
    WriteRegStr HKLM "${UNINSTALL_KEY}" "Publisher" "Tangvyn"
    WriteRegStr HKLM "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
    WriteRegStr HKLM "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
    WriteRegDWORD HKLM "${UNINSTALL_KEY}" "NoModify" 1
    WriteRegDWORD HKLM "${UNINSTALL_KEY}" "NoRepair" 1
    IfErrors install_error
    Goto install_done

    install_error:
        MessageBox MB_OK|MB_ICONSTOP "无法完成安装。请检查安装目录和桌面快捷方式的写入权限后重试。" /SD IDOK
        SetErrorLevel 2
        Abort
    install_done:
SectionEnd

Section "Uninstall"
    !insertmacro CheckRuntimeFiles

    Delete "$INSTDIR\Airlock.exe"
    Delete "$INSTDIR\mihomo.exe"
    Delete "$INSTDIR\WinDivert.dll"
    Delete "$INSTDIR\WinDivert64.sys"
    Delete "$INSTDIR\licenses\Airlock-LICENSE.txt"
    Delete "$INSTDIR\licenses\mihomo-LICENSE.txt"
    Delete "$INSTDIR\licenses\WinDivert-LICENSE.txt"
    Delete "$INSTDIR\licenses\THIRD-PARTY-NOTICES.txt"
    RMDir "$INSTDIR\licenses"

    ReadRegStr $0 HKLM "${UNINSTALL_KEY}" "InstallLocation"
    ${If} $0 == $INSTDIR
        Delete "$DESKTOP\Airlock.lnk"
        Delete "$SMPROGRAMS\Airlock.lnk"
        DeleteRegKey HKLM "${UNINSTALL_KEY}"
    ${EndIf}

    Delete "$INSTDIR\Uninstall.exe"
    SetOutPath "$TEMP"
    RMDir "$INSTDIR"
SectionEnd
