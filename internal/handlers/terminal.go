package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"terminal-backend/internal/k8s"
	"terminal-backend/internal/logger"
	"terminal-backend/internal/middleware"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// TerminalHandler handles all terminal-related HTTP requests
type TerminalHandler struct {
	k8sClient      kubernetes.Interface
	config         *rest.Config
	podManager     *k8s.PodManager
	upgrader       websocket.Upgrader
	sessions       map[string]*TerminalSession
	mutex          sync.RWMutex
	totalSessions  int
	sessionMetrics map[string]*SessionMetrics
}

// TerminalSession represents an active terminal session
type TerminalSession struct {
	ID        string
	PodName   string
	Namespace string
	Shell     string
	UserInfo  *UserInfo
	StartTime time.Time
	Context   context.Context
	Cancel    context.CancelFunc
}

// SessionMetrics tracks metrics for a terminal session
type SessionMetrics struct {
	SessionID     string
	StartTime     time.Time
	EndTime       *time.Time
	CommandCount  int
	BytesReceived int64
	BytesSent     int64
	LastActivity  time.Time
}

// Request/Response types for API endpoints
type StartTerminalRequest struct {
	Shell     string    `json:"shell,omitempty"`
	Image     string    `json:"image,omitempty"`
	Namespace string    `json:"namespace,omitempty"`
	UserInfo  *UserInfo `json:"userInfo,omitempty"`
}

// UserInfo contains metadata about the end user for logging
type UserInfo struct {
	UserID    string `json:"userId"`
	Username  string `json:"username,omitempty"`
	Email     string `json:"email,omitempty"`
	DeviceID  string `json:"deviceId,omitempty"`
	IPAddress string `json:"ipAddress,omitempty"`
	UserAgent string `json:"userAgent,omitempty"`
}

type StartTerminalResponse struct {
	SessionID string `json:"sessionId"`
	PodName   string `json:"podName"`
	Status    string `json:"status"`
	Message   string `json:"message,omitempty"`
}

type TerminalStatusResponse struct {
	SessionID string `json:"sessionId"`
	PodName   string `json:"podName"`
	Status    string `json:"status"`
	Shell     string `json:"shell"`
	Namespace string `json:"namespace"`
}

// NewTerminalHandler creates a new terminal handler instance
func NewTerminalHandler(k8sClient kubernetes.Interface, config *rest.Config) *TerminalHandler {
	return &TerminalHandler{
		k8sClient:      k8sClient,
		config:         config,
		podManager:     k8s.NewPodManager(k8sClient, config),
		sessions:       make(map[string]*TerminalSession),
		sessionMetrics: make(map[string]*SessionMetrics),
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				// Production-safe WebSocket origin checking
				origin := r.Header.Get("Origin")
				return isAllowedWebSocketOrigin(origin)
			},
		},
	}
}

// GetActiveSessionCount returns the number of active terminal sessions
func (th *TerminalHandler) GetActiveSessionCount() int {
	th.mutex.RLock()
	defer th.mutex.RUnlock()
	return len(th.sessions)
}

// GetTotalSessionCount returns the total number of sessions created
func (th *TerminalHandler) GetTotalSessionCount() int {
	th.mutex.RLock()
	defer th.mutex.RUnlock()
	return th.totalSessions
}

