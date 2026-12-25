# Builds the self-contained Windows 7 setup/uninstaller executable.
#
#   .\scripts\build-installer.ps1
#     -> ..\dist\opencode-win7-setup.exe
#
# The setup exe embeds a payload directory (staged from dist\opencode-win7.exe,
# README.zh.md and config.example.json) with go:embed, so it installs and
# uninstalls completely offline. Built with Go 1.20 so it runs on Windows 7.
param(
    [string]$GoExe = "",
    [string]$Windres = "windres",
    [string]$Version = "2.6.7-win7.1",
    [switch]$SkipPayloadCheck
)

$ErrorActionPreference = "Stop"
$pkg = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
$inst = Join-Path $pkg "installer"
if (-not $GoExe) {
    $GoExe = if ($env:GOROOT) { Join-Path $env:GOROOT "bin\go.exe" } else { "go" }
}
$env:GOROOT = Split-Path -Parent (Split-Path -Parent $GoExe)

$exe = Join-Path $pkg "dist\opencode-win7.exe"
if (-not (Test-Path $exe)) { throw "Missing $exe; run build.ps1 first." }

# Stage the payload that gets embedded into the setup exe.
$payload = Join-Path $inst "payload"
if (Test-Path $payload) { Remove-Item $payload -Recurse -Force }
New-Item -ItemType Directory -Force -Path $payload | Out-Null
Copy-Item $exe (Join-Path $payload "opencode-win7.exe")
Copy-Item (Join-Path $pkg "README.zh.md") (Join-Path $payload "README.md")
Copy-Item (Join-Path $pkg "config.example.json") (Join-Path $payload "config.example.json")
Copy-Item (Join-Path $pkg "icon.ico") (Join-Path $inst "icon.ico") -Force
Copy-Item (Join-Path $pkg "win7.manifest") (Join-Path $inst "win7.manifest") -Force

Push-Location $inst
try {
    & $Windres -I . -i win7.rc -O coff -o installer.syso
    if ($LASTEXITCODE -ne 0) { throw "windres failed for installer/win7.rc" }
    $out = Join-Path $pkg "dist\opencode-win7-setup.exe"
    if (Test-Path $out) { Remove-Item $out -Force }
    & $GoExe build -trimpath -ldflags "-H=windowsgui -s -w" -o $out .
    if ($LASTEXITCODE -ne 0) { throw "go build failed for installer" }
} finally {
    Pop-Location
}

if (-not (Test-Path $out)) { throw "Installer was not produced at $out" }
$len = (Get-Item $out).Length
$hash = (Get-FileHash -Path $out -Algorithm SHA256).Hash.ToLower()
Write-Host ("Built {0} ({1:N0} bytes)" -f $out, $len)
Write-Host ("SHA256 {0}" -f $hash)

# Sanity check: list imported DLLs with MinGW objdump when available.
$objdump = Join-Path (Split-Path -Parent $Windres) "objdump.exe"
if (Test-Path $objdump) {
    $imports = & $objdump -p $out | Select-String 'DLL Name:' | ForEach-Object { ($_.Line -replace '.*DLL Name:\s*', '').Trim() } | Sort-Object -Unique
    Write-Host ("Imports: {0}" -f ($imports -join ", "))
}
