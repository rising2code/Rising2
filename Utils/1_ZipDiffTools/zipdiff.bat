@echo off
rem Usage: zipdiff.bat A.zip B.zip [-o outdir] [--only-new] [--list] [--7z]
rem Or drag two archives onto this file (first = A/old, second = B/new;
rem Explorer's order can vary, so check the A:/B: lines in the output).
setlocal
set "PY=py -3"
where py >nul 2>&1 || set "PY=python"
%PY% "%~dp0zipdiff.py" %*
set RC=%ERRORLEVEL%
echo %cmdcmdline% | "%SystemRoot%\System32\find.exe" /i "%~nx0" >nul && pause
exit /b %RC%
