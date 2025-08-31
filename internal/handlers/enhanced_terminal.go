package handlers

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"terminal-backend/internal/k8s"
	"terminal-backend/internal/logger"

	"github.com/gorilla/websocket"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
)

// EnhancedTerminalHandler provides optimized terminal handling for xterm integration
type EnhancedTerminalHandler struct {
	k8sClient  kubernetes.Interface
	config     *rest.Config
	podManager *k8s.PodManager
	upgrader   websocket.Upgrader
}

// NewEnhancedTerminalHandler creates a new enhanced terminal handler
func NewEnhancedTerminalHandler(k8sClient kubernetes.Interface, config *rest.Config, podManager *k8s.PodManager) *EnhancedTerminalHandler {
	return &EnhancedTerminalHandler{
		k8sClient:  k8sClient,
		config:     config,
		podManager: podManager,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				return true // Allow all origins for development
			},
			ReadBufferSize:  4096, // Larger buffer for better performance
			WriteBufferSize: 4096,
		},
	}
}

// HandleEnhancedWebSocket handles WebSocket connections optimized for xterm
func (eth *EnhancedTerminalHandler) HandleEnhancedWebSocket(w http.ResponseWriter, r *http.Request) {
	sessionId := r.URL.Query().Get("sessionId")
	if sessionId == "" {
		http.Error(w, "Missing sessionId parameter", http.StatusBadRequest)
		return
	}

	logger.Info("Enhanced WebSocket connection request for session: " + sessionId)

	// Upgrade to WebSocket
	conn, err := eth.upgrader.Upgrade(w, r, nil)
	if err != nil {
		logger.Error("Failed to upgrade to WebSocket", err)
		return
	}
	defer conn.Close()

	// Set up WebSocket ping/pong for connection health
	conn.SetPongHandler(func(appData string) error {
		logger.Debug("Received pong from client")
		return nil
	})

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Start the enhanced TTY session
	err = eth.handleEnhancedTTY(ctx, conn, sessionId)
	if err != nil {
		logger.Error("Enhanced TTY session error", err)
		conn.WriteMessage(websocket.TextMessage, []byte(fmt.Sprintf("Terminal session error: %v", err)))
	}

	logger.Info("Enhanced WebSocket connection closed for session: " + sessionId)
}

// handleEnhancedTTY creates an optimized TTY session for xterm
func (eth *EnhancedTerminalHandler) handleEnhancedTTY(ctx context.Context, conn *websocket.Conn, sessionId string) error {
	logger.Info("Starting enhanced TTY session for: " + sessionId)

	// Create TTY executor - use the existing method
	executor, err := eth.podManager.ExecInteractiveInPod(sessionId, "default", "terminal", "bash")
	if err != nil {
		return fmt.Errorf("failed to create TTY executor: %v", err)
	}

	// Create bidirectional pipes
	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()

	defer func() {
		stdinWriter.Close()
		stdoutWriter.Close()
	}()

	// Start the TTY session
	go func() {
		defer stdoutWriter.Close()
		
		err := executor.StreamWithContext(ctx, remotecommand.StreamOptions{
			Stdin:  stdinReader,
			Stdout: stdoutWriter,
			Stderr: stdoutWriter, // Combine stderr with stdout for TTY
			Tty:    true,
		})
		
		if err != nil {
			logger.Error("TTY session ended with error", err)
		} else {
			logger.Info("TTY session ended normally")
		}
	}()

	// WebSocket to stdin forwarding
	go func() {
		defer stdinWriter.Close()
		
		for {
			select {
			case <-ctx.Done():
				return
			default:
				_, message, err := conn.ReadMessage()
				if err != nil {
					logger.Debug("WebSocket read error (client disconnect)")
					return
				}

				// Forward raw input to TTY stdin
				_, err = stdinWriter.Write(message)
				if err != nil {
					logger.Error("Failed to write to TTY stdin", err)
					return
				}
			}
		}
	}()

	// TTY stdout to WebSocket forwarding with larger buffer for better performance
	buffer := make([]byte, 4096) // Larger buffer for xterm
	
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
			n, err := stdoutReader.Read(buffer)
			if err != nil {
				if err == io.EOF {
					logger.Info("TTY stdout stream ended")
				} else {
					logger.Error("Failed to read from TTY stdout", err)
				}
				return err
			}

			if n > 0 {
				// Send raw TTY output directly to xterm
				err = conn.WriteMessage(websocket.BinaryMessage, buffer[:n])
				if err != nil {
					logger.Error("Failed to send TTY output to WebSocket", err)
					return err
				}
			}
		}
	}
}