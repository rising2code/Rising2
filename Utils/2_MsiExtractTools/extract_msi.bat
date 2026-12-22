@echo off
rem Drag one or more .msi files onto this file.
rem Each one is extracted to "<msi name>_extracted" next to the msi
rem (files\ with placeholder folders + registry.reg). An old output folder is replaced.
setlocal
if "%~1"=="" (
    echo Drag an .msi file onto extract_msi.bat
    pause
    exit /b 1
)

set "PY=python"
where python >nul 2>&1 || set "PY=py -3"
set "FAILED=0"

:next
if "%~1"=="" goto done
echo.
echo ==== %~nx1
%PY% -I -u "%~dp0extract_msi.py" "%~f1" --force
if errorlevel 1 (
    set "FAILED=1"
    echo ---- %~nx1 finished WITH PROBLEMS, see the messages above.
) else (
    echo ---- %~nx1 OK
)
shift
goto next

:done
echo.
echo ==================================================
if "%FAILED%"=="0" (
    echo   ALL EXTRACTING DONE.
) else (
    echo   EXTRACTING DONE, but some files had problems.
)
echo ==================================================
echo.
echo Press any key to close this window . . .
pause >nul
