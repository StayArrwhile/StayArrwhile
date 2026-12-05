@echo off
rem Puts Radarr, Sonarr, Prowlarr, Seerr (etc.) back exactly as they were. Asks for administrator.
powershell.exe -NoProfile -Command "Start-Process powershell.exe -Verb RunAs -ArgumentList '-NoProfile -ExecutionPolicy Bypass -NoExit -File \"%~dp0arr-switch.ps1\" Resume'"
