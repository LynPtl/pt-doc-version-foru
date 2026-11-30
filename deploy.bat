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

set "TOOLS=%USERPROFILE%\Documents\docvault-tools"
if not exist "%TOOLS%" mkdir "%TOOLS%"

copy /y "%~dp0*.bat" "%TOOLS%" >nul
copy /y "%~dp0*.ps1" "%TOOLS%" >nul
if exist "%TOOLS%\deploy.bat" del /q "%TOOLS%\deploy.bat"

echo Updated: %TOOLS%
echo After this, run /mcp reload in your agent (or restart it).
endlocal
