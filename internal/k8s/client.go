package k8s

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
)

// CompatibilityLayer provides backward compatibility for the old complex client
type CompatibilityLayer struct {
	client *SimpleClient
}

// TerminalPodSpec defines the configuration for creating a terminal pod
type TerminalPodSpec struct {
	Name      string // Unique name for the pod
	Namespace string // Kubernetes namespace
	Shell     string // Shell to use (bash, zsh, sh)
	Username  string // Username of the user (for compatibility)
	Image     string // Container image
}

// PodManager maintains backward compatibility
type PodManager struct {
	*CompatibilityLayer
}

// NewPodManager creates a new simplified client instance
func NewPodManager(clientset kubernetes.Interface, config *rest.Config) *PodManager {
	return &PodManager{
		CompatibilityLayer: &CompatibilityLayer{
			client: NewSimpleClient(clientset, config),
		},
	}
}

// CreateTerminalPod delegates to the simplified client
func (pm *PodManager) CreateTerminalPod(ctx context.Context, spec TerminalPodSpec) (*corev1.Pod, error) {
	return pm.client.CreateTerminalSession(ctx, spec.Name, spec.Namespace, spec.Shell, spec.Image)
}

// DeletePod delegates to the simplified client
func (pm *PodManager) DeletePod(ctx context.Context, name, namespace string) error {
	return pm.client.StopTerminalSession(ctx, name, namespace)
}

// GetPodStatus delegates to the simplified client
func (pm *PodManager) GetPodStatus(ctx context.Context, name, namespace string) (*corev1.PodStatus, error) {
	return pm.client.GetSessionStatus(ctx, name, namespace)
}

// ExecInPod delegates to the simplified client for command execution
func (pm *PodManager) ExecInPod(podName, namespace, containerName string, command []string) (remotecommand.Executor, error) {
	return pm.client.ttyExecutor.ExecuteCommand(podName, namespace, containerName, command)
}

// ExecInteractiveInPod delegates to the simplified client for TTY sessions
func (pm *PodManager) ExecInteractiveInPod(podName, namespace, containerName, shell string) (remotecommand.Executor, error) {
	return pm.client.StartTTYSession(podName, namespace, shell)
}

// VerifyShellAvailable is no longer needed with the simplified approach
// The shell verification happens during TTY session creation
func (pm *PodManager) VerifyShellAvailable(ctx context.Context, podName, namespace, containerName, shell string) error {
	// Simple validation of shell parameter
	validShells := map[string]bool{"bash": true, "zsh": true, "sh": true}
	if !validShells[shell] {
		return fmt.Errorf("unsupported shell: %s", shell)
	}
	return nil // Shell verification happens during TTY creation
}



