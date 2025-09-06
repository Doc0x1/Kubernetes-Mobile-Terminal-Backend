package k8s

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"terminal-backend/internal/logger"
)

// VPSKubernetesSetup handles automatic Kubernetes installation on VPS
type VPSKubernetesSetup struct {
	isDebianBased bool
	hasDocker     bool
	hasKubectl    bool
	hasK3s        bool
}

// NewVPSKubernetesSetup creates a new VPS setup handler
func NewVPSKubernetesSetup() *VPSKubernetesSetup {
	return &VPSKubernetesSetup{}
}

// SetupKubernetesOnVPS attempts to install and configure Kubernetes on a Debian-based VPS
func (vps *VPSKubernetesSetup) SetupKubernetesOnVPS(ctx context.Context) error {
	logger.Info("🚀 Starting automated Kubernetes setup for VPS...")
	
	// Check system compatibility
	if err := vps.checkSystemCompatibility(); err != nil {
		return fmt.Errorf("system compatibility check failed: %v", err)
	}
	
	// Install Docker if not present
	if !vps.hasDocker {
		if err := vps.installDocker(ctx); err != nil {
			return fmt.Errorf("docker installation failed: %v", err)
		}
	}
	
	// Install K3s (lightweight Kubernetes)
	if !vps.hasK3s {
		if err := vps.installK3s(ctx); err != nil {
			return fmt.Errorf("k3s installation failed: %v", err)
		}
	}
	
	// Configure kubectl
	if err := vps.configureKubectl(ctx); err != nil {
		return fmt.Errorf("kubectl configuration failed: %v", err)
	}
	
	// Configure firewall
	if err := vps.configureFirewall(ctx); err != nil {
		return fmt.Errorf("firewall configuration failed: %v", err)
	}
	
	// Verify installation
	if err := vps.verifyInstallation(ctx); err != nil {
		return fmt.Errorf("installation verification failed: %v", err)
	}
	
	logger.Info("✅ Kubernetes setup completed successfully!")
	return nil
}

// checkSystemCompatibility checks if the system is compatible for K8s installation
func (vps *VPSKubernetesSetup) checkSystemCompatibility() error {
	logger.Info("🔍 Checking system compatibility...")
	
	// Check if running on Debian-based system
	if _, err := os.Stat("/etc/debian_version"); err == nil {
		vps.isDebianBased = true
		logger.Info("✅ Detected Debian-based system")
	} else {
		return fmt.Errorf("non-Debian system detected - only Debian/Ubuntu VPS supported")
	}
	
	// Check if we have sudo access (preferred over root)
	if os.Geteuid() == 0 {
		logger.Warn("Running as root user - consider using a sudo-enabled admin user instead")
	} else {
		if err := vps.runCommand("sudo", "true"); err != nil {
			return fmt.Errorf("sudo access required for Kubernetes installation")
		}
		logger.Info("✅ Sudo access verified for admin user")
	}
	
	// Check for Docker
	if err := vps.runCommand("docker", "--version"); err == nil {
		vps.hasDocker = true
		logger.Info("✅ Docker already installed")
	} else {
		logger.Info("📦 Docker not found - will install")
	}
	
	// Check for kubectl
	if err := vps.runCommand("kubectl", "version", "--client"); err == nil {
		vps.hasKubectl = true
		logger.Info("✅ kubectl already installed")
	} else {
		logger.Info("🔧 kubectl not found - will install")
	}
	
	// Check for K3s
	if err := vps.runCommand("k3s", "version"); err == nil {
		vps.hasK3s = true
		logger.Info("✅ K3s already installed")
	} else {
		logger.Info("☸️ K3s not found - will install")
	}
	
	return nil
}

