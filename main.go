package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"terminal-backend/internal/handlers"
	"terminal-backend/internal/k8s"
	"terminal-backend/internal/logger"
	"terminal-backend/internal/middleware"

	"github.com/gorilla/mux"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

func main() {
	logger.Info("🚀 Starting Terminal Backend Server...")

	// Initialize Kubernetes client with auto-setup fallback
	k8sClient, config, err := initializeK8sClientWithSetup()
	if err != nil {
		logger.Fatal("Failed to initialize Kubernetes client", err)
	}
	logger.Info("✅ Connected to Kubernetes cluster")
	k8sHealthy = true

	// Create terminal handler with k8s client
	terminalHandler := handlers.NewTerminalHandler(k8sClient, config)
	termHandler = terminalHandler // Store reference for metrics

	// Set up HTTP routes with middleware
	router := mux.NewRouter()
	
	// Apply global middleware
	router.Use(middleware.RequestIDMiddleware)
	router.Use(middleware.LoggingMiddleware)
	router.Use(middleware.RecoveryMiddleware)
	router.Use(middleware.SecurityMiddleware)
	router.Use(middleware.CORSMiddleware)
	
	// Health check and metrics endpoints
	router.HandleFunc("/health", healthCheckHandler).Methods("GET")
	router.HandleFunc("/metrics", metricsHandler).Methods("GET")
	
	// Terminal API endpoints with validation middleware
	apiRouter := router.PathPrefix("/api").Subrouter()
	apiRouter.Use(middleware.ValidationMiddleware)
	
	apiRouter.HandleFunc("/terminal/start", terminalHandler.StartTerminal).Methods("POST")
	apiRouter.HandleFunc("/terminal/{sessionId}/stop", terminalHandler.StopTerminal).Methods("POST")
	apiRouter.HandleFunc("/terminal/{sessionId}/status", terminalHandler.GetTerminalStatus).Methods("GET")
	

	// Create a custom handler that handles both router and WebSocket requests
	mainHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Handle WebSocket requests directly (bypass all middleware)
		if strings.HasPrefix(r.URL.Path, "/ws/") {
			fmt.Printf("DEBUG: WebSocket request received for path: %s\n", r.URL.Path)
			
			// Check if this is a terminal WebSocket request
			if !strings.HasPrefix(r.URL.Path, "/ws/terminal/") {
				fmt.Printf("DEBUG: Not a terminal WebSocket path\n")
				http.NotFound(w, r)
				return
			}
			
			// Extract session ID from path
			sessionID := strings.TrimPrefix(r.URL.Path, "/ws/terminal/")
			sessionID = strings.TrimSuffix(sessionID, "/") // Remove trailing slash if present
			
			fmt.Printf("DEBUG: Extracted session ID: '%s'\n", sessionID)
			
			if sessionID == "" {
				fmt.Printf("DEBUG: Empty session ID\n")
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte("Session ID required"))
				return
			}
			
			// Set session ID in request context for handler
			vars := map[string]string{"sessionId": sessionID}
			ctx := context.WithValue(r.Context(), "vars", vars)
			r = r.WithContext(ctx)
			
			fmt.Printf("DEBUG: Calling WebSocket handler for session: %s\n", sessionID)
			terminalHandler.TerminalWebSocket(w, r)
			return
		}
		
		// For all other requests, use the router
		router.ServeHTTP(w, r)
	})

	// Create HTTP server with proper timeouts
	server := &http.Server{
		Addr:           getServerAddr(),
		Handler:        mainHandler,
		ReadTimeout:    30 * time.Second,
		WriteTimeout:   30 * time.Second,
		IdleTimeout:    60 * time.Second,
		MaxHeaderBytes: 1 << 20, // 1 MB
	}

	// Handle graceful shutdown
	go func() {
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
		<-sigChan

		logger.Info("🛑 Shutting down server...")
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		
		// Stop accepting new connections
		if err := server.Shutdown(ctx); err != nil {
			logger.Error("Server shutdown error", err)
		}
	}()

	// Start server
	logger.Info(fmt.Sprintf("🌐 Server starting on %s", server.Addr))
	logger.Info("📋 Available endpoints:")
	logger.Info("   GET  /health - Health check")
	logger.Info("   GET  /metrics - Metrics")
	logger.Info("   POST /api/terminal/start - Start new terminal")
	logger.Info("   POST /api/terminal/{id}/stop - Stop terminal")
	logger.Info("   GET  /api/terminal/{id}/status - Get status")
	logger.Info("   WS   /ws/terminal/{id} - Terminal WebSocket")
	logger.Info("")
	logger.Info("💡 Environment: " + getEnvironment())
	
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Fatal("Server failed to start", err)
	}
	
	logger.Info("✅ Server stopped gracefully")
}

// initializeK8sClientWithSetup creates Kubernetes client with VPS auto-setup fallback
func initializeK8sClientWithSetup() (*kubernetes.Clientset, *rest.Config, error) {
	// First try standard initialization
	clientset, config, err := initializeK8sClient()
	if err == nil {
		return clientset, config, nil
	}
	
	logger.Warn("Standard Kubernetes connection failed - checking for VPS auto-setup option")
	
	// Check if we're in VPS mode and should attempt auto-setup
	if shouldAttemptVPSSetup() {
		vpsSetup := k8s.NewVPSKubernetesSetup()
		
		// Prompt user for confirmation (only in interactive mode)
		if isInteractiveMode() {
			proceed, promptErr := vpsSetup.PromptUserForSetup()
			if promptErr != nil {
				return nil, nil, fmt.Errorf("failed to get user confirmation: %v", promptErr)
			}
			if !proceed {
				return nil, nil, fmt.Errorf("kubernetes setup declined by user")
			}
		}
		
		// Attempt VPS setup
		logger.Info("🔧 Attempting automated Kubernetes setup...")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		
		if setupErr := vpsSetup.SetupKubernetesOnVPS(ctx); setupErr != nil {
			logger.Error("VPS Kubernetes setup failed", setupErr)
			return nil, nil, fmt.Errorf("kubernetes setup failed: %v, original error: %v", setupErr, err)
		}
		
		// Retry initialization after setup
		logger.Info("🔄 Retrying Kubernetes connection after setup...")
		time.Sleep(5 * time.Second) // Give K8s time to stabilize
		
		clientset, config, retryErr := initializeK8sClient()
		if retryErr != nil {
			return nil, nil, fmt.Errorf("kubernetes connection still failed after setup: %v", retryErr)
		}
		
		logger.Info("🎉 Kubernetes setup and connection successful!")
		return clientset, config, nil
	}
	
	return nil, nil, err
}

