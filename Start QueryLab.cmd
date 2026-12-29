@echo off
setlocal
cd /d "%~dp0"
if not exist querylab.exe (
    go build -o querylab.exe .
    if errorlevel 1 exit /b 1
)
if exist ".runtime\pgserver\pginstall\bin\pg_ctl.exe" (
    echo Starting a disposable database for http://127.0.0.1:8010
    querylab.exe local
) else (
    echo Open http://127.0.0.1:8000
    querylab.exe serve
)
if errorlevel 1 pause
