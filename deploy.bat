@echo off
rem Build once and sync the runtime copy next to the user's documents.
rem ASCII only: cmd.exe parses .bat in the OEM code page, so Chinese file
rem names are copied by wildcard instead of being written literally here.
setlocal
cd /d "%~dp0"

go build -o docvault.exe ./cmd/docvault
if errorlevel 1 (
    echo Build failed.
    exit /b 1
)

rem A running docvault.exe cannot be overwritten on Windows.
taskkill /f /im docvault.exe >nul 2>&1

set "TOOLS=%USERPROFILE%\Documents\docvault-tools"
if not exist "%TOOLS%" mkdir "%TOOLS%"

copy /y docvault.exe "%TOOLS%" >nul
if errorlevel 1 (
    echo Copy failed - docvault.exe is still running. Close the agent, then retry.
    exit /b 1
)
copy /y "%~dp0*.bat" "%TOOLS%" >nul
copy /y "%~dp0*.ps1" "%TOOLS%" >nul
if exist "%TOOLS%\deploy.bat" del /q "%TOOLS%\deploy.bat"

echo Updated: %TOOLS%
echo Now run /mcp reload in your agent (or restart it).
endlocal