// installDocker installs Docker on the VPS
func (vps *VPSKubernetesSetup) installDocker(ctx context.Context) error {
	logger.Info("📦 Installing Docker...")
	
	commands := [][]string{
		{"apt-get", "update"},
		{"apt-get", "install", "-y", "apt-transport-https", "ca-certificates", "curl", "gnupg", "lsb-release"},
		{"mkdir", "-p", "/etc/apt/keyrings"},
	}
	
	for _, cmd := range commands {
		if err := vps.runCommandWithSudo(cmd[0], cmd[1:]...); err != nil {
			return fmt.Errorf("failed to run %v: %v", cmd, err)
		}
	}
	
	// Add Docker's official GPG key
	dockerKeyCmd := `curl -fsSL https://download.docker.com/linux/debian/gpg | sudo gpg --dearmor -o /etc/apt/keyrings/docker.gpg`
	if err := vps.runShellCommand(dockerKeyCmd); err != nil {
		return fmt.Errorf("failed to add Docker GPG key: %v", err)
	}
	
	// Add Docker repository
	repoCmd := `echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.gpg] https://download.docker.com/linux/debian $(lsb_release -cs) stable" | sudo tee /etc/apt/sources.list.d/docker.list > /dev/null`
	if err := vps.runShellCommand(repoCmd); err != nil {
		return fmt.Errorf("failed to add Docker repository: %v", err)
	}
	
	// Install Docker
	installCommands := [][]string{
		{"apt-get", "update"},
		{"apt-get", "install", "-y", "docker-ce", "docker-ce-cli", "containerd.io", "docker-buildx-plugin", "docker-compose-plugin"},
		{"systemctl", "start", "docker"},
		{"systemctl", "enable", "docker"},
	}
	
	for _, cmd := range installCommands {
		if err := vps.runCommandWithSudo(cmd[0], cmd[1:]...); err != nil {
			return fmt.Errorf("failed to run %v: %v", cmd, err)
		}
	}
	
	// Add current user to docker group (important for non-root access)
	user := os.Getenv("USER")
	if user != "" {
		logger.Info(fmt.Sprintf("Adding user '%s' to docker group for non-root access", user))
		if err := vps.runCommandWithSudo("usermod", "-aG", "docker", user); err != nil {
			logger.Warn("Failed to add user to docker group - you may need to run 'sudo usermod -aG docker $USER' manually")
		} else {
			logger.Info("✅ User added to docker group (restart required for group membership)")
		}
	}
	
	logger.Info("✅ Docker installation completed")
	return nil
}

// installK3s installs K3s (lightweight Kubernetes) with HackTerm-specific configuration
func (vps *VPSKubernetesSetup) installK3s(ctx context.Context) error {
	logger.Info("☸️ Installing K3s (lightweight Kubernetes) for HackTerm...")
	
	// Get current user for proper configuration
	currentUser := os.Getenv("USER")
	if currentUser == "" {
		currentUser = "admin" // fallback
	}
	
	// K3s installation with specific options for terminal workloads and non-root user support
	var installCmd string
	if os.Geteuid() == 0 {
		// Running as root - use standard installation
		installCmd = `curl -sfL https://get.k3s.io | sh -s - --write-kubeconfig-mode 644 --disable=traefik --disable=servicelb --node-name hackterm-node`
	} else {
		// Running as admin user with sudo - configure for non-root access
		installCmd = fmt.Sprintf(`curl -sfL https://get.k3s.io | sudo sh -s - --write-kubeconfig-mode 644 --disable=traefik --disable=servicelb --node-name hackterm-node`)
	}
	
	if err := vps.runShellCommand(installCmd); err != nil {
		return fmt.Errorf("failed to install K3s: %v", err)
	}
	
	// Wait for K3s to be ready
	logger.Info("⏳ Waiting for K3s to be ready...")
	for i := 0; i < 60; i++ {
		if err := vps.runCommand("k3s", "kubectl", "get", "nodes"); err == nil {
			// Additional check - ensure node is ready
			if err := vps.runCommand("k3s", "kubectl", "wait", "--for=condition=Ready", "nodes", "--all", "--timeout=30s"); err == nil {
				break
			}
		}
		time.Sleep(2 * time.Second)
	}
	
	// Add current user to necessary groups for K3s access
	user := os.Getenv("USER")
	if user != "" && user != "root" {
		logger.Info("🔑 Configuring user permissions for K3s access...")
		
		// Add user to k3s group if it exists
		if err := vps.runCommandWithSudo("groups", "k3s"); err == nil {
			if err := vps.runCommandWithSudo("usermod", "-aG", "k3s", user); err != nil {
				logger.Warn("Could not add user to k3s group")
			}
		}
		
		// Ensure K3s config is readable by user
		k3sConfigPath := "/etc/rancher/k3s/k3s.yaml"
		if err := vps.runCommandWithSudo("chmod", "644", k3sConfigPath); err != nil {
			logger.Warn("Could not set K3s config permissions")
		}
	}
	
	// Create HackTerm namespace
	logger.Info("🏗️ Creating HackTerm namespace...")
	if err := vps.runCommand("k3s", "kubectl", "create", "namespace", "hackterm"); err != nil {
		// Ignore error if namespace already exists
		logger.Info("HackTerm namespace may already exist, continuing...")
	}
	
	// Set up RBAC for HackTerm operations
	if err := vps.setupHackTermRBAC(ctx); err != nil {
		return fmt.Errorf("failed to setup RBAC: %v", err)
	}
	
	logger.Info("✅ K3s installation completed")
	return nil
}

