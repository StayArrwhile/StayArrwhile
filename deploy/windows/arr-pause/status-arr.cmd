@echo off
rem Shows which old *arr apps are on this PC and whether they're running.
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0arr-switch.ps1" Status
pause
