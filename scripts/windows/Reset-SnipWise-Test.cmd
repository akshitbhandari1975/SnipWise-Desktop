@echo off
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0Start-SnipWise-Test.ps1" -ResetConfig
if errorlevel 1 pause
