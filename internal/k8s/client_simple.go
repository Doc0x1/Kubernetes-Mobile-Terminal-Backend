package k8s

import (
	"context"
	"fmt"
	"time"

	"terminal-backend/internal/logger"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
)

// SimpleClient provides a clean interface for terminal operations
type SimpleClient struct {
	podManager *SimplePodManager
	ttyExecutor *TTYExecutor
}

// NewSimpleClient creates a simplified Kubernetes client for terminal operations
func NewSimpleClient(clientset kubernetes.Interface, config *rest.Config) *SimpleClient {
	return &SimpleClient{
		podManager:  NewSimplePodManager(clientset, config),
		ttyExecutor: NewTTYExecutor(clientset, config),
	}
}

// CreateTerminalSession creates a new terminal pod and returns it when ready
func (sc *SimpleClient) CreateTerminalSession(ctx context.Context, sessionId, namespace, shell, image string) (*corev1.Pod, error) {
	logger.Info(fmt.Sprintf("Creating terminal session - ID: %s, Shell: %s, Image: %s", sessionId, shell, image))
	
	spec := SimplePodSpec{
		Name:      sessionId,
		Namespace: namespace,
		Shell:     shell,
		Image:     image, // Use the specified image from the frontend
	}

	pod, err := sc.podManager.CreateSimplePod(ctx, spec)
	if err != nil {
		return nil, fmt.Errorf("failed to create terminal session: %v", err)
	}

	// Give the startup script a moment to install shells
	time.Sleep(5 * time.Second)

	return pod, nil
}

// StartTTYSession begins an interactive TTY session with the pod
func (sc *SimpleClient) StartTTYSession(podName, namespace, shell string) (remotecommand.Executor, error) {
	return sc.ttyExecutor.CreateInteractiveSession(podName, namespace, "terminal", shell)
}

// StopTerminalSession cleans up the pod
func (sc *SimpleClient) StopTerminalSession(ctx context.Context, podName, namespace string) error {
	return sc.podManager.DeletePod(ctx, podName, namespace)
}

// GetSessionStatus returns the current status of a terminal session
func (sc *SimpleClient) GetSessionStatus(ctx context.Context, podName, namespace string) (*corev1.PodStatus, error) {
	return sc.podManager.GetPodStatus(ctx, podName, namespace)
}