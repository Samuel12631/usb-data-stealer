# USB Collector

**Stealth background USB file collector** - runs invisibly as a system service, automatically copies files from any USB drive on insertion, incremental sync with SQLite database tracking.

## Features

- 🕵️ **Completely hidden** - no UI, no console, no notifications
- 🔄 **Auto-start on boot** - installs as system service (Windows/Linux/macOS)
- 📦 **Incremental copy** - only new/changed files copied (hash + mtime + size)
- 🗄️ **SQLite database** - tracks every file, device, copy status
- 📁 **Per-device folders** - each USB gets its own named folder
- ⚡ **Concurrent copying** - multi-threaded for speed
- 🔒 **Integrity verification** - SHA256 hash verification
- 🛡️ **Security hardened** - runs as SYSTEM/root, no desktop access

## Architecture

```
┌─────────────────┐     ┌──────────────────┐     ┌─────────────────┐
│   USB Inserted  │────▶│  Background Svc  │────▶│  Destination    │
│   (any port)    │     │  (polling 2s)    │     │  ~/usb-data/    │
└─────────────────┘     └──────────────────┘     └─────────────────┘
                               │
                               ▼
                        ┌──────────────────┐
                        │   SQLite DB      │
                        │  (devices, files)│
                        └──────────────────┘
```

## Quick Start

### Build

```bash
# Requires Go 1.21+
go run build.go
# Binaries in ./dist/
```

### Windows (Admin PowerShell)

```powershell
# Install
.\install_windows.ps1

# Verify
sc query usb-collector

# Uninstall
.\uninstall_windows.ps1
```

### Linux (sudo)

```bash
# Install
sudo ./install_linux.sh

# Verify
systemctl status usb-collector
journalctl -u usb-collector -f

# Uninstall
sudo ./uninstall_linux.sh
```

### macOS (sudo)

```bash
# Install
sudo ./install_macos.sh

# Verify
launchctl list | grep usb-collector

# Uninstall
sudo ./uninstall_macos.sh
```

## Manual Usage (without service)

```bash
# Run once and exit (for testing)
./usb-collector -run-once

# Run in foreground
./usb-collector

# Custom config
./usb-collector -config /path/to/config.yaml
```

## Configuration

Default config locations:
- **Windows**: `%PROGRAMDATA%\usb-collector\config.yaml`
- **Linux**: `/etc/usb-collector/config.yaml`
- **macOS**: `/etc/usb-collector/config.yaml`

Key settings:

```yaml
destination_root: ""        # Where USB folders created (auto-default)
database_path: ""           # SQLite DB path (auto-default)
log_level: "warn"           # debug, info, warn, error
log_file: ""                # Log file (empty = syslog/journald only)

copy:
  max_concurrent: 4         # Parallel copies
  buffer_size: 1048576      # 1MB copy buffer
  verify_hash: true         # SHA256 verify after copy
  skip_hidden: true         # Skip .files
  skip_system: true         # Skip System Volume Information, $RECYCLE.BIN, etc.

detection:
  poll_interval: 2          # Check for USB every N seconds
  rescan_cooldown: 5        # Min seconds between same device scans
  ignore_system_drives: true
```

## Data Structure

```
destination_root/
├── collector.db            # SQLite database
└── USB_LABEL_DEVICEID/     # Per-device folder
    ├── file1.txt
    ├── photos/
    │   └── img.jpg
    └── documents/
        └── report.pdf
```

## Database Schema

```sql
-- Devices table
CREATE TABLE devices (
    device_id     TEXT PRIMARY KEY,
    mount_point   TEXT,
    label         TEXT,
    serial_number TEXT,
    fs_type       TEXT,
    size          INTEGER,
    first_seen    DATETIME,
    last_seen     DATETIME,
    total_files   INTEGER DEFAULT 0,
    total_bytes   INTEGER DEFAULT 0
);

-- Files table
CREATE TABLE files (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id    TEXT NOT NULL,
    rel_path     TEXT NOT NULL,
    size         INTEGER NOT NULL,
    mod_time     DATETIME NOT NULL,
    hash         TEXT,
    copied_at    DATETIME,
    copy_status  TEXT DEFAULT 'pending',
    UNIQUE(device_id, rel_path)
);
```

## Query Examples

```bash
# List all devices
sqlite3 collector.db "SELECT label, first_seen, total_files, total_bytes FROM devices;"

# Files from specific device
sqlite3 collector.db "SELECT rel_path, size, copied_at FROM files WHERE device_id='...';"

# Total collected
sqlite3 collector.db "SELECT SUM(total_bytes) FROM devices;"
```

## Security

- Runs as **SYSTEM** (Windows) / **root** (Linux/macOS)
- No network access
- No desktop interaction
- Private tmp, protected system directories
- Read-only access to system paths
- Logs only to syslog/journald/EventLog

## Requirements

- Go 1.21+ (for building)
- Windows 10+/Server 2016+
- Linux with systemd (Ubuntu 16.04+, Debian 9+, RHEL 7+)
- macOS 10.14+

## License

MIT