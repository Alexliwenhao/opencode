# Builds opencode-win7.exe, the self-contained setup executable and assembles
# the Windows 7 release zip.
#
#   .\scripts\package.ps1
#     -> ..\dist\release\opencode-win7-2.6.7-win7.1-x64.zip
#        opencode-win7-2.6.7-win7.1-x64\
#          opencode-win7-setup.exe   (installer + uninstaller, embeds the payload)
#          opencode-win7.exe
#          README.md            (Chinese quick start)
#          config.example.json
#          SHA256SUMS.txt
#
# Pass -SkipBuild to package existing dist\opencode-win7.exe / -setup.exe.
param(
    [switch]$SkipBuild,
    [string]$GoExe = "",
    [string]$Gcc = "gcc",
    [string]$Windres = "windres",
    [string]$Version = "2.6.7-win7.1"
)

$ErrorActionPreference = "Stop"
$pkg = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
Set-Location $pkg

if (-not $SkipBuild) {
    & (Join-Path $pkg "build.ps1") -GoExe $GoExe -Gcc $Gcc -Windres $Windres -Version $Version
    if ($LASTEXITCODE -ne 0) { throw "build.ps1 failed" }
    & (Join-Path $pkg "scripts\build-installer.ps1") -GoExe $GoExe -Windres $Windres -Version $Version
    if ($LASTEXITCODE -ne 0) { throw "build-installer.ps1 failed" }
}

$exe = Join-Path $pkg "dist\opencode-win7.exe"
if (-not (Test-Path $exe)) { throw "Missing $exe; run build.ps1 first." }
$setup = Join-Path $pkg "dist\opencode-win7-setup.exe"
if (-not (Test-Path $setup)) { throw "Missing $setup; run scripts\build-installer.ps1 first." }

$name = "opencode-win7-$Version-x64"
$rel = Join-Path $pkg "dist\release"
$stage = Join-Path $rel $name
if (Test-Path $stage) { Remove-Item $stage -Recurse -Force }
New-Item -ItemType Directory -Force -Path $stage | Out-Null

Copy-Item $exe (Join-Path $stage "opencode-win7.exe")
Copy-Item $setup (Join-Path $stage "opencode-win7-setup.exe")
Copy-Item (Join-Path $pkg "README.zh.md") (Join-Path $stage "README.md")
Copy-Item (Join-Path $pkg "config.example.json") (Join-Path $stage "config.example.json")
# Keep the docs\screenshot-*.png layout that README.zh.md links to.
$stageDocs = Join-Path $stage "docs"
New-Item -ItemType Directory -Force -Path $stageDocs | Out-Null
Get-ChildItem (Join-Path $pkg "docs") -Filter "screenshot-*.png" | Copy-Item -Destination $stageDocs

$hash = (Get-FileHash -Path (Join-Path $stage "opencode-win7.exe") -Algorithm SHA256).Hash.ToLower()
$setupHash = (Get-FileHash -Path (Join-Path $stage "opencode-win7-setup.exe") -Algorithm SHA256).Hash.ToLower()
Set-Content -Path (Join-Path $stage "SHA256SUMS.txt") -Value @("$hash  opencode-win7.exe", "$setupHash  opencode-win7-setup.exe") -Encoding ASCII
# Also publish the standalone setup executable next to the zip.
Copy-Item $setup (Join-Path $rel "opencode-win7-setup-$Version-x64.exe") -Force

$zip = Join-Path $rel "$name.zip"
if (Test-Path $zip) { Remove-Item $zip -Force }
Compress-Archive -Path (Join-Path $stage "*") -DestinationPath $zip -CompressionLevel Optimal
$zipHash = (Get-FileHash -Path $zip -Algorithm SHA256).Hash.ToLower()

Write-Host ("Packaged {0} ({1:N0} bytes)" -f $zip, (Get-Item $zip).Length)
Write-Host ("SHA256 {0}" -f $zipHash)
Write-Host ("Contents of {0}\:" -f $name)
Get-ChildItem $stage | ForEach-Object { Write-Host ("  {0}  {1:N0} bytes" -f $_.Name, $_.Length) }
