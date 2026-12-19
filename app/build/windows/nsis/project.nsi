Unicode true

####
## Please note: Template replacements don't work in this file. They are provided with default defines like
## mentioned underneath.
## If the keyword is not defined, "wails_tools.nsh" will populate them.
## If they are defined here, "wails_tools.nsh" will not touch them. This allows you to use this project.nsi manually
## from outside of Wails for debugging and development of the installer.
## 
## For development first make a wails nsis build to populate the "wails_tools.nsh":
## > wails build --target windows/amd64 --nsis
## Then you can call makensis on this file with specifying the path to your binary:
## For a AMD64 only installer:
## > makensis -DARG_WAILS_AMD64_BINARY=..\..\bin\app.exe
## For a ARM64 only installer:
## > makensis -DARG_WAILS_ARM64_BINARY=..\..\bin\app.exe
## For a installer with both architectures:
## > makensis -DARG_WAILS_AMD64_BINARY=..\..\bin\app-amd64.exe -DARG_WAILS_ARM64_BINARY=..\..\bin\app-arm64.exe
####
## The following information is taken from the wails_tools.nsh file, but they can be overwritten here.
####
## !define INFO_PROJECTNAME    "fireball" # Default "fireball"
## !define INFO_COMPANYNAME    "Fireball Outcome" # Default "Fireball Outcome"
## !define INFO_PRODUCTNAME    "Fireball Outcome" # Default "Fireball Outcome"
## !define INFO_PRODUCTVERSION "1.0.0"     # Default из build/config.yml, в CI из тега
## !define INFO_COPYRIGHT      "© 2026 Fireball Outcome" # Default "© 2026 Fireball Outcome"
###
## !define PRODUCT_EXECUTABLE  "Application.exe"      # Default "${INFO_PROJECTNAME}.exe"
## !define UNINST_KEY_NAME     "UninstKeyInRegistry"  # Default "${INFO_COMPANYNAME}${INFO_PRODUCTNAME}"
####
## !define REQUEST_EXECUTION_LEVEL "admin"            # Default "admin"  see also https://nsis.sourceforge.io/Docs/Chapter4.html
## !define WAILS_INSTALL_SCOPE     "user"             # Default "machine" - set to "user" for per-user install ($LOCALAPPDATA) without UAC prompt
####
## Include the wails tools
####
!include "wails_tools.nsh"

!if "${WAILS_INSTALL_SCOPE}" == "user"
    !define INSTALL_REG HKCU
!else
    !define INSTALL_REG HKLM
!endif

# CI передаёт полную версию, включая суффикс beta.
!ifndef INFO_DISPLAYVERSION
    !define INFO_DISPLAYVERSION "${INFO_PRODUCTVERSION}"
!endif

# The version information for this two must consist of 4 parts
VIProductVersion "${INFO_PRODUCTVERSION}.0"
VIFileVersion    "${INFO_PRODUCTVERSION}.0"

VIAddVersionKey "CompanyName"     "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "${INFO_PRODUCTNAME} Installer"
VIAddVersionKey "ProductVersion"  "${INFO_DISPLAYVERSION}"
VIAddVersionKey "FileVersion"     "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright"  "${INFO_COPYRIGHT}"
VIAddVersionKey "ProductName"     "${INFO_PRODUCTNAME}"

# Enable HiDPI support. https://nsis.sourceforge.io/Reference/ManifestDPIAware
ManifestDPIAware true

!include "MUI.nsh"

!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
# !define MUI_WELCOMEFINISHPAGE_BITMAP "resources\leftimage.bmp" #Include this to add a bitmap on the left side of the Welcome Page. Must be a size of 164x314
!define MUI_FINISHPAGE_NOAUTOCLOSE # Wait on the INSTFILES page so the user can take a look into the details of the installation steps
!define MUI_ABORTWARNING # This will warn the user if they exit from the installer.

!insertmacro MUI_PAGE_WELCOME # Welcome to the installer page.
# !insertmacro MUI_PAGE_LICENSE "resources\eula.txt" # Adds a EULA page to the installer
!insertmacro MUI_PAGE_DIRECTORY # In which folder install page.
!insertmacro MUI_PAGE_INSTFILES # Installing page.
!insertmacro MUI_PAGE_FINISH # Finished installation page.

!insertmacro MUI_UNPAGE_INSTFILES # Uninstalling page

!insertmacro MUI_LANGUAGE "English" # Set the Language of the installer

## The following two statements can be used to sign the installer and the uninstaller. The path to the binaries are provided in %1
#!uninstfinalize 'signtool --file "%1"'
#!finalize 'signtool --file "%1"'

Name "${INFO_PRODUCTNAME}"
OutFile "..\..\..\bin\${INFO_PROJECTNAME}-${ARCH}-installer.exe" # Name of the installer's file.
!if "${WAILS_INSTALL_SCOPE}" == "user"
    InstallDir "$LOCALAPPDATA\Programs\${INFO_PRODUCTNAME}"
!else
    InstallDir "$PROGRAMFILES64\${INFO_PRODUCTNAME}"
!endif
ShowInstDetails show # This will always show the installation details.

Var previousDir
Var stageDir

