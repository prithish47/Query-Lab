@echo off
cd /d "%~dp0"
echo Open http://127.0.0.1:8000 after startup. Press Ctrl+C to stop.
if exist ".venv\Scripts\python.exe" (
    ".venv\Scripts\python.exe" app.py
) else (
    set "PYTHONPATH=%~dp0.deps"
    python app.py
)
if errorlevel 1 pause
