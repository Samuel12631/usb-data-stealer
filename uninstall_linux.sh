#!/bin/bash
# USB Collector Linux Uninstallation Script
# Run as root: sudo ./uninstall_linux.sh

set -e

SERVICE_NAME="usb-collector"
INSTALL_DIR="/opt/usb-collector"
CONFIG_DIR="/etc/usb-collector"
DATA_DIR="/var/lib/usb-collector"
LOG_DIR="/var/log/usb-collector"

echo "=== USB Collector Linux Uninstallation ==="

if [[ $EUID -ne 0 ]]; then
   echo "This script must be run as root (sudo)"
   exit 1
fi

# Stop and disable service
echo "Stopping service..."
systemctl stop "$SERVICE_NAME" 2>/dev/null || true
systemctl disable "$SERVICE_NAME" 2>/dev/null || true

# Remove systemd unit
echo "Removing systemd unit..."
rm -f "/etc/systemd/system/$SERVICE_NAME.service"
systemctl daemon-reload

# Remove binary
echo "Removing binary..."
rm -rf "$INSTALL_DIR"

# Ask about config/data
echo ""
read -p "Remove configuration ($CONFIG_DIR)? [y/N] " -n 1 -r
echo
if [[ $REPLY =~ ^[Yy]$ ]]; then
    rm -rf "$CONFIG_DIR"
fi

read -p "Remove data ($DATA_DIR)? [y/N] " -n 1 -r
echo
if [[ $REPLY =~ ^[Yy]$ ]]; then
    rm -rf "$DATA_DIR"
fi

read -p "Remove logs ($LOG_DIR)? [y/N] " -n 1 -r
echo
if [[ $REPLY =~ ^[Yy]$ ]]; then
    rm -rf "$LOG_DIR"
fi

echo ""
echo "=== Uninstall Complete ==="