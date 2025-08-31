package k8s

import (
	"context"
	"fmt"
	"strings"
	"time"

	"terminal-backend/internal/logger"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// SimplePodManager handles basic Kubernetes pod operations
type SimplePodManager struct {
	clientset kubernetes.Interface
	config    *rest.Config
}

// SimplePodSpec defines the configuration for creating a terminal pod
type SimplePodSpec struct {
	Name      string
	Namespace string
	Shell     string
	Image     string
}

// NewSimplePodManager creates a new SimplePodManager instance
func NewSimplePodManager(clientset kubernetes.Interface, config *rest.Config) *SimplePodManager {
	return &SimplePodManager{
		clientset: clientset,
		config:    config,
	}
}

// CreateSimplePod creates a pod using pre-built terminal images
func (pm *SimplePodManager) CreateSimplePod(ctx context.Context, spec SimplePodSpec) (*corev1.Pod, error) {
	image := spec.Image
	if image == "" {
		// Default to Alpine for faster startup when no image is specified
		image = "hackterm/tty-alpine:latest"
		logger.Info("No image specified, defaulting to Alpine")
	}

	// Set shell environment based on requested shell
	shellEnv := "/bin/bash" // default fallback
	switch spec.Shell {
	case "sh":
		shellEnv = "/bin/sh"
	case "zsh":
		shellEnv = "/bin/zsh"
	case "bash":
		shellEnv = "/bin/bash"
	default:
		// For any unrecognized shell, default to bash for safety
		shellEnv = "/bin/bash"
		logger.Warn(fmt.Sprintf("Unrecognized shell '%s', defaulting to bash", spec.Shell))
	}

	logger.Info(fmt.Sprintf("Creating pod with shell: requested='%s', resolved='%s', image='%s'", spec.Shell, shellEnv, image))

	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      spec.Name,
			Namespace: spec.Namespace,
			Labels: map[string]string{
				"app":                    "hackterm-terminal",
				"type":                   "tty-session",
				"session":                spec.Name,
				"hackterm.io/session-id": spec.Name,
				"hackterm.io/component":  "terminal-pod",
				"hackterm.io/managed-by": "hackterm",
			},
		},
		Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyNever,

			// Use priority class for preemption behavior
			PriorityClassName: "hackterm-terminal-priority",

			// Security context - handle both custom and stock images
			SecurityContext: getSecurityContextForImage(image),

			Containers: []corev1.Container{
				func() corev1.Container {
					// Get dynamic configuration based on image type
					env, workingDir, securityContext := getContainerConfigForImage(image)

					// Add shell environment variable
					env = append(env, corev1.EnvVar{Name: "SHELL", Value: shellEnv})

					return corev1.Container{
						Name:            "terminal",
						Image:           image,
						ImagePullPolicy: corev1.PullAlways, // Force pull to ensure we get the latest image

						// Dynamic environment and configuration
						Env:             env,
						TTY:             true,
						Stdin:           true,
						SecurityContext: securityContext,
						WorkingDir:      workingDir,

						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{
								corev1.ResourceCPU:    resource.MustParse("100m"),
								corev1.ResourceMemory: resource.MustParse("128Mi"),
							},
							Limits: corev1.ResourceList{
								corev1.ResourceCPU:    resource.MustParse("500m"),
								corev1.ResourceMemory: resource.MustParse("256Mi"),
							},
						},
					}
				}(),
			},
		},
	}

	createdPod, err := pm.clientset.CoreV1().Pods(spec.Namespace).Create(ctx, pod, metav1.CreateOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to create pod: %w", err)
	}

	if err := pm.waitForPodRunning(ctx, spec.Name, spec.Namespace, 60*time.Second); err != nil {
		_ = pm.DeletePod(ctx, spec.Name, spec.Namespace)
		return nil, fmt.Errorf("pod failed to start: %w", err)
	}
	return createdPod, nil
}

func ptr[T any](v T) *T { return &v }

