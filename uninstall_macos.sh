#!/bin/bash
# USB Collector macOS Uninstallation Script
# Run as root: sudo ./uninstall_macos.sh

set -e

SERVICE_NAME="com.usb-collector"
PLIST_NAME="com.usb-collector.plist"
INSTALL_DIR="/usr/local/opt/usb-collector"
CONFIG_DIR="/etc/usb-collector"
DATA_DIR="/var/lib/usb-collector"
LOG_DIR="/var/log/usb-collector"

echo "=== USB Collector macOS Uninstallation ==="

if [[ $EUID -ne 0 ]]; then
   echo "This script must be run as root (sudo)"
   exit 1
fi

# Unload service
echo "Stopping service..."
launchctl unload "/Library/LaunchDaemons/$PLIST_NAME" 2>/dev/null || true

# Remove LaunchDaemon
echo "Removing LaunchDaemon..."
rm -f "/Library/LaunchDaemons/$PLIST_NAME"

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