// configureKubectl configures kubectl to work with K3s
func (vps *VPSKubernetesSetup) configureKubectl(ctx context.Context) error {
	logger.Info("🔧 Configuring kubectl...")
	
	// Get the current user info
	user := os.Getenv("USER")
	if user == "" {
		user = "root" // Fallback to root if USER not set
	}
	
	// Determine home directory
	var homeDir string
	var err error
	
	if os.Geteuid() == 0 {
		// Running as root
		homeDir = "/root"
	} else {
		homeDir, err = os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("failed to get home directory: %v", err)
		}
	}
	
	kubeDir := fmt.Sprintf("%s/.kube", homeDir)
	logger.Info(fmt.Sprintf("Creating kubectl config in: %s", kubeDir))
	
	// Create .kube directory with proper permissions
	if err := vps.runCommandWithSudo("mkdir", "-p", kubeDir); err != nil {
		return fmt.Errorf("failed to create .kube directory: %v", err)
	}
	
	// Copy K3s kubeconfig
	configPath := fmt.Sprintf("%s/config", kubeDir)
	if err := vps.runCommandWithSudo("cp", "/etc/rancher/k3s/k3s.yaml", configPath); err != nil {
		return fmt.Errorf("failed to copy kubeconfig: %v", err)
	}
	
	// Fix ownership (important for non-root access)
	if os.Geteuid() != 0 {
		if err := vps.runCommandWithSudo("chown", fmt.Sprintf("%s:%s", user, user), configPath); err != nil {
			logger.Warn("Failed to change kubeconfig ownership, but continuing...")
		}
	}
	
	// Set proper permissions
	if err := vps.runCommandWithSudo("chmod", "600", configPath); err != nil {
		logger.Warn("Failed to set kubeconfig permissions, but continuing...")
	}
	
	// Also create global config link for system-wide access
	globalConfigDir := "/root/.kube"
	if err := vps.runCommandWithSudo("mkdir", "-p", globalConfigDir); err != nil {
		logger.Warn("Failed to create root .kube directory")
	} else {
		globalConfigPath := "/root/.kube/config"
		if err := vps.runCommandWithSudo("cp", "/etc/rancher/k3s/k3s.yaml", globalConfigPath); err != nil {
			logger.Warn("Failed to create global kubeconfig")
		}
	}
	
	// Set KUBECONFIG environment variable
	os.Setenv("KUBECONFIG", configPath)
	
	// Verify kubectl can connect
	if err := vps.runCommand("kubectl", "version", "--client"); err != nil {
		logger.Warn("kubectl client verification failed, trying with k3s kubectl")
		if err := vps.runCommand("k3s", "kubectl", "version", "--client"); err != nil {
			return fmt.Errorf("kubectl configuration verification failed: %v", err)
		}
	}
	
	logger.Info("✅ kubectl configuration completed")
	return nil
}

