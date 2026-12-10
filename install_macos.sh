#!/bin/bash
# USB Collector macOS Installation Script
# Run as root: sudo ./install_macos.sh

set -e

SERVICE_NAME="com.usb-collector"
PLIST_NAME="com.usb-collector.plist"
INSTALL_DIR="/usr/local/opt/usb-collector"
CONFIG_DIR="/etc/usb-collector"
DATA_DIR="/var/lib/usb-collector"
LOG_DIR="/var/log/usb-collector"
BINARY_NAME="usb-collector-darwin-amd64"

echo "=== USB Collector macOS Installation ==="

# Check root
if [[ $EUID -ne 0 ]]; then
   echo "This script must be run as root (sudo)"
   exit 1
fi

# Detect architecture
ARCH=$(uname -m)
if [[ "$ARCH" == "arm64" ]]; then
    BINARY_NAME="usb-collector-darwin-arm64"
fi

# Create directories
echo "Creating directories..."
mkdir -p "$INSTALL_DIR" "$CONFIG_DIR" "$DATA_DIR" "$LOG_DIR"

# Copy binary
echo "Copying binary..."
if [[ ! -f "./dist/$BINARY_NAME" ]]; then
    echo "Binary not found at ./dist/$BINARY_NAME. Run 'go run build.go' first."
    exit 1
fi
cp "./dist/$BINARY_NAME" "$INSTALL_DIR/usb-collector"
chmod 755 "$INSTALL_DIR/usb-collector"

# Create config
echo "Creating configuration..."
cat > "$CONFIG_DIR/config.yaml" << EOF
# USB Collector Configuration
destination_root: "$DATA_DIR"
database_path: "$DATA_DIR/collector.db"
log_level: "warn"
log_file: "$LOG_DIR/usb-collector.log"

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
  name: "usb-collector"
  display_name: "USB Collector Service"
  description: "Background USB file collector with incremental sync"
  auto_start: true
EOF

# Create LaunchDaemon
echo "Installing LaunchDaemon..."
cat > "/Library/LaunchDaemons/$PLIST_NAME" << EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>$SERVICE_NAME</string>
    <key>ProgramArguments</key>
    <array>
        <string>$INSTALL_DIR/usb-collector</string>
        <string>-config</string>
        <string>$CONFIG_DIR/config.yaml</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>LaunchOnlyOnce</key>
    <true/>
    <key>StandardOutPath</key>
    <string>/dev/null</string>
    <key>StandardErrorPath</key>
    <string>/dev/null</string>
    <key>ProcessType</key>
    <string>Background</string>
    <key>Nice</key>
    <integer>10</integer>
    <key>WorkingDirectory</key>
    <string>$INSTALL_DIR</string>
</dict>
</plist>
EOF

# Set permissions
chown -R root:wheel "$DATA_DIR" "$LOG_DIR"
chmod 750 "$DATA_DIR" "$LOG_DIR"
chown root:wheel "/Library/LaunchDaemons/$PLIST_NAME"
chmod 644 "/Library/LaunchDaemons/$PLIST_NAME"

# Load service
echo "Starting service..."
launchctl load "/Library/LaunchDaemons/$PLIST_NAME"

# Verify
sleep 2
launchctl list | grep usb-collector

echo ""
echo "=== Installation Complete ==="
echo "Service runs as root (LaunchDaemon), completely hidden, auto-starts on boot."
echo "Data stored in: $DATA_DIR"
echo "Logs in: $LOG_DIR"
echo "Config: $CONFIG_DIR/config.yaml"
echo ""
echo "Commands:"
echo "  Start:   sudo launchctl load /Library/LaunchDaemons/$PLIST_NAME"
echo "  Stop:    sudo launchctl unload /Library/LaunchDaemons/$PLIST_NAME"
echo "  Status:  launchctl list | grep usb-collector"
echo "  Logs:    tail -f $LOG_DIR/usb-collector.log"
echo "  Uninstall: sudo ./uninstall_macos.sh"