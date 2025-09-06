#!/bin/bash

# HackTerm Backend Uninstall Script
# This script removes all components installed by the HackTerm backend

set -e

echo "🧹 Starting HackTerm Backend Uninstallation..."

# Check if running with sufficient privileges
if [[ $EUID -ne 0 ]]; then
   echo "❌ This script must be run as root (use sudo)"
   exit 1
fi

echo "⚠️  WARNING: This will completely remove HackTerm and all related components!"
echo "   - HackTerm systemd service"
echo "   - K3s Kubernetes cluster (all pods and data)"
echo "   - Docker installation"
echo "   - UFW firewall rules"
echo "   - HackTerm binary and directories"
echo ""
read -p "Are you sure you want to continue? (yes/no): " confirm

if [[ $confirm != "yes" ]]; then
    echo "❌ Uninstallation cancelled"
    exit 0
fi

echo "🛑 Stopping HackTerm service..."
systemctl stop hackterm-backend 2>/dev/null || true
systemctl disable hackterm-backend 2>/dev/null || true
rm -f /etc/systemd/system/hackterm-backend.service
systemctl daemon-reload

echo "🗑️  Removing HackTerm binary and directories..."
rm -rf /opt/hackterm
rm -f /usr/local/bin/hackterm-backend

echo "☸️  Uninstalling K3s..."
if command -v k3s-uninstall.sh &> /dev/null; then
    k3s-uninstall.sh
    echo "✅ K3s uninstalled"
else
    echo "⚠️  K3s uninstall script not found, removing manually..."
    systemctl stop k3s 2>/dev/null || true
    systemctl disable k3s 2>/dev/null || true
    rm -f /etc/systemd/system/k3s.service
    rm -rf /etc/rancher/k3s
    rm -rf /var/lib/rancher/k3s
    rm -f /usr/local/bin/k3s*
    
    # Kill any remaining k3s processes
    pkill -f k3s 2>/dev/null || true
    
    # Remove iptables rules
    iptables -t nat -F 2>/dev/null || true
    iptables -t mangle -F 2>/dev/null || true
    iptables -F 2>/dev/null || true
    iptables -X 2>/dev/null || true
fi

# Clean up any remaining k3s network interfaces
ip link delete cni0 2>/dev/null || true
ip link delete flannel.1 2>/dev/null || true

echo "🐳 Removing Docker..."
systemctl stop docker 2>/dev/null || true
systemctl disable docker 2>/dev/null || true
apt-get remove -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin 2>/dev/null || true
apt-get autoremove -y 2>/dev/null || true
rm -rf /var/lib/docker
rm -rf /etc/docker
groupdel docker 2>/dev/null || true

echo "🔥 Cleaning up UFW firewall rules..."
# Remove HackTerm specific rules
ufw delete allow 8080/tcp 2>/dev/null || true
ufw delete allow 22/tcp 2>/dev/null || true
ufw delete allow 6443/tcp 2>/dev/null || true
ufw delete allow 10250/tcp 2>/dev/null || true

echo "📦 Cleaning up packages..."
apt-get autoremove -y
apt-get autoclean

echo "🧹 Cleaning up user groups..."
# Remove admin user from docker group if it exists
if groups $SUDO_USER 2>/dev/null | grep -q docker; then
    gpasswd -d $SUDO_USER docker 2>/dev/null || true
fi

echo "🗑️  Removing temporary files..."
rm -rf /tmp/hackterm-*
rm -rf /tmp/k3s-*

echo ""
echo "✅ HackTerm Backend Uninstallation Complete!"
echo ""
echo "📋 Summary of what was removed:"
echo "   ✓ HackTerm systemd service and binary"
echo "   ✓ K3s Kubernetes cluster"
echo "   ✓ Docker installation"
echo "   ✓ Firewall rules for ports 8080, 6443, 10250"
echo "   ✓ Related directories and temporary files"
echo ""
echo "💡 Note: Your system firewall (UFW) is still enabled."
echo "   To completely disable UFW: sudo ufw disable"
echo ""
echo "🔄 You may want to reboot the system to ensure all changes take effect."