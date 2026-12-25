# Builds opencode-win7.exe, the native Windows 7 (x64) desktop edition.
#
# Requirements:
#   - Go 1.20.x (the last Go release that supports Windows 7); Go 1.20.14 recommended
#   - MinGW-w64 gcc + windres (cgo is used for the GDI+ drawing shim)
#
# Usage:
#   .\build.ps1                 # builds dist\opencode-win7.exe
#   .\build.ps1 -Version 2.1.0  # optional label written to dist\VERSION.txt
#
# The script picks up Go from $env:GOROOT (or `go` on PATH) and gcc/windres from
# PATH. If your toolchain lives elsewhere, prepend it to PATH before running.
param(
    [string]$GoExe = "",
    [string]$Gcc = "gcc",
    [string]$Windres = "windres",
    [string]$OutDir = "",
    [string]$Version = "2.6.7-win7.1"
)

$ErrorActionPreference = "Stop"
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $here

function Find-Tool([string]$name, [string]$explicit) {
    if ($explicit -and (Test-Path $explicit)) { return (Resolve-Path $explicit).Path }
    if ($explicit -and $explicit -ne $name) { throw "Not found: $explicit" }
    $cmd = Get-Command $name -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
    throw "Required tool '$name' was not found. Add it to PATH or pass its full path."
}

if (-not $GoExe) {
    if ($env:GOROOT -and (Test-Path (Join-Path $env:GOROOT "bin\go.exe"))) {
        $GoExe = Join-Path $env:GOROOT "bin\go.exe"
    } else {
        $GoExe = Find-Tool "go" ""
    }
} elseif (-not (Test-Path $GoExe)) {
    throw "Go executable not found: $GoExe"
}

$gccPath = Find-Tool "gcc" $Gcc
$windresPath = Find-Tool "windres" $Windres

$env:GOROOT = Split-Path -Parent (Split-Path -Parent $GoExe)
$env:PATH = ((Split-Path -Parent $GoExe) + ";" + (Split-Path -Parent $gccPath) + ";" + $env:PATH)
$env:CGO_ENABLED = "1"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:GO111MODULE = "on"

$goVersion = & $GoExe version
if ($goVersion -notmatch 'go1\.(19|20|21)') {
    Write-Warning "Windows 7 support requires Go 1.20.x (1.21+ dropped Windows 7). Found: $goVersion"
}

if (-not $OutDir) { $OutDir = Join-Path $here "dist" }
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$outExe = Join-Path $OutDir "opencode-win7.exe"

# Compile the resources (icon, manifest, version info) into a COFF object that
# the Go linker picks up automatically from the package directory.
$syso = Join-Path $here "win7.syso"
& $windresPath -i "win7.rc" -o $syso -O coff --target=pe-x86-64
if ($LASTEXITCODE -ne 0) { throw "windres failed with exit code $LASTEXITCODE" }

Push-Location $here
try {
    & $GoExe build -trimpath -ldflags "-H=windowsgui -s -w" -o $outExe .
    if ($LASTEXITCODE -ne 0) { throw "go build failed with exit code $LASTEXITCODE" }
} finally {
    Pop-Location
}

if (-not (Test-Path $outExe)) { throw "Build produced no output at $outExe" }
Set-Content -Path (Join-Path $OutDir "VERSION.txt") -Value $Version -Encoding ASCII

$item = Get-Item $outExe
$hash = (Get-FileHash -Path $outExe -Algorithm SHA256).Hash.ToLower()
Write-Host ("Built {0} ({1:N0} bytes)" -f $item.FullName, $item.Length)
Write-Host ("SHA256 {0}" -f $hash)

# Sanity-check that only DLLs shipped with Windows 7 are imported.
$objdump = Join-Path (Split-Path -Parent $gccPath) "objdump.exe"
if (Test-Path $objdump) {
    $imports = & $objdump -p $outExe | Select-String -Pattern 'DLL Name:' | ForEach-Object { ($_.Line -replace '.*DLL Name:\s*', '').Trim() }
    Write-Host ("Imports: {0}" -f ($imports -join ", "))
    $allowed = @("KERNEL32.dll", "USER32.dll", "GDI32.dll", "GDIPLUS.dll", "msvcrt.dll")
    $extra = $imports | Where-Object { $_ -and ($allowed -notcontains $_) }
    if ($extra) { Write-Warning ("Unexpected DLL imports (check they exist on Windows 7): {0}" -f ($extra -join ", ")) }
}