// StartTerminal handles POST /api/terminal/start
func (th *TerminalHandler) StartTerminal(w http.ResponseWriter, r *http.Request) {
	startTime := time.Now()
	userIP := middleware.GetUserIP(r)
	userAgent := r.Header.Get("User-Agent")

	logger.Info("Received request to start terminal")

	var req StartTerminalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		logger.Error("Invalid request body", err)
		http.Error(w, "Invalid JSON body", http.StatusBadRequest)
		return
	}

	// Validate request
	if err := th.validateStartTerminalRequest(&req); err != nil {
		logger.Error("Invalid terminal request", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Enhance user info with request metadata
	if req.UserInfo == nil {
		req.UserInfo = &UserInfo{}
	}
	if req.UserInfo.IPAddress == "" {
		req.UserInfo.IPAddress = userIP
	}
	if req.UserInfo.UserAgent == "" {
		req.UserInfo.UserAgent = userAgent
	}

	// Generate session ID and pod name
	sessionID := uuid.New().String()
	podName := fmt.Sprintf("terminal-%s", sessionID[:8])

	logger.SessionStart(sessionID, req.UserInfo.UserID, req.Shell, req.Image, userIP, userAgent)

	// Create context for this session
	ctx, cancel := context.WithCancel(context.Background())

	// Create pod specification
	podSpec := k8s.TerminalPodSpec{
		Name:      podName,
		Namespace: req.Namespace,
		Shell:     req.Shell,
		Image:     req.Image,
	}

	// Create the terminal pod
	pod, err := th.podManager.CreateTerminalPod(ctx, podSpec)
	if err != nil {
		cancel()
		duration := time.Since(startTime)
		logger.PodOperation(sessionID, podName, req.Namespace, "create", duration, err)
		http.Error(w, fmt.Sprintf("Failed to create terminal: %v", err), http.StatusInternalServerError)
		return
	}

	// Log successful pod creation
	podCreateDuration := time.Since(startTime)
	logger.PodOperation(sessionID, podName, req.Namespace, "create", podCreateDuration, nil)

	// Create session object
	session := &TerminalSession{
		ID:        sessionID,
		PodName:   podName,
		Namespace: req.Namespace,
		Shell:     req.Shell,
		UserInfo:  req.UserInfo,
		StartTime: startTime,
		Context:   ctx,
		Cancel:    cancel,
	}

	// Create session metrics
	metrics := &SessionMetrics{
		SessionID:     sessionID,
		StartTime:     startTime,
		CommandCount:  0,
		BytesReceived: 0,
		BytesSent:     0,
		LastActivity:  startTime,
	}

	// Store session and metrics
	th.mutex.Lock()
	th.sessions[sessionID] = session
	th.sessionMetrics[sessionID] = metrics
	th.totalSessions++
	th.mutex.Unlock()

	logger.Info("Successfully created terminal session")

	response := StartTerminalResponse{
		SessionID: sessionID,
		PodName:   podName,
		Status:    string(pod.Status.Phase),
		Message:   "Terminal session started successfully",
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// StopTerminal handles POST /api/terminal/{sessionId}/stop
func (th *TerminalHandler) StopTerminal(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	sessionID := vars["sessionId"]

	// Validate session ID
	if err := validateSessionID(sessionID); err != nil {
		logger.Error("Invalid session ID", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	logger.Info("Received request to stop terminal session")

	// Find and remove session
	th.mutex.Lock()
	session, exists := th.sessions[sessionID]
	metrics, metricsExist := th.sessionMetrics[sessionID]
	if !exists {
		th.mutex.Unlock()
		logger.Warn("Session not found")
		http.Error(w, "Session not found", http.StatusNotFound)
		return
	}
	delete(th.sessions, sessionID)
	if metricsExist {
		now := time.Now()
		metrics.EndTime = &now
		// Keep metrics for a while for reporting, but in production you might want to persist these
	}
	th.mutex.Unlock()

	// Cancel session context
	session.Cancel()

	// Delete the pod
	deleteStartTime := time.Now()
	err := th.podManager.DeletePod(context.Background(), session.PodName, session.Namespace)
	deleteDuration := time.Since(deleteStartTime)

	if err != nil {
		logger.PodOperation(sessionID, session.PodName, session.Namespace, "delete", deleteDuration, err)
		logger.Warn("Failed to delete pod (session still stopped)")
	} else {
		logger.PodOperation(sessionID, session.PodName, session.Namespace, "delete", deleteDuration, nil)
	}

	// Log session end with metrics
	totalDuration := time.Since(session.StartTime)
	logger.SessionEnd(sessionID, session.UserInfo.UserID, totalDuration)

	logger.Info("Successfully stopped terminal session")

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status":  "stopped",
		"message": "Terminal session stopped successfully",
	})
}

// GetTerminalStatus handles GET /api/terminal/{sessionId}/status
func (th *TerminalHandler) GetTerminalStatus(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	sessionID := vars["sessionId"]

	th.mutex.RLock()
	session, exists := th.sessions[sessionID]
	th.mutex.RUnlock()

	if !exists {
		http.Error(w, "Session not found", http.StatusNotFound)
		return
	}

	podStatus, err := th.podManager.GetPodStatus(context.Background(), session.PodName, session.Namespace)
	if err != nil {
		logger.Error("Failed to get pod status", err)
		http.Error(w, fmt.Sprintf("Failed to get pod status: %v", err), http.StatusInternalServerError)
		return
	}

	response := TerminalStatusResponse{
		SessionID: sessionID,
		PodName:   session.PodName,
		Status:    string(podStatus.Phase),
		Shell:     session.Shell,
		Namespace: session.Namespace,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// TerminalWebSocket handles WebSocket connections for terminal I/O using the new bridge
func (th *TerminalHandler) TerminalWebSocket(w http.ResponseWriter, r *http.Request) {
	// Get session ID from context (set by the wrapper function)
	vars, ok := r.Context().Value("vars").(map[string]string)
	if !ok {
		http.Error(w, "Invalid request context", http.StatusBadRequest)
		return
	}
	sessionID := vars["sessionId"]

	// Check if session exists
	th.mutex.RLock()
	session, exists := th.sessions[sessionID]
	th.mutex.RUnlock()

	if !exists {
		http.Error(w, "Session not found", http.StatusNotFound)
		return
	}

	// Create a new terminal bridge instance
	bridge := NewTerminalBridge(th.k8sClient, th.config)

	// Add session parameters to the request URL for the bridge
	q := r.URL.Query()
	q.Set("ns", session.Namespace)
	q.Set("pod", session.PodName)
	q.Set("c", "terminal")
	q.Set("shell", session.Shell) // Use the shell from session configuration
	q.Set("sessionId", sessionID)
	r.URL.RawQuery = q.Encode()

	// Delegate to the bridge handler
	bridge.HandleWS(w, r)
}

// isAllowedWebSocketOrigin checks if origin is allowed for WebSocket connections
func isAllowedWebSocketOrigin(origin string) bool {
	if origin == "" {
		return false
	}
	
	// In development mode, allow all origins
	if getEnvironment() == "development" {
		return true
	}
	
	// In production, check against allowed origins
	allowedOrigins := getAllowedWebSocketOrigins()
	for _, allowed := range allowedOrigins {
		if origin == allowed {
			return true
		}
	}
	
	return false
}

// getAllowedWebSocketOrigins returns WebSocket allowed origins
func getAllowedWebSocketOrigins() []string {
	if origins := os.Getenv("HACKTERM_WS_ALLOWED_ORIGINS"); origins != "" {
		return strings.Split(origins, ",")
	}
	
	return []string{
		"https://hackterm.app",
		"https://www.hackterm.app", 
		"https://app.hackterm.io",
		"http://localhost:3000",
		"http://localhost:8080",
	}
}

// getEnvironment returns current environment
func getEnvironment() string {
	if env := os.Getenv("GO_ENV"); env != "" {
		return env
	}
	return "development"
}