// setupHackTermRBAC sets up necessary RBAC for HackTerm operations
func (vps *VPSKubernetesSetup) setupHackTermRBAC(ctx context.Context) error {
	logger.Info("🔐 Setting up RBAC for HackTerm...")
	
	// Create service account for HackTerm
	serviceAccountYAML := `
apiVersion: v1
kind: ServiceAccount
metadata:
  name: hackterm-service
  namespace: hackterm
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: hackterm-role
rules:
- apiGroups: [""]
  resources: ["pods", "pods/exec", "pods/log"]
  verbs: ["get", "list", "create", "delete", "watch"]
- apiGroups: [""]
  resources: ["namespaces"]
  verbs: ["get", "list"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: hackterm-binding
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: hackterm-role
subjects:
- kind: ServiceAccount
  name: hackterm-service
  namespace: hackterm
`
	
	// Apply RBAC configuration
	applyCmd := fmt.Sprintf(`echo '%s' | k3s kubectl apply -f -`, serviceAccountYAML)
	if err := vps.runShellCommand(applyCmd); err != nil {
		return fmt.Errorf("failed to apply RBAC configuration: %v", err)
	}
	
	logger.Info("✅ RBAC setup completed")
	return nil
}

// verifyInstallation verifies that Kubernetes is working correctly for HackTerm
func (vps *VPSKubernetesSetup) verifyInstallation(ctx context.Context) error {
	logger.Info("🔍 Verifying Kubernetes installation for HackTerm backend...")
	
	// Test kubectl connection
	if err := vps.runCommand("kubectl", "cluster-info"); err != nil {
		return fmt.Errorf("kubectl cluster connection failed: %v", err)
	}
	
	// Check node status and readiness
	if err := vps.runCommand("kubectl", "get", "nodes"); err != nil {
		return fmt.Errorf("failed to get nodes: %v", err)
	}
	
	// Verify HackTerm namespace exists
	if err := vps.runCommand("kubectl", "get", "namespace", "hackterm"); err != nil {
		return fmt.Errorf("hackterm namespace not found: %v", err)
	}
	
	// Test pod creation in hackterm namespace (simulates backend operation)
	testPodYAML := `
apiVersion: v1
kind: Pod
metadata:
  name: hackterm-test-pod
  namespace: hackterm
  labels:
    app: hackterm-test
spec:
  restartPolicy: Never
  containers:
  - name: test-container
    image: alpine:latest
    command: ["echo", "HackTerm test successful"]
  activeDeadlineSeconds: 30
`
	
	logger.Info("🧪 Testing pod creation (simulating terminal session)...")
	
	// Create test pod
	createCmd := fmt.Sprintf(`echo '%s' | kubectl apply -f -`, testPodYAML)
	if err := vps.runShellCommand(createCmd); err != nil {
		return fmt.Errorf("failed to create test pod: %v", err)
	}
	
	// Wait for pod to complete
	time.Sleep(5 * time.Second)
	
	// Check pod status
	if err := vps.runCommand("kubectl", "get", "pod", "hackterm-test-pod", "-n", "hackterm"); err != nil {
		logger.Warn("Could not verify test pod status, but pod was created")
	}
	
	// Clean up test pod
	if err := vps.runCommand("kubectl", "delete", "pod", "hackterm-test-pod", "-n", "hackterm", "--ignore-not-found=true"); err != nil {
		logger.Warn("Failed to clean up test pod, but verification passed")
	}
	
	// Verify the backend will be able to connect (check kubeconfig permissions)
	configPath := os.Getenv("KUBECONFIG")
	if configPath == "" {
		configPath = "/etc/rancher/k3s/k3s.yaml"
	}
	
	if _, err := os.Stat(configPath); err != nil {
		return fmt.Errorf("kubeconfig file not accessible: %v", err)
	}
	
	logger.Info("✅ Kubernetes verification completed successfully")
	logger.Info("✅ HackTerm backend will be able to create terminal pods")
	return nil
}

