@echo off
rem Adds popular albums to StayArrwhile: by default the top 50 albums of all time on
rem ListenBrainz. Shows the list first and asks before changing anything.
rem Extra options go to the script, for example:
rem   add-popular-music.cmd -Range year -Count 25
rem   add-popular-music.cmd -Source Series -Count 100
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0add-popular-music.ps1" %*
echo.
pause
