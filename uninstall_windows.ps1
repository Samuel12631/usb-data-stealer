<#
.SYNOPSIS
    Uninstalls USB Collector Windows Service
#>

if (-NOT ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole] "Administrator")) {
    Write-Error "This script requires Administrator privileges."
    exit 1
}

$ServiceName = "usb-collector"
$InstallDir = "$env:PROGRAMFILES\USB Collector"
$ConfigDir = "$env:PROGRAMDATA\usb-collector"

Write-Host "=== USB Collector Uninstallation ===" -ForegroundColor Green

# Stop and delete service
Write-Host "Stopping service..." -ForegroundColor Cyan
sc stop $ServiceName 2>$null
Start-Sleep 2
sc delete $ServiceName 2>$null

# Remove directories
Write-Host "Removing files..." -ForegroundColor Cyan
if (Test-Path $InstallDir) {
    Remove-Item $InstallDir -Recurse -Force
}
# Keep config and data by default
# Remove-Item $ConfigDir -Recurse -Force

Write-Host "`n=== Uninstall Complete ===" -ForegroundColor Green
Write-Host "Config and data preserved in: $ConfigDir"
Write-Host "To fully remove: Remove-Item $ConfigDir -Recurse -Force"