// initializeK8sClient creates and tests the Kubernetes client connection
func initializeK8sClient() (*kubernetes.Clientset, *rest.Config, error) {
	var config *rest.Config
	var err error
	
	// Try in-cluster config first (for containerized deployments)
	config, err = rest.InClusterConfig()
	if err != nil {
		// Try multiple kubeconfig locations
		kubeconfigPaths := []string{
			"/etc/rancher/k3s/k3s.yaml",  // K3s default location
			clientcmd.NewDefaultClientConfigLoadingRules().GetDefaultFilename(), // ~/.kube/config
			"/root/.kube/config", // Root user config
		}
		
		var configErr error
		for _, path := range kubeconfigPaths {
			if _, statErr := os.Stat(path); statErr == nil {
				config, configErr = clientcmd.BuildConfigFromFlags("", path)
				if configErr == nil {
					logger.Info(fmt.Sprintf("Using kubeconfig from: %s", path))
					break
				}
			}
		}
		
		if config == nil {
			return nil, nil, fmt.Errorf("failed to load kubernetes config from any location: %v", configErr)
		}
	}

	// Set production-ready timeouts
	config.Timeout = 30 * time.Second
	config.QPS = 50
	config.Burst = 100

	// Create Kubernetes client
	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create kubernetes client: %v", err)
	}

	// Test the connection by listing namespaces
	_, err = k8s.TestConnection(clientset)
	if err != nil {
		return nil, nil, fmt.Errorf("kubernetes connection test failed: %v", err)
	}

	return clientset, config, nil
}

// shouldAttemptVPSSetup determines if we should attempt VPS setup
func shouldAttemptVPSSetup() bool {
	// Check environment variable
	if os.Getenv("HACKTERM_AUTO_SETUP") == "true" {
		return true
	}
	
	// Check if we're likely on a VPS (production environment)
	env := getEnvironment()
	return env == "production"
}

// isInteractiveMode checks if we can interact with user
func isInteractiveMode() bool {
	// Don't prompt in non-interactive environments
	if os.Getenv("HACKTERM_NON_INTERACTIVE") == "true" {
		return false
	}
	
	// Check if we have a TTY
	stat, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	
	return (stat.Mode() & os.ModeCharDevice) != 0
}

// Configuration helper functions
func getServerAddr() string {
	// Check for full server address first (e.g. ":10128" or "0.0.0.0:10128")
	if addr := os.Getenv("SERVER_ADDR"); addr != "" {
		return addr
	}
	
	// Check for just port number (for backward compatibility)
	if port := os.Getenv("PORT"); port != "" {
		return ":" + port
	}
	
	// Default based on environment
	env := getEnvironment()
	if env == "production" {
		return ":10128" // Production VPS port
	}
	return ":8080" // Development port
}

func getEnvironment() string {
	if env := os.Getenv("GO_ENV"); env != "" {
		return env
	}
	return "development"
}

// healthCheckHandler provides a comprehensive health check endpoint
func healthCheckHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	
	health := map[string]interface{}{
		"status":    "healthy",
		"service":   "terminal-backend",
		"version":   "1.0.0",
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"uptime":    time.Since(startTime).String(),
		"environment": getEnvironment(),
	}
	
	// Check Kubernetes connectivity
	// This is a simple check - in production you might want to verify specific permissions
	if k8sHealthy {
		health["kubernetes"] = "connected"
	} else {
		health["kubernetes"] = "disconnected"
		health["status"] = "degraded"
	}
	
	statusCode := http.StatusOK
	if health["status"] == "degraded" {
		statusCode = http.StatusServiceUnavailable
	}
	
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(health)
}

// metricsHandler provides basic metrics endpoint
func metricsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	
	metrics := map[string]interface{}{
		"active_sessions": getActiveSessionCount(),
		"total_sessions":  getTotalSessionCount(),
		"uptime_seconds":  time.Since(startTime).Seconds(),
		"memory_usage":    getMemoryUsage(),
	}
	
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(metrics)
}

// Global variables for health checking
var (
	startTime   = time.Now()
	k8sHealthy  = false
	termHandler *handlers.TerminalHandler // Will store reference for metrics
)

// Helper functions for metrics
func getActiveSessionCount() int {
	if termHandler != nil {
		return termHandler.GetActiveSessionCount()
	}
	return 0
}

func getTotalSessionCount() int {
	if termHandler != nil {
		return termHandler.GetTotalSessionCount()
	}
	return 0
}

func getMemoryUsage() map[string]interface{} {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	
	return map[string]interface{}{
		"alloc_mb":      bytesToMB(m.Alloc),
		"sys_mb":        bytesToMB(m.Sys),
		"gc_cycles":     m.NumGC,
		"goroutines":    runtime.NumGoroutine(),
	}
}

func bytesToMB(b uint64) float64 {
	return float64(b) / 1024 / 1024
}