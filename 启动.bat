@echo off
rem Fallback launcher. The normal entry is the launcher exe (no console, no
rem encoding issues). Keep this file ASCII-only: cmd reads .bat with the system
rem code page and mangles multi-byte text, especially after chcp.
cd /d "%~dp0"
docvault.exe ui --no-open
if errorlevel 1 pause