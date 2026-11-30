@echo off
rem Optional: install LibreOffice for high-fidelity preview (PDF).
rem ASCII only: cmd.exe parses .bat in the OEM code page.
setlocal
cd /d "%~dp0"
"%~dp0docvault.exe" office --install
echo.
pause
endlocal