!macro checkNotRunning
    FindWindow $0 "" "${INFO_PRODUCTNAME}"
    ${If} $0 != 0
        MessageBox MB_ICONSTOP "Please close ${INFO_PRODUCTNAME} and try again." /SD IDOK
        SetErrorLevel 1
        Abort
    ${EndIf}
!macroend

Function .onInit
    !insertmacro wails.checkArchitecture
    SetRegView 64
    ReadRegStr $previousDir ${INSTALL_REG} "${UNINST_KEY}" "InstallLocation"
    ${If} $previousDir == ""
        # У предыдущего установщика есть только путь к uninstall.exe в кавычках.
        ReadRegStr $0 ${INSTALL_REG} "${UNINST_KEY}" "UninstallString"
        ${If} $0 != ""
            StrCpy $0 $0 -1 1
            ${GetParent} "$0" $previousDir
        ${EndIf}
    ${EndIf}
    ${If} $previousDir != ""
        StrCpy $INSTDIR $previousDir
    ${EndIf}
FunctionEnd

Section
    !insertmacro wails.setShellContext
    !insertmacro checkNotRunning

    ${If} $previousDir != ""
    ${AndIf} $previousDir != $INSTDIR
        MessageBox MB_ICONSTOP "Update ${INFO_PRODUCTNAME} in $previousDir or uninstall it before changing the folder." /SD IDOK
        SetErrorLevel 1
        Abort
    ${EndIf}
    ${If} $previousDir == ""
        ${If} ${FileExists} "$INSTDIR\${PRODUCT_EXECUTABLE}"
        ${OrIf} ${FileExists} "$INSTDIR\uninstall.exe"
            MessageBox MB_ICONSTOP "This folder contains conflicting files. Choose a separate folder for ${INFO_PRODUCTNAME}." /SD IDOK
            Abort
        ${EndIf}
    ${EndIf}

    !insertmacro wails.webview2runtime

    # Извлекаем оба файла полностью на том же томе. При ошибке извлечения
    # рабочая программа остаётся на месте.
    ClearErrors
    SetOutPath "$INSTDIR"
    GetTempFileName $stageDir "$INSTDIR"
    IfErrors installError
    Delete "$stageDir"
    SetOutPath "$stageDir"
    IfErrors installError
    SetOverwrite try
    !insertmacro wails.files
    IfErrors installError
    WriteUninstaller "$stageDir\uninstall.exe"
    IfErrors installError

    SetOutPath "$INSTDIR"
    # MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH. Без переноса между томами,
    # поэтому закрытый исполняемый файл заменяется только после успешной записи.
    # Перенос деинсталлятора первым сохраняет прежний EXE, если файл заблокирован.
    System::Call 'kernel32::MoveFileExW(w "$stageDir\uninstall.exe", w "$INSTDIR\uninstall.exe", i 9) i .r0'
    StrCmp $0 0 installError
    System::Call 'kernel32::MoveFileExW(w "$stageDir\${PRODUCT_EXECUTABLE}", w "$INSTDIR\${PRODUCT_EXECUTABLE}", i 9) i .r0'
    StrCmp $0 0 installError
    RMDir "$stageDir"

    CreateShortcut "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
    CreateShortCut "$DESKTOP\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"

    !insertmacro wails.associateFiles
    !insertmacro wails.associateCustomProtocols
    
    !insertmacro wails.registerUninstaller
    WriteRegStr ${INSTALL_REG} "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
    WriteRegStr ${INSTALL_REG} "${UNINST_KEY}" "DisplayVersion" "${INFO_DISPLAYVERSION}"
    Goto installDone

    installError:
        SetOutPath "$INSTDIR"
        ${If} $stageDir != ""
            Delete "$stageDir\${PRODUCT_EXECUTABLE}"
            Delete "$stageDir\uninstall.exe"
            RMDir "$stageDir"
        ${EndIf}
        MessageBox MB_ICONSTOP "Could not install ${PRODUCT_EXECUTABLE}. Close ${INFO_PRODUCTNAME} and try again." /SD IDOK
        SetErrorLevel 1
        Abort
    installDone:
SectionEnd

Section "uninstall" 
    !insertmacro wails.setShellContext
    !insertmacro checkNotRunning

    # Не удаляем одноимённые файлы при запуске копии uninstall.exe из чужой папки.
    SetRegView 64
    ReadRegStr $0 ${INSTALL_REG} "${UNINST_KEY}" "InstallLocation"
    ${If} $0 != $INSTDIR
        MessageBox MB_ICONSTOP "Run the uninstaller from the registered ${INFO_PRODUCTNAME} folder." /SD IDOK
        Abort
    ${EndIf}

    # Удаляем только файлы установки. Данные и настройки принадлежат пользователю.
    ClearErrors
    Delete "$INSTDIR\${PRODUCT_EXECUTABLE}"
    ${If} ${Errors}
        MessageBox MB_ICONSTOP "Could not remove ${PRODUCT_EXECUTABLE}. Close ${INFO_PRODUCTNAME} and try again." /SD IDOK
        Abort
    ${EndIf}

    Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"
    Delete "$DESKTOP\${INFO_PRODUCTNAME}.lnk"

    !insertmacro wails.unassociateFiles
    !insertmacro wails.unassociateCustomProtocols

    !insertmacro wails.deleteUninstaller
    RMDir "$INSTDIR"
SectionEnd