// configureFirewall sets up UFW with proper rules for HackTerm and Kubernetes
func (vps *VPSKubernetesSetup) configureFirewall(ctx context.Context) error {
	logger.Info("🔥 Configuring UFW firewall for HackTerm...")
	
	// Check if iptables is available first
	if err := vps.runCommand("which", "iptables"); err != nil {
		logger.Info("📦 Installing iptables...")
		if err := vps.runCommandWithSudo("apt-get", "update"); err != nil {
			logger.Warn("Failed to update package list")
		}
		if err := vps.runCommandWithSudo("apt-get", "install", "-y", "iptables"); err != nil {
			logger.Warn("Failed to install iptables, skipping firewall configuration")
			return nil // Don't fail the entire setup for firewall issues
		}
	}
	
	// Check if UFW is installed
	if err := vps.runCommand("which", "ufw"); err != nil {
		logger.Info("📦 Installing UFW...")
		if err := vps.runCommandWithSudo("apt-get", "install", "-y", "ufw"); err != nil {
			logger.Warn("Failed to install UFW, skipping firewall configuration")
			return nil // Don't fail the entire setup for firewall issues
		}
	} else {
		logger.Info("✅ UFW already installed")
	}
	
	// Check if UFW is supported (some VPS providers disable it)
	if err := vps.runCommandWithSudo("ufw", "--version"); err != nil {
		logger.Warn("UFW not functional on this system, skipping firewall configuration")
		return nil
	}
	
	// Reset UFW to default state (clean slate) - but handle errors gracefully
	logger.Info("🔄 Resetting UFW to defaults...")
	if err := vps.runCommandWithSudo("ufw", "--force", "reset"); err != nil {
		logger.Warn(fmt.Sprintf("Could not reset UFW: %v, trying to continue anyway...", err))
		// Try to disable first, then enable with basic rules
		vps.runCommandWithSudo("ufw", "--force", "disable")
	}
	
	// Set default policies (deny incoming, allow outgoing)
	logger.Info("🛡️ Setting default UFW policies...")
	if err := vps.runCommandWithSudo("ufw", "default", "deny", "incoming"); err != nil {
		return fmt.Errorf("failed to set default deny incoming: %v", err)
	}
	
	if err := vps.runCommandWithSudo("ufw", "default", "allow", "outgoing"); err != nil {
		return fmt.Errorf("failed to set default allow outgoing: %v", err)
	}
	
	// Allow SSH (essential - don't lock yourself out!)
	logger.Info("🔑 Allowing SSH access...")
	if err := vps.runCommandWithSudo("ufw", "allow", "ssh"); err != nil {
		return fmt.Errorf("failed to allow SSH: %v", err)
	}
	
	// Allow HackTerm backend port
	logger.Info("🌐 Allowing HackTerm backend port 10128...")
	if err := vps.runCommandWithSudo("ufw", "allow", "10128/tcp"); err != nil {
		return fmt.Errorf("failed to allow port 10128: %v", err)
	}
	
	// Allow Kubernetes API port (for kubectl access if needed)
	logger.Info("☸️ Allowing Kubernetes API port 6443...")
	if err := vps.runCommandWithSudo("ufw", "allow", "6443/tcp"); err != nil {
		return fmt.Errorf("failed to allow port 6443: %v", err)
	}
	
	// Allow Docker daemon port (for local Docker operations)
	logger.Info("🐳 Allowing Docker daemon communication...")
	if err := vps.runCommandWithSudo("ufw", "allow", "2376/tcp"); err != nil {
		logger.Warn("Could not allow Docker port 2376, continuing...")
	}
	
	// Allow internal Kubernetes cluster communication
	logger.Info("🔗 Allowing Kubernetes cluster communication...")
	
	// K3s specific ports
	kubernetesRules := [][]string{
		{"allow", "10250/tcp", "comment", "Kubernetes kubelet API"},
		{"allow", "10251/tcp", "comment", "Kubernetes kube-scheduler"},
		{"allow", "10252/tcp", "comment", "Kubernetes kube-controller-manager"},
		{"allow", "2379:2380/tcp", "comment", "Kubernetes etcd"},
		{"allow", "30000:32767/tcp", "comment", "Kubernetes NodePort range"},
	}
	
	for _, rule := range kubernetesRules {
		if err := vps.runCommandWithSudo("ufw", rule...); err != nil {
			logger.Warn(fmt.Sprintf("Could not apply UFW rule %v: %v", rule, err))
		}
	}
	
	// Allow loopback interface (essential for local services)
	logger.Info("🔄 Allowing loopback interface...")
	if err := vps.runCommandWithSudo("ufw", "allow", "in", "on", "lo"); err != nil {
		logger.Warn("Could not allow loopback interface")
	}
	if err := vps.runCommandWithSudo("ufw", "allow", "out", "on", "lo"); err != nil {
		logger.Warn("Could not allow loopback interface outbound")
	}
	
	// Allow Docker bridge network (for container communication)
	logger.Info("🌉 Allowing Docker bridge network...")
	if err := vps.runCommandWithSudo("ufw", "allow", "in", "on", "docker0"); err != nil {
		logger.Warn("Could not allow Docker bridge network")
	}
	
	// Allow flannel/CNI network (K3s default CNI)
	if err := vps.runCommandWithSudo("ufw", "allow", "in", "on", "cni0"); err != nil {
		logger.Warn("Could not allow CNI network interface")
	}
	if err := vps.runCommandWithSudo("ufw", "allow", "in", "on", "flannel.1"); err != nil {
		logger.Warn("Could not allow flannel network interface")
	}
	
	// Set up rate limiting for HackTerm port (prevent abuse)
	logger.Info("⚡ Setting up rate limiting for HackTerm port...")
	if err := vps.runCommandWithSudo("ufw", "limit", "10128/tcp"); err != nil {
		logger.Warn("Could not set rate limiting for port 10128")
	}
	
	// Enable UFW with error handling
	logger.Info("🔥 Enabling UFW firewall...")
	if err := vps.runCommandWithSudo("ufw", "--force", "enable"); err != nil {
		logger.Warn(fmt.Sprintf("Failed to enable UFW: %v", err))
		logger.Info("This might be due to VPS provider restrictions on iptables/UFW")
		logger.Info("Firewall configuration skipped - you may need to configure it manually")
		return nil // Don't fail the entire setup
	}
	
	// Show UFW status for verification
	logger.Info("📊 UFW Status:")
	if err := vps.runCommandWithSudo("ufw", "status", "verbose"); err != nil {
		logger.Warn("Could not display UFW status")
	}
	
	logger.Info("✅ UFW firewall configured successfully")
	return nil
}

