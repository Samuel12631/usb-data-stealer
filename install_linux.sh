#!/bin/bash
# USB Collector Linux Installation Script
# Run as root: sudo ./install_linux.sh

set -e

SERVICE_NAME="usb-collector"
INSTALL_DIR="/opt/usb-collector"
CONFIG_DIR="/etc/usb-collector"
DATA_DIR="/var/lib/usb-collector"
LOG_DIR="/var/log/usb-collector"
BINARY_NAME="usb-collector-linux-amd64"

echo "=== USB Collector Linux Installation ==="

# Check root
if [[ $EUID -ne 0 ]]; then
   echo "This script must be run as root (sudo)"
   exit 1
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
  name: "$SERVICE_NAME"
  display_name: "USB Collector Service"
  description: "Background USB file collector with incremental sync"
  auto_start: true
EOF

# Create systemd service
echo "Installing systemd service..."
cat > "/etc/systemd/system/$SERVICE_NAME.service" << EOF
[Unit]
Description=USB Collector Service
After=network.target
Documentation=man:usb-collector(1)

[Service]
Type=notify
ExecStart=$INSTALL_DIR/usb-collector -config $CONFIG_DIR/config.yaml
Restart=always
RestartSec=10
User=root
Group=root
# Security hardening
NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=strict
ProtectHome=read-only
ReadWritePaths=$DATA_DIR $LOG_DIR
# No desktop/standard IO
StandardOutput=journal
StandardError=journal
SyslogIdentifier=usb-collector
# Resource limits
LimitNOFILE=65536
LimitNPROC=4096

[Install]
WantedBy=multi-user.target
EOF

# Set permissions
chown -R root:root "$DATA_DIR" "$LOG_DIR"
chmod 750 "$DATA_DIR" "$LOG_DIR"

# Reload systemd and enable
echo "Enabling service..."
systemctl daemon-reload
systemctl enable "$SERVICE_NAME"
systemctl start "$SERVICE_NAME"

# Verify
sleep 2
systemctl status "$SERVICE_NAME" --no-pager

echo ""
echo "=== Installation Complete ==="
echo "Service runs as root, completely hidden, auto-starts on boot."
echo "Data stored in: $DATA_DIR"
echo "Logs in: $LOG_DIR (and journald)"
echo "Config: $CONFIG_DIR/config.yaml"
echo ""
echo "Commands:"
echo "  Start:   systemctl start $SERVICE_NAME"
echo "  Stop:    systemctl stop $SERVICE_NAME"
echo "  Status:  systemctl status $SERVICE_NAME"
echo "  Logs:    journalctl -u $SERVICE_NAME -f"
echo "  Uninstall: sudo ./uninstall_linux.sh"