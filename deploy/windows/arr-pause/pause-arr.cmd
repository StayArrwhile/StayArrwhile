@echo off
rem Stops Radarr, Sonarr, Prowlarr, Seerr (etc.) until resume-arr.cmd. Asks for administrator.
powershell.exe -NoProfile -Command "Start-Process powershell.exe -Verb RunAs -ArgumentList '-NoProfile -ExecutionPolicy Bypass -NoExit -File \"%~dp0arr-switch.ps1\" Pause'"