// DeletePod removes a pod from the cluster
func (pm *SimplePodManager) DeletePod(ctx context.Context, name, namespace string) error {
	deletePolicy := metav1.DeletePropagationForeground
	gracePeriod := int64(0)

	return pm.clientset.CoreV1().Pods(namespace).Delete(ctx, name, metav1.DeleteOptions{
		PropagationPolicy:  &deletePolicy,
		GracePeriodSeconds: &gracePeriod,
	})
}

// GetPodStatus returns the current status of a pod
func (pm *SimplePodManager) GetPodStatus(ctx context.Context, name, namespace string) (*corev1.PodStatus, error) {
	pod, err := pm.clientset.CoreV1().Pods(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to get pod: %v", err)
	}
	return &pod.Status, nil
}

// waitForPodRunning waits until a pod is running
func (pm *SimplePodManager) waitForPodRunning(ctx context.Context, name, namespace string, timeout time.Duration) error {
	timeoutCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-timeoutCtx.Done():
			return fmt.Errorf("timeout waiting for pod %s", name)

		case <-ticker.C:
			pod, err := pm.clientset.CoreV1().Pods(namespace).Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				continue
			}

			if pod.Status.Phase == corev1.PodFailed {
				return fmt.Errorf("pod failed: %s", pod.Status.Message)
			}

			if pod.Status.Phase == corev1.PodRunning {
				return nil
			}
		}
	}
}

// getSecurityContextForImage returns appropriate security context based on image type
func getSecurityContextForImage(image string) *corev1.PodSecurityContext {
	// Check if it's a custom hackterm image with pre-configured user
	if strings.HasPrefix(image, "hackterm/") {
		return &corev1.PodSecurityContext{
			RunAsNonRoot:   ptr(true),
			RunAsUser:      ptr(int64(1000)), // User created in custom image
			RunAsGroup:     ptr(int64(1000)),
			FSGroup:        ptr(int64(1000)),
			SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
		}
	}

	// For stock images, use root to avoid user setup issues
	return &corev1.PodSecurityContext{
		SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
	}
}

// getContainerConfigForImage returns container configuration based on image type
func getContainerConfigForImage(image string) ([]corev1.EnvVar, string, *corev1.SecurityContext) {
	if strings.HasPrefix(image, "hackterm/") {
		// Custom hackterm images with pre-configured user
		env := []corev1.EnvVar{
			{Name: "HOME", Value: "/home/user"},
			{Name: "USER", Value: "user"},
			{Name: "TERM", Value: "xterm-256color"},
			{Name: "LANG", Value: "en_US.UTF-8"},
		}
		workingDir := "/home/user"
		securityContext := &corev1.SecurityContext{
			RunAsUser:                ptr(int64(1000)),
			RunAsGroup:               ptr(int64(1000)),
			RunAsNonRoot:             ptr(true),
			AllowPrivilegeEscalation: ptr(true), // Allow for sudo usage
			ReadOnlyRootFilesystem:   ptr(false),
			Capabilities: &corev1.Capabilities{
				// Keep essential capabilities for sudo to work
				Add: []corev1.Capability{
					"SETUID", // Required for sudo user switching
					"SETGID", // Required for sudo group switching
				},
				Drop: []corev1.Capability{
					// Drop dangerous capabilities but keep what sudo needs
					"NET_ADMIN", "SYS_ADMIN", "SYS_PTRACE", "SYS_MODULE",
					"DAC_READ_SEARCH", "DAC_OVERRIDE", "FOWNER", "FSETID",
				},
			},
		}
		return env, workingDir, securityContext
	}

	// Stock images - use root for simplicity
	env := []corev1.EnvVar{
		{Name: "HOME", Value: "/root"},
		{Name: "USER", Value: "root"},
		{Name: "TERM", Value: "xterm-256color"},
		{Name: "LANG", Value: "en_US.UTF-8"},
	}
	workingDir := "/root"
	securityContext := &corev1.SecurityContext{
		AllowPrivilegeEscalation: ptr(false),
		ReadOnlyRootFilesystem:   ptr(false),
		Capabilities: &corev1.Capabilities{
			Drop: []corev1.Capability{"ALL"},
		},
	}
	return env, workingDir, securityContext
}
