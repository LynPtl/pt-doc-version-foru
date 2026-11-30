@echo off
chcp 65001 >nul
cd /d "%~dp0"
echo.
echo   文档存档 · 安装
echo   ─────────────────────────
echo.
set "WS=%USERPROFILE%\Documents\我的文档"
set /p INPUT=文档放在哪个文件夹？（直接回车用默认）: 
if not "%INPUT%"=="" set "WS=%INPUT%"

echo.
"%~dp0docvault.exe" install --workspace "%WS%"
echo.
echo   ─────────────────────────
echo   接下来：打开（或重启）助手，说「帮我配置文档存档」。
echo.
pause
