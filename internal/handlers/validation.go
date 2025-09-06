package handlers

import (
	"fmt"
	"strings"
	"time"
)

// validateStartTerminalRequest validates the start terminal request
func (th *TerminalHandler) validateStartTerminalRequest(req *StartTerminalRequest) error {
	// Validate shell
	validShells := map[string]bool{
		"bash": true,
		"zsh":  true,
		"sh":   true,
	}
	
	if req.Shell == "" {
		req.Shell = "sh" // Default to sh which is available in Alpine
	}
	
	if !validShells[req.Shell] {
		return fmt.Errorf("invalid shell '%s'. Supported shells: bash, zsh, sh", req.Shell)
	}

	// Validate and set image based on shell
	if req.Image == "" {
		req.Image = getImageForShell(req.Shell)
		// Add logging to see which image is selected
		fmt.Printf("DEBUG: Selected image for shell '%s': %s\n", req.Shell, req.Image)
	}
	
	// Basic image validation (could be enhanced)
	if strings.Contains(req.Image, "..") || strings.Contains(req.Image, "/") && !isValidImageName(req.Image) {
		return fmt.Errorf("invalid image name '%s'", req.Image)
	}

	// Validate namespace
	if req.Namespace == "" {
		req.Namespace = "hackterm" // HackTerm dedicated namespace
	}
	
	if !isValidK8sName(req.Namespace) {
		return fmt.Errorf("invalid namespace '%s'", req.Namespace)
	}

	// Validate user info - create default if not provided
	if req.UserInfo == nil {
		req.UserInfo = &UserInfo{
			UserID:   fmt.Sprintf("auto-user-%d", time.Now().Unix()),
			Username: "developer",
		}
	}
	
	if req.UserInfo.UserID == "" {
		req.UserInfo.UserID = fmt.Sprintf("auto-user-%d", time.Now().Unix())
	}

	return nil
}

// validateSessionID validates session ID format
func validateSessionID(sessionID string) error {
	if sessionID == "" {
		return fmt.Errorf("session ID is required")
	}
	
	if len(sessionID) < 10 {
		return fmt.Errorf("invalid session ID format")
	}
	
	return nil
}

// Helper functions for validation

// getImageForShell returns the appropriate Docker image based on the requested shell
func getImageForShell(shell string) string {
	switch shell {
	case "zsh":
		// Use custom Debian image with zsh pre-installed
		return "hackterm/tty-debian:latest"
	case "bash":
		// Use custom Alpine image with bash pre-installed  
		return "hackterm/tty-alpine:latest"
	case "sh":
		// Use custom Alpine image with sh
		return "hackterm/tty-alpine:latest"
	default:
		// Default to custom Alpine image
		return "hackterm/tty-alpine:latest"
	}
}

func isValidImageName(image string) bool {
	// Basic validation for container image names
	// Updated to include our custom terminal images
	allowedImages := map[string]bool{
		// Custom terminal images
		"hackterm/tty-alpine:latest": true,
		"hackterm/tty-debian:latest": true,
		
		// Legacy support (for backwards compatibility)
		"alpine:3.20":   true,
		"ubuntu:22.04":  true,
		"ubuntu:20.04":  true,
		"alpine:latest": true,
		"debian:12":     true,
	}
	
	return allowedImages[image]
}

func isValidK8sName(name string) bool {
	if len(name) == 0 || len(name) > 253 {
		return false
	}
	
	// Basic Kubernetes name validation
	for _, char := range name {
		if !((char >= 'a' && char <= 'z') || 
			 (char >= '0' && char <= '9') || 
			 char == '-' || char == '.') {
			return false
		}
	}
	
	return true
}