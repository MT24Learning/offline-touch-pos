@echo off
setlocal EnableExtensions
title Installation Touch POS

rem ---------------------------------------------------------------------
rem  Touch POS - installation or update on this PC.   MT24-O.5.5
rem
rem  - copies the program into %USERPROFILE%\Touch POS
rem  - never touches an existing Data folder (sales, menu, reports)
rem  - creates the desktop icon and the start-with-Windows icon
rem  - turns off Windows sleep on mains power
rem ---------------------------------------------------------------------

set "SRC=%~dp0"
set "DEST=%USERPROFILE%\Touch POS"

echo.
echo  =============================================================
echo    Touch POS - installation
echo  =============================================================
echo.

if not exist "%SRC%TouchPOS.exe" (
    echo  ARRET : TouchPOS.exe est introuvable a cote de ce fichier.
    goto :fail
)

rem --- 1. the till must be closed ----------------------------------------
tasklist /fi "imagename eq TouchPOS.exe" 2>nul | find /i "TouchPOS.exe" >nul
if not errorlevel 1 (
    echo  Touch POS est ouvert : touchez Quitter dans l'application,
    echo  puis appuyez sur une touche pour continuer.
    pause >nul
)

rem --- 2. copy the program (Data is never overwritten) ------------------
if exist "%DEST%\Data\menu.json" (
    echo  [i] Mise a jour : les ventes et le menu de ce PC sont conserves.
) else (
    echo  [i] Premiere installation.
)
if not exist "%DEST%" mkdir "%DEST%"
robocopy "%SRC%." "%DEST%" TouchPOS.exe touchpos.ico /NJH /NJS /NDL /NP /R:2 /W:2 >nul
if errorlevel 8 goto :copyfail
robocopy "%SRC%app" "%DEST%\app" /MIR /NJH /NJS /NDL /NP /R:2 /W:2 >nul
if errorlevel 8 goto :copyfail
robocopy "%SRC%Seed" "%DEST%\Seed" /MIR /NJH /NJS /NDL /NP /R:2 /W:2 >nul
if errorlevel 8 goto :copyfail
echo. > "%DEST%\fullscreen.on"
echo  [ok] Programme copie dans %DEST%

rem --- 3. icons: desktop and start with Windows --------------------------
powershell -NoProfile -ExecutionPolicy Bypass -Command ^
  "$w = New-Object -ComObject WScript.Shell;" ^
  "foreach ($dir in @([Environment]::GetFolderPath('Desktop'), [Environment]::GetFolderPath('Startup'))) {" ^
  "  $s = $w.CreateShortcut((Join-Path $dir 'Touch POS.lnk'));" ^
  "  $s.TargetPath = '%DEST%\TouchPOS.exe';" ^
  "  $s.WorkingDirectory = '%DEST%';" ^
  "  $s.IconLocation = '%DEST%\touchpos.ico,0';" ^
  "  $s.Description = 'Touch POS - caisse';" ^
  "  $s.Save() }"
if errorlevel 1 (
    echo  [!] Icones non creees.
) else (
    echo  [ok] Icone sur le bureau et demarrage automatique avec Windows
)

rem --- 4. no sleep on mains power ----------------------------------------
powercfg /change standby-timeout-ac 0 >nul 2>&1
powercfg /change hibernate-timeout-ac 0 >nul 2>&1
if errorlevel 1 (
    echo  [!] Mise en veille : a regler a la main sur Jamais.
) else (
    echo  [ok] Mise en veille desactivee sur secteur
)

echo.
echo  =============================================================
echo    Installation terminee.
echo    Ouvrez Touch POS avec l'icone du bureau.
echo    Premier essai : Reglages ^> Imprimer un ticket de test.
echo  =============================================================
echo.
pause
exit /b 0

:copyfail
echo  ARRET : la copie a echoue. Rien n'a ete modifie dans Data.
:fail
echo.
pause
exit /b 1
