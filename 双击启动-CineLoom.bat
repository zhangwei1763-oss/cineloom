@echo off
chcp 65001 >nul
setlocal
cd /d "%~dp0"

if exist "%~dp0CineLoom.exe" (
    set "CINELOOM_PORTABLE_DIR=%~dp0"
)

powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0scripts\windows-oneclick-start.ps1"
if errorlevel 1 (
    echo.
    echo [CineLoom] 启动未能完成，请查看上方提示信息。
    pause
)
endlocal
