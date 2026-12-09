@echo off

rem Build once and sync the runtime copy next to the user's documents.
rem NOTE: this file is GBK on purpose - it mentions the Chinese launcher name,
rem and cmd reads .bat with the system code page.

setlocal
cd /d "%~dp0"

go build -trimpath -o docvault.exe ./cmd/docvault
if errorlevel 1 (
    echo Build failed.
    exit /b 1
)
go build -trimpath -ldflags "-s -w -H windowsgui" -o "启动.exe" ./cmd/docvault-launch
if errorlevel 1 (
    echo Launcher build failed.
    exit /b 1
)

rem A running instance cannot be overwritten on Windows.
taskkill /f /im docvault.exe >nul 2>&1
taskkill /f /im 启动.exe >nul 2>&1

set "TOOLS=%USERPROFILE%\Documents\docvault-tools"
if not exist "%TOOLS%" mkdir "%TOOLS%"

copy /y docvault.exe "%TOOLS%" >nul
if errorlevel 1 (
    echo Copy failed - docvault.exe is still running. Close the page, then retry.
    exit /b 1
)
copy /y "启动.exe" "%TOOLS%" >nul
copy /y "启动.bat" "%TOOLS%" >nul
if exist "%TOOLS%\deploy.bat" del /q "%TOOLS%\deploy.bat"

echo Updated: %TOOLS%
echo Double-click the launcher exe there.

endlocal