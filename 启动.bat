@echo off
cd /d "%~dp0"
docvault.exe ui
if errorlevel 1 pause