// Helper methods for running commands

func (vps *VPSKubernetesSetup) runCommand(command string, args ...string) error {
	cmd := exec.Command(command, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func (vps *VPSKubernetesSetup) runCommandWithSudo(command string, args ...string) error {
	if os.Geteuid() == 0 {
		return vps.runCommand(command, args...)
	}
	
	fullArgs := append([]string{"-n", command}, args...)
	return vps.runCommand("sudo", fullArgs...)
}

func (vps *VPSKubernetesSetup) runShellCommand(command string) error {
	cmd := exec.Command("bash", "-c", command)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func (vps *VPSKubernetesSetup) runShellCommandWithSudo(command string) error {
	if os.Geteuid() == 0 {
		return vps.runShellCommand(command)
	}
	
	fullCmd := fmt.Sprintf("sudo bash -c '%s'", command)
	return vps.runShellCommand(fullCmd)
}

// PromptUserForSetup prompts the user to confirm Kubernetes installation
func (vps *VPSKubernetesSetup) PromptUserForSetup() (bool, error) {
	fmt.Println("\n🤖 HackTerm Backend - Kubernetes Setup Required")
	fmt.Println("===============================================")
	fmt.Println("Kubernetes cluster not found on this system.")
	fmt.Println("Would you like to automatically install and configure Kubernetes?")
	fmt.Println("\nThis will install:")
	fmt.Println("• Docker (container runtime)")
	fmt.Println("• K3s (lightweight Kubernetes)")
	fmt.Println("• kubectl (Kubernetes CLI)")
	fmt.Println("\nNote: This requires sudo access and will modify system packages.")
	fmt.Print("\nProceed with installation? [y/N]: ")
	
	reader := bufio.NewReader(os.Stdin)
	response, err := reader.ReadString('\n')
	if err != nil {
		return false, err
	}
	
	response = strings.ToLower(strings.TrimSpace(response))
	return response == "y" || response == "yes", nil
}