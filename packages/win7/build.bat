@echo off
rem Build opencode-win7.exe. See build.ps1 for details and requirements.
rem Requires Go 1.20.x (with GOROOT set) and MinGW-w64 gcc/windres on PATH.
setlocal
cd /d "%~dp0"
if "%GOROOT%"=="" (
  for /f "delims=" %%i in ('where go.exe 2^>nul') do (
    set "GO_BIN=%%i"
    goto :havego
  )
  echo Go not found. Install Go 1.20.x and set GOROOT, or add it to PATH.
  exit /b 1
) else (
  set "GO_BIN=%GOROOT%\bin\go.exe"
)
:havego
set CGO_ENABLED=1
set GOOS=windows
set GOARCH=amd64
set GO111MODULE=on
if not exist dist mkdir dist
windres -i win7.rc -o win7.syso -O coff --target=pe-x86-64 || exit /b 1
"%GO_BIN%" build -trimpath -ldflags "-H=windowsgui -s -w" -o dist\opencode-win7.exe . || exit /b 1
echo Built dist\opencode-win7.exe
