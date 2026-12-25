<#
.SYNOPSIS
  Starts a Windows 7 SP1 x64 virtual machine in Docker (dockur/windows) with VNC
  exposed, for acceptance-testing opencode-win7.exe on real Windows 7.

.DESCRIPTION
  The VM boots from a local Windows 7 SP1 x64 ISO mounted read-only at /custom.iso.
  VNC is published on -VncPort (default 5900) and noVNC on -WebPort (default 8006,
  http://localhost:8006). The -Shared folder is mounted as \\host.lan\Shared and
  drive Z: inside the guest.

  Hosts without /dev/kvm (Docker Desktop / WSL2) run QEMU in software emulation
  (TCG) when -Kvm is not passed: slow, but functional.

.EXAMPLE
  .\run-win7-vm.ps1 -Iso D:\iso\win7-pro-x64.iso -Shared .\dist
#>
param(
    [Parameter(Mandatory = $true)][string]$Iso,
    [string]$Shared = (Join-Path $PSScriptRoot "..\dist"),
    [string]$Storage = (Join-Path $env:TEMP "opencode-win7-vm\storage"),
    [string]$Name = "opencode-win7",
    [string]$Image = "dockurr/windows:latest",
    [int]$VncPort = 5900,
    [int]$WebPort = 8006,
    [string]$Memory = "3G",
    [int]$Cpus = 2,
    [string]$DiskSize = "24G",
    [int]$Width = 1280,
    [int]$Height = 800,
    [string]$Vga = "std",
    [switch]$Kvm,
    [switch]$Recreate
)

$ErrorActionPreference = "Stop"

if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
    throw "docker was not found on PATH. Start Docker Desktop (or another Docker engine) first."
}
if (-not (Test-Path -LiteralPath $Iso -PathType Leaf)) {
    throw "Windows 7 ISO not found: $Iso"
}
$Iso = (Resolve-Path -LiteralPath $Iso).Path
if (-not (Test-Path -LiteralPath $Shared)) {
    New-Item -ItemType Directory -Force -Path $Shared | Out-Null
}
$Shared = (Resolve-Path -LiteralPath $Shared).Path
New-Item -ItemType Directory -Force -Path $Storage | Out-Null
$Storage = (Resolve-Path -LiteralPath $Storage).Path

$existing = (& docker ps -a --filter "name=^/$Name$" --format "{{.Names}}" 2>$null | Out-String).Trim()
if ($existing -and $Recreate) {
    Write-Host "Removing existing container $Name ..."
    & docker rm -f $Name | Out-Null
    $existing = ""
}
if ($existing) {
    Write-Host "Container $Name already exists; starting it (use -Recreate to boot from the ISO again)."
    & docker start $Name | Out-Null
} else {
    $kvm = if ($Kvm) { "Y" } else { "N" }
    $debug = if ($Kvm) { "N" } else { "Y" }
    Write-Host "Creating $Name from $Image (KVM=$kvm, VGA=$Vga, ${Width}x${Height}) ..."
    $args = @(
        "run", "-d", "--name", $Name, "--stop-timeout", "300",
        "-e", "KVM=$kvm", "-e", "DEBUG=$debug",
        "-e", "VERSION=7", "-e", "RAM_SIZE=$Memory", "-e", "CPU_CORES=$Cpus",
        "-e", "DISK_SIZE=$DiskSize", "-e", "DISPLAY=web",
        "-e", "VNC_PORT=$VncPort", "-e", "WIDTH=$Width", "-e", "HEIGHT=$Height",
        "-e", "VGA=$Vga",
        "-p", "${VncPort}:$VncPort", "-p", "${WebPort}:8006",
        "-v", "${Iso}:/custom.iso:ro",
        "-v", "${Storage}:/storage",
        "-v", "${Shared}:/shared"
    )
    if ($Kvm) { $args += @("--device", "/dev/kvm") }
    $args += $Image
    & docker @args
    if ($LASTEXITCODE -ne 0) { throw "docker run failed with exit code $LASTEXITCODE" }
}

Write-Host ""
Write-Host "Windows 7 VM '$Name' is starting."
Write-Host "  VNC    : vnc://localhost:$VncPort  (any VNC client, no password)"
Write-Host "  noVNC  : http://localhost:$WebPort"
Write-Host "  Shared : \\host.lan\Shared (drive Z: inside Windows)  <- $Shared"
Write-Host "  Logs   : docker logs -f $Name"
Write-Host ""
Write-Host "The first boot installs Windows unattended; without KVM this can take a long time."
Write-Host "Once the desktop appears: open Z:\opencode-win7.exe and configure the model in 设置 (Ctrl+,)."
