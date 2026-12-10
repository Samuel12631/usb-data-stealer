<#
.SYNOPSIS
    Installs USB Collector as a hidden Windows Service
.DESCRIPTION
    Installs the service to run as SYSTEM, completely hidden, auto-start on boot.
    Requires Administrator privileges.
#>

# Require admin
if (-NOT ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole] "Administrator")) {
    Write-Error "This script requires Administrator privileges. Re-run PowerShell as Administrator."
    exit 1
}

$ServiceName = "usb-collector"
$DisplayName = "USB Collector Service"
$Description = "Background USB file collector with incremental sync"

# Paths
$InstallDir = "$env:PROGRAMFILES\USB Collector"
$BinaryPath = "$InstallDir\usb-collector.exe"
$ConfigDir = "$env:PROGRAMDATA\usb-collector"
$ConfigPath = "$ConfigDir\config.yaml"
$DataDir = "$ConfigDir\data"
$LogDir = "$ConfigDir\logs"

Write-Host "=== USB Collector Installation ===" -ForegroundColor Green

# Create directories
Write-Host "Creating directories..." -ForegroundColor Cyan
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
New-Item -ItemType Directory -Force -Path $ConfigDir | Out-Null
New-Item -ItemType Directory -Force -Path $DataDir | Out-Null
New-Item -ItemType Directory -Force -Path $LogDir | Out-Null

# Copy binary (assumes it's in current directory)
$SourceBinary = ".\dist\usb-collector-windows-amd64.exe"
if (-not (Test-Path $SourceBinary)) {
    Write-Error "Binary not found at $SourceBinary. Run 'go run build.go' first."
    exit 1
}

Write-Host "Copying binary..." -ForegroundColor Cyan
Copy-Item $SourceBinary $BinaryPath -Force

# Create config
Write-Host "Creating configuration..." -ForegroundColor Cyan
$ConfigContent = @"
# USB Collector Configuration
destination_root: "$DataDir"
database_path: "$DataDir\collector.db"
log_level: "warn"
log_file: "$LogDir\usb-collector.log"

copy:
  max_concurrent: 4
  buffer_size: 1048576
  verify_hash: true
  max_file_size: 0
  skip_extensions: []
  skip_hidden: true
  skip_system: true

detection:
  poll_interval: 2
  rescan_cooldown: 5
  ignore_system_drives: true

service:
  name: "$ServiceName"
  display_name: "$DisplayName"
  description: "$Description"
  auto_start: true
"@

$ConfigContent | Out-File -FilePath $ConfigPath -Encoding utf8

# Install service
Write-Host "Installing Windows Service..." -ForegroundColor Cyan
$Cmd = "sc create $ServiceName binPath= `"$BinaryPath`" DisplayName= `"$DisplayName`" start= auto type= own obj= `"NT AUTHORITY\SYSTEM`""
Invoke-Expression $Cmd

# Set failure recovery
sc failure $ServiceName reset= 86400 actions= restart/5000/restart/10000/restart/60000
sc description $ServiceName "$Description"

# Set permissions on data folder (SYSTEM + Administrators)
$Acl = Get-Acl $DataDir
$Rule = New-Object System.Security.AccessControl.FileSystemAccessRule("SYSTEM","FullControl","ContainerInherit,ObjectInherit","None","Allow")
$Acl.AddAccessRule($Rule)
Set-Acl $DataDir $Acl

# Start service
Write-Host "Starting service..." -ForegroundColor Cyan
sc start $ServiceName

# Verify
Start-Sleep 2
$Status = sc query $ServiceName
Write-Host "Service status:" -ForegroundColor Cyan
Write-Host $Status

Write-Host "`n=== Installation Complete ===" -ForegroundColor Green
Write-Host "Service runs as SYSTEM, completely hidden, auto-starts on boot."
Write-Host "Data stored in: $DataDir"
Write-Host "Logs in: $LogDir"
Write-Host "Config: $ConfigPath"
Write-Host ""
Write-Host "Commands:"
Write-Host "  Start:   sc start $ServiceName"
Write-Host "  Stop:    sc stop $ServiceName"
Write-Host "  Status:  sc query $ServiceName"
Write-Host "  Uninstall: .\uninstall_windows.ps1"