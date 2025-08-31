package k8s

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// NamespaceManager handles per-session namespace isolation
type NamespaceManager struct {
	clientset kubernetes.Interface
}

// NewNamespaceManager creates a new namespace manager
func NewNamespaceManager(clientset kubernetes.Interface) *NamespaceManager {
	return &NamespaceManager{
		clientset: clientset,
	}
}

// CreateSessionNamespace creates an isolated namespace for a terminal session
func (nm *NamespaceManager) CreateSessionNamespace(ctx context.Context, sessionId, userId string) (string, error) {
	namespaceName := fmt.Sprintf("hackterm-session-%s", sessionId[:8])
	
	namespace := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: namespaceName,
			Labels: map[string]string{
				"hackterm.io/session-id":    sessionId,
				"hackterm.io/user-id":       userId,
				"hackterm.io/component":     "terminal-session",
				"hackterm.io/managed-by":    "hackterm",
			},
			Annotations: map[string]string{
				"hackterm.io/created-at": metav1.Now().Format("2006-01-02T15:04:05Z"),
				"hackterm.io/session":    sessionId,
			},
		},
	}

	_, err := nm.clientset.CoreV1().Namespaces().Create(ctx, namespace, metav1.CreateOptions{})
	if err != nil {
		return "", fmt.Errorf("failed to create session namespace: %w", err)
	}

	// Create resource quota for the namespace
	if err := nm.createResourceQuota(ctx, namespaceName, sessionId); err != nil {
		// Try to clean up namespace if quota creation fails
		nm.DeleteSessionNamespace(ctx, sessionId)
		return "", fmt.Errorf("failed to create resource quota: %w", err)
	}

	// Create network policy for isolation
	if err := nm.createNetworkPolicy(ctx, namespaceName, sessionId); err != nil {
		// Log error but don't fail - network policies might not be supported
		fmt.Printf("Warning: failed to create network policy for namespace %s: %v\n", namespaceName, err)
	}

	return namespaceName, nil
}

// DeleteSessionNamespace removes the session namespace and all its resources
func (nm *NamespaceManager) DeleteSessionNamespace(ctx context.Context, sessionId string) error {
	namespaceName := fmt.Sprintf("hackterm-session-%s", sessionId[:8])
	
	err := nm.clientset.CoreV1().Namespaces().Delete(ctx, namespaceName, metav1.DeleteOptions{
		PropagationPolicy: &[]metav1.DeletionPropagation{metav1.DeletePropagationForeground}[0],
	})
	
	if err != nil && !errors.IsNotFound(err) {
		return fmt.Errorf("failed to delete session namespace: %w", err)
	}
	
	return nil
}

// GetSessionNamespace returns the namespace name for a session
func (nm *NamespaceManager) GetSessionNamespace(sessionId string) string {
	return fmt.Sprintf("hackterm-session-%s", sessionId[:8])
}

// createResourceQuota creates resource limits for the session namespace
func (nm *NamespaceManager) createResourceQuota(ctx context.Context, namespaceName, sessionId string) error {
	quota := &corev1.ResourceQuota{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "hackterm-session-quota",
			Namespace: namespaceName,
			Labels: map[string]string{
				"hackterm.io/session-id": sessionId,
				"hackterm.io/component":  "resource-quota",
			},
		},
		Spec: corev1.ResourceQuotaSpec{
			Hard: corev1.ResourceList{
				// Pod limits
				corev1.ResourcePods: *resource.NewQuantity(1, resource.DecimalSI), // Only 1 pod per session
				
				// CPU and memory limits
				corev1.ResourceRequestsCPU:    *resource.NewMilliQuantity(500, resource.DecimalSI),  // 0.5 CPU
				corev1.ResourceLimitsCPU:      *resource.NewMilliQuantity(1000, resource.DecimalSI), // 1.0 CPU
				corev1.ResourceRequestsMemory: *resource.NewQuantity(256*1024*1024, resource.BinarySI), // 256Mi
				corev1.ResourceLimitsMemory:   *resource.NewQuantity(512*1024*1024, resource.BinarySI), // 512Mi
				
				// Storage limits
				corev1.ResourceRequestsStorage: *resource.NewQuantity(200*1024*1024, resource.BinarySI), // 200Mi
				
				// Other resource limits
				corev1.ResourcePersistentVolumeClaims: *resource.NewQuantity(0, resource.DecimalSI), // No PVCs
				corev1.ResourceServices:               *resource.NewQuantity(0, resource.DecimalSI), // No services
				corev1.ResourceSecrets:                *resource.NewQuantity(1, resource.DecimalSI), // Max 1 secret
				corev1.ResourceConfigMaps:             *resource.NewQuantity(1, resource.DecimalSI), // Max 1 configmap
			},
		},
	}

	_, err := nm.clientset.CoreV1().ResourceQuotas(namespaceName).Create(ctx, quota, metav1.CreateOptions{})
	return err
}

// createNetworkPolicy creates network isolation for the session
func (nm *NamespaceManager) createNetworkPolicy(ctx context.Context, namespaceName, sessionId string) error {
	// Note: This requires a CNI that supports NetworkPolicies (like Calico, Weave, etc.)
	
	// For now, we'll skip NetworkPolicy creation as it's optional and cluster-dependent
	// In production, you'd want to create a policy that:
	// 1. Denies all ingress by default
	// 2. Allows egress to specific destinations (DNS, package repos, etc.)
	// 3. Allows ingress only from the hackterm backend service
	
	return nil
}

// ListSessionNamespaces returns all active session namespaces
func (nm *NamespaceManager) ListSessionNamespaces(ctx context.Context) (*corev1.NamespaceList, error) {
	return nm.clientset.CoreV1().Namespaces().List(ctx, metav1.ListOptions{
		LabelSelector: "hackterm.io/component=terminal-session",
	})
}

// CleanupOrphanedNamespaces removes namespaces for sessions that no longer exist
func (nm *NamespaceManager) CleanupOrphanedNamespaces(ctx context.Context, activeSessions []string) error {
	namespaces, err := nm.ListSessionNamespaces(ctx)
	if err != nil {
		return fmt.Errorf("failed to list session namespaces: %w", err)
	}

	activeSessionMap := make(map[string]bool)
	for _, session := range activeSessions {
		activeSessionMap[session] = true
	}

	for _, ns := range namespaces.Items {
		sessionId, exists := ns.Labels["hackterm.io/session-id"]
		if !exists {
			continue
		}

		if !activeSessionMap[sessionId] {
			if err := nm.DeleteSessionNamespace(ctx, sessionId); err != nil {
				fmt.Printf("Warning: failed to cleanup orphaned namespace for session %s: %v\n", sessionId, err)
			}
		}
	}

	return nil
}