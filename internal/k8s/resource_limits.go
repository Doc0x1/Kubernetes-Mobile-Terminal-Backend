package k8s

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"terminal-backend/internal/logger"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// ResourceLimits defines resource constraints for terminal pods
type ResourceLimits struct {
	CPULimit      string
	MemoryLimit   string
	CPURequest    string
	MemoryRequest string
	MaxPods       int
	PodTimeout    time.Duration
}

// DefaultResourceLimits returns production-safe resource limits
func DefaultResourceLimits() ResourceLimits {
	return ResourceLimits{
		CPULimit:      getEnvOrDefault("HACKTERM_CPU_LIMIT", "500m"),
		MemoryLimit:   getEnvOrDefault("HACKTERM_MEMORY_LIMIT", "512Mi"),
		CPURequest:    getEnvOrDefault("HACKTERM_CPU_REQUEST", "100m"),
		MemoryRequest: getEnvOrDefault("HACKTERM_MEMORY_REQUEST", "128Mi"),
		MaxPods:       getEnvOrDefaultInt("HACKTERM_MAX_PODS", 10),
		PodTimeout:    getEnvOrDefaultDuration("HACKTERM_POD_TIMEOUT", 30*time.Minute),
	}
}

// ApplyResourceLimits applies resource constraints to a pod spec
func (rl *ResourceLimits) ApplyResourceLimits(podSpec *corev1.Pod) error {
	if len(podSpec.Spec.Containers) == 0 {
		return fmt.Errorf("no containers in pod spec")
	}

	container := &podSpec.Spec.Containers[0]

	// Parse resource quantities
	cpuLimit, err := resource.ParseQuantity(rl.CPULimit)
	if err != nil {
		return fmt.Errorf("invalid CPU limit: %v", err)
	}

	memoryLimit, err := resource.ParseQuantity(rl.MemoryLimit)
	if err != nil {
		return fmt.Errorf("invalid memory limit: %v", err)
	}

	cpuRequest, err := resource.ParseQuantity(rl.CPURequest)
	if err != nil {
		return fmt.Errorf("invalid CPU request: %v", err)
	}

	memoryRequest, err := resource.ParseQuantity(rl.MemoryRequest)
	if err != nil {
		return fmt.Errorf("invalid memory request: %v", err)
	}

	// Apply resource constraints
	container.Resources = corev1.ResourceRequirements{
		Limits: corev1.ResourceList{
			corev1.ResourceCPU:    cpuLimit,
			corev1.ResourceMemory: memoryLimit,
		},
		Requests: corev1.ResourceList{
			corev1.ResourceCPU:    cpuRequest,
			corev1.ResourceMemory: memoryRequest,
		},
	}

	// Add security context
	podSpec.Spec.SecurityContext = &corev1.PodSecurityContext{
		RunAsNonRoot: &[]bool{false}[0], // Allow root for terminal access
		FSGroup:      &[]int64{1000}[0],
	}

	container.SecurityContext = &corev1.SecurityContext{
		AllowPrivilegeEscalation: &[]bool{false}[0],
		Capabilities: &corev1.Capabilities{
			Drop: []corev1.Capability{"ALL"},
			Add:  []corev1.Capability{"CHOWN", "SETUID", "SETGID"}, // Minimal caps for terminal
		},
		ReadOnlyRootFilesystem: &[]bool{false}[0], // Allow writes for terminal
		RunAsUser:              &[]int64{0}[0],    // Run as root for terminal access
	}

	// Add pod timeout
	if rl.PodTimeout > 0 {
		activeDeadlineSeconds := int64(rl.PodTimeout.Seconds())
		podSpec.Spec.ActiveDeadlineSeconds = &activeDeadlineSeconds
	}

	// Add restart policy
	podSpec.Spec.RestartPolicy = corev1.RestartPolicyNever

	// Add tolerations for node issues
	podSpec.Spec.Tolerations = []corev1.Toleration{
		{
			Key:      "node.kubernetes.io/not-ready",
			Operator: corev1.TolerationOpExists,
			Effect:   corev1.TaintEffectNoExecute,
			TolerationSeconds: &[]int64{10}[0],
		},
		{
			Key:      "node.kubernetes.io/unreachable",
			Operator: corev1.TolerationOpExists,
			Effect:   corev1.TaintEffectNoExecute,
			TolerationSeconds: &[]int64{10}[0],
		},
	}

	logger.Info(fmt.Sprintf("Applied resource limits - CPU: %s/%s, Memory: %s/%s", 
		rl.CPURequest, rl.CPULimit, rl.MemoryRequest, rl.MemoryLimit))

	return nil
}

// CleanupExpiredPods removes pods that have exceeded their lifetime
func (rl *ResourceLimits) CleanupExpiredPods(ctx context.Context, clientset kubernetes.Interface, namespace string) error {
	pods, err := clientset.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{
		LabelSelector: "app=hackterm-terminal",
	})
	if err != nil {
		return fmt.Errorf("failed to list pods: %v", err)
	}

	now := time.Now()
	var cleanedCount int

	for _, pod := range pods.Items {
		// Check if pod has exceeded timeout
		if pod.Status.StartTime != nil {
			podAge := now.Sub(pod.Status.StartTime.Time)
			if podAge > rl.PodTimeout {
				logger.Info(fmt.Sprintf("Cleaning up expired pod: %s (age: %s)", pod.Name, podAge))
				
				err := clientset.CoreV1().Pods(namespace).Delete(ctx, pod.Name, metav1.DeleteOptions{
					GracePeriodSeconds: &[]int64{5}[0],
				})
				if err != nil {
					logger.Error(fmt.Sprintf("Failed to delete expired pod %s", pod.Name), err)
				} else {
					cleanedCount++
				}
			}
		}

		// Also clean up failed/succeeded pods
		if pod.Status.Phase == corev1.PodFailed || pod.Status.Phase == corev1.PodSucceeded {
			logger.Info(fmt.Sprintf("Cleaning up completed pod: %s (status: %s)", pod.Name, pod.Status.Phase))
			
			err := clientset.CoreV1().Pods(namespace).Delete(ctx, pod.Name, metav1.DeleteOptions{
				GracePeriodSeconds: &[]int64{0}[0],
			})
			if err != nil {
				logger.Error(fmt.Sprintf("Failed to delete completed pod %s", pod.Name), err)
			} else {
				cleanedCount++
			}
		}
	}

	if cleanedCount > 0 {
		logger.Info(fmt.Sprintf("Cleaned up %d expired/completed pods", cleanedCount))
	}

	return nil
}

// CheckResourceQuota ensures we don't exceed pod limits
func (rl *ResourceLimits) CheckResourceQuota(ctx context.Context, clientset kubernetes.Interface, namespace string) error {
	pods, err := clientset.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{
		LabelSelector: "app=hackterm-terminal",
		FieldSelector: "status.phase!=Failed,status.phase!=Succeeded",
	})
	if err != nil {
		return fmt.Errorf("failed to list active pods: %v", err)
	}

	activePods := len(pods.Items)
	if activePods >= rl.MaxPods {
		return fmt.Errorf("maximum pod limit reached (%d/%d)", activePods, rl.MaxPods)
	}

	logger.Info(fmt.Sprintf("Resource quota check passed: %d/%d pods active", activePods, rl.MaxPods))
	return nil
}

// Helper functions

func getEnvOrDefault(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvOrDefaultInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if intValue, err := strconv.Atoi(value); err == nil {
			return intValue
		}
	}
	return defaultValue
}

func getEnvOrDefaultDuration(key string, defaultValue time.Duration) time.Duration {
	if value := os.Getenv(key); value != "" {
		if duration, err := time.ParseDuration(value); err == nil {
			return duration
		}
	}
	return defaultValue
}