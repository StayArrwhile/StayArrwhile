@echo off
rem Double-click to install or upgrade StayArrwhile. Extra options go to install.ps1,
rem for example:  install.cmd -Reconfigure
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0install.ps1" %*
echo.
pause
