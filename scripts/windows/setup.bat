@echo off
setlocal
cd /d "%~dp0"
worklog.exe setup
if errorlevel 1 pause
