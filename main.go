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

	// Initialize Kubernetes client
	k8sClient, config, err := initializeK8sClient()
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

// initializeK8sClient creates and tests the Kubernetes client connection
func initializeK8sClient() (*kubernetes.Clientset, *rest.Config, error) {
	// Try to load kubeconfig from default location
	// This will work with Docker Desktop's built-in Kubernetes
	kubeconfig := clientcmd.NewDefaultClientConfigLoadingRules().GetDefaultFilename()
	
	config, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	if err != nil {
		return nil, nil, err
	}

	// Create Kubernetes client
	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, nil, err
	}

	// Test the connection by listing namespaces
	_, err = k8s.TestConnection(clientset)
	if err != nil {
		return nil, nil, err
	}

	return clientset, config, nil
}

// Configuration helper functions
func getServerAddr() string {
	if addr := os.Getenv("SERVER_ADDR"); addr != "" {
		return addr
	}
	return ":8080"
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