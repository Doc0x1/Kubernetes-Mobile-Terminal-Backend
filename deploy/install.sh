#!/bin/bash
set -e

# HackTerm Backend - VPS Installation Script
# This script installs and configures HackTerm backend on a Debian-based VPS

echo "🚀 HackTerm Backend VPS Installer"
echo "=================================="

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Function to print colored output
log_info() {
    echo -e "${BLUE}ℹ️  $1${NC}"
}

log_success() {
    echo -e "${GREEN}✅ $1${NC}"
}

log_warning() {
    echo -e "${YELLOW}⚠️  $1${NC}"
}

log_error() {
    echo -e "${RED}❌ $1${NC}"
}

# Debug information
log_info "Current environment:"
echo "  USER: $USER"
echo "  SUDO_USER: ${SUDO_USER:-'not set'}"
echo "  EUID: $(id -u)"
echo "  Running as: $(whoami)"

# This script should be run with sudo, but we want to detect the real user
if [[ $EUID -ne 0 ]]; then
    log_error "This script must be run with sudo"
    log_info "Please run: sudo ./deploy/install.sh"
    exit 1
fi

log_info "Running with root privileges (good for installation)"

# Check system compatibility
log_info "Checking system compatibility..."
if [ ! -f /etc/debian_version ]; then
    log_error "This script only supports Debian-based systems (Debian/Ubuntu)"
    exit 1
fi
log_success "Debian-based system detected"

# Update system packages
log_info "Updating system packages..."
apt-get update -qq
apt-get upgrade -y -qq
log_success "System packages updated"

# Install required tools
log_info "Installing required tools..."
apt-get install -y curl wget gnupg2 software-properties-common apt-transport-https ca-certificates lsb-release
log_success "Required tools installed"

# Install Go if not present
if ! command -v go &> /dev/null; then
    log_info "Installing Go programming language..."
    GO_VERSION="1.21.5"
    wget -q https://golang.org/dl/go${GO_VERSION}.linux-amd64.tar.gz
    tar -xzf go${GO_VERSION}.linux-amd64.tar.gz -C /usr/local
    rm go${GO_VERSION}.linux-amd64.tar.gz
    
    # Add Go to PATH
    echo 'export PATH=$PATH:/usr/local/go/bin' | tee -a /etc/profile
    export PATH=$PATH:/usr/local/go/bin
    log_success "Go ${GO_VERSION} installed"
else
    log_success "Go already installed ($(go version | cut -d' ' -f3))"
fi

# Determine the correct user for HackTerm service
if [ "$SUDO_USER" != "" ] && [ "$SUDO_USER" != "root" ]; then
    HACKTERM_USER="$SUDO_USER"
elif [ "$USER" != "root" ]; then
    HACKTERM_USER="$USER"
else
    # Ask for username if we can't determine it
    read -p "Enter username for HackTerm service (non-root): " HACKTERM_USER
    if [ "$HACKTERM_USER" = "" ] || [ "$HACKTERM_USER" = "root" ]; then
        log_error "Invalid username. HackTerm should not run as root."
        exit 1
    fi
fi

log_info "Setting up HackTerm directories for user: $HACKTERM_USER"

# Verify user exists
if ! id "$HACKTERM_USER" >/dev/null 2>&1; then
    log_error "User '$HACKTERM_USER' does not exist. Please create the user first."
    exit 1
fi

mkdir -p /opt/hackterm/{backend,logs}
mkdir -p /home/$HACKTERM_USER/.kube
chown -R $HACKTERM_USER:$HACKTERM_USER /opt/hackterm
chown -R $HACKTERM_USER:$HACKTERM_USER /home/$HACKTERM_USER/.kube

# Copy backend files (assumes script is run from backend directory)
log_info "Copying HackTerm backend files..."
if [ -f "main.go" ]; then
    cp -r . /opt/hackterm/backend/
    chown -R $HACKTERM_USER:$HACKTERM_USER /opt/hackterm/backend
    log_success "Backend files copied"
else
    log_error "main.go not found. Please run this script from the backend directory"
    exit 1
fi

# Build the Go application
log_info "Building HackTerm backend..."
cd /opt/hackterm/backend

# Check if Go is accessible
if [ ! -x "/usr/local/go/bin/go" ]; then
    log_error "Go binary not found at /usr/local/go/bin/go"
    exit 1
fi

# Build as the hackterm user with proper environment
log_info "Downloading Go dependencies..."
sudo -u "$HACKTERM_USER" env PATH="/usr/local/go/bin:$PATH" /usr/local/go/bin/go mod download

log_info "Building HackTerm binary..."
sudo -u "$HACKTERM_USER" env PATH="/usr/local/go/bin:$PATH" /usr/local/go/bin/go build -o hackterm-backend main.go

if [ ! -f "hackterm-backend" ]; then
    log_error "Failed to build hackterm-backend binary"
    exit 1
fi

log_success "HackTerm backend built successfully"

# Copy production configuration and determine GO_ENV
GO_ENV="production"  # default
if [ -f "deploy/production.env" ]; then
    cp deploy/production.env /opt/hackterm/.env
    chown $HACKTERM_USER:$HACKTERM_USER /opt/hackterm/.env
    chmod 600 /opt/hackterm/.env
    
    # Check if the env file sets environment to development
    if grep -q "^GO_ENV=development" deploy/production.env 2>/dev/null; then
        GO_ENV="development"
        log_info "Environment set to development mode"
    else
        log_info "Environment set to production mode"
    fi
    log_success "Configuration file copied"
else
    log_warning "No production.env file found. Create /opt/hackterm/.env manually if needed."
fi

# Create systemd service
log_info "Creating systemd service..."
tee /etc/systemd/system/hackterm.service > /dev/null <<EOF
[Unit]
Description=HackTerm Backend Server
After=network.target
Wants=network-online.target

[Service]
Type=simple
User=$HACKTERM_USER
Group=$HACKTERM_USER
WorkingDirectory=/opt/hackterm/backend
ExecStart=/opt/hackterm/backend/hackterm-backend
Restart=always
RestartSec=5
Environment=GO_ENV=$GO_ENV
Environment=HACKTERM_AUTO_SETUP=true
Environment=HACKTERM_NON_INTERACTIVE=true
Environment=PATH=/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
EnvironmentFile=-/opt/hackterm/.env

# Security settings (relaxed for Kubernetes operations)
NoNewPrivileges=false
PrivateTmp=false
ProtectHome=false

# Resource limits
LimitNOFILE=65536
LimitNPROC=4096

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
log_success "Systemd service created"

# Install K3s before starting the service
log_info "Installing K3s (lightweight Kubernetes)..."
if ! command -v k3s &> /dev/null; then
    curl -sfL https://get.k3s.io | sh -s - --write-kubeconfig-mode 644 --disable=traefik --disable=servicelb --node-name hackterm-node
    log_success "K3s installed"
    
    # Wait for K3s to be ready
    log_info "Waiting for K3s to be ready..."
    sleep 10
    for i in {1..30}; do
        if k3s kubectl get nodes &>/dev/null; then
            log_success "K3s is ready"
            break
        fi
        sleep 2
    done
    
    # Set proper permissions for user access
    mkdir -p /home/$HACKTERM_USER/.kube
    cp /etc/rancher/k3s/k3s.yaml /home/$HACKTERM_USER/.kube/config
    chown -R $HACKTERM_USER:$HACKTERM_USER /home/$HACKTERM_USER/.kube
    chmod 600 /home/$HACKTERM_USER/.kube/config
    
    # Create HackTerm namespace
    k3s kubectl create namespace hackterm 2>/dev/null || true
    log_success "HackTerm namespace created"
else
    log_success "K3s already installed"
fi

# Note: Firewall configuration is handled by the HackTerm auto-setup
log_info "Firewall will be configured automatically when HackTerm starts"
log_info "This includes UFW setup with secure defaults and required ports"

# Set up log rotation
log_info "Setting up log rotation..."
tee /etc/logrotate.d/hackterm > /dev/null <<EOF
/opt/hackterm/logs/*.log {
    daily
    missingok
    rotate 30
    compress
    delaycompress
    notifempty
    copytruncate
    su hackterm hackterm
}
EOF
log_success "Log rotation configured"

echo ""
echo -e "${GREEN}🎉 HackTerm backend installation completed!${NC}"
echo ""
echo "Next steps:"
echo "1. Review and edit /opt/hackterm/.env for your environment"
echo "2. Start the service: sudo systemctl start hackterm"
echo "3. Enable auto-start: sudo systemctl enable hackterm" 
echo "4. Check status: sudo systemctl status hackterm"
echo "5. View logs: sudo journalctl -u hackterm -f"
echo ""
echo "The service will automatically install Kubernetes if needed on first start."
echo "Make sure to configure your CORS origins in /opt/hackterm/.env"
echo ""
echo -e "${BLUE}Backend will be available on: http://your-server-ip:10128${NC}"