@echo off
rem ASCII only on purpose: cmd.exe parses .bat in the OEM code page,
rem so Chinese text here turns into mojibake. All UI lives in install.ps1.
setlocal
cd /d "%~dp0"
echo.
echo   文档存档 · 安装
echo   ─────────────────────────
echo.
set "WS=%USERPROFILE%\Documents\我的文档"
set /p INPUT=文档放在哪个文件夹？（直接回车用默认）: 
if not "%INPUT%"=="" set "WS=%INPUT%"
