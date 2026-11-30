@echo off
rem ASCII only on purpose: cmd.exe parses .bat in the OEM code page,
rem so Chinese text here turns into mojibake. All UI lives in install.ps1.
setlocal
cd /d "%~dp0"
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0install.ps1" %*
if errorlevel 1 pause
endlocal
