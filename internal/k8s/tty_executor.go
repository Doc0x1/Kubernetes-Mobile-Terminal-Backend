package k8s

import (
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
)

// TTYExecutor handles TTY command execution in pods
type TTYExecutor struct {
	clientset kubernetes.Interface
	config    *rest.Config
}

// NewTTYExecutor creates a new TTY executor
func NewTTYExecutor(clientset kubernetes.Interface, config *rest.Config) *TTYExecutor {
	return &TTYExecutor{
		clientset: clientset,
		config:    config,
	}
}

// CreateInteractiveSession creates a TTY session for the specified shell
func (te *TTYExecutor) CreateInteractiveSession(podName, namespace, containerName, shell string) (remotecommand.Executor, error) {
	req := te.clientset.CoreV1().RESTClient().Post().
		Resource("pods").
		Name(podName).
		Namespace(namespace).
		SubResource("exec").
		Param("container", containerName)

	// Simple TTY command - try user first, fallback to root
	command := []string{
		"/bin/sh", "-c", 
		fmt.Sprintf("su - user -c '%s' 2>/dev/null || %s", shell, shell),
	}

	req.VersionedParams(&corev1.PodExecOptions{
		Container: containerName,
		Command:   command,
		Stdin:     true,
		Stdout:    true, 
		Stderr:    true,
		TTY:       true,
	}, scheme.ParameterCodec)

	executor, err := remotecommand.NewSPDYExecutor(te.config, "POST", req.URL())
	if err != nil {
		return nil, fmt.Errorf("failed to create TTY executor: %v", err)
	}

	return executor, nil
}

// ExecuteCommand runs a one-off command (no TTY)
func (te *TTYExecutor) ExecuteCommand(podName, namespace, containerName string, command []string) (remotecommand.Executor, error) {
	req := te.clientset.CoreV1().RESTClient().Post().
		Resource("pods").
		Name(podName).
		Namespace(namespace).
		SubResource("exec").
		Param("container", containerName)

	req.VersionedParams(&corev1.PodExecOptions{
		Container: containerName,
		Command:   command,
		Stdin:     false,
		Stdout:    true,
		Stderr:    true,
		TTY:       false,
	}, scheme.ParameterCodec)

	executor, err := remotecommand.NewSPDYExecutor(te.config, "POST", req.URL())
	if err != nil {
		return nil, fmt.Errorf("failed to create command executor: %v", err)
	}

	return executor, nil
}