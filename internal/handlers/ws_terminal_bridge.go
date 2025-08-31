package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"terminal-backend/internal/logger"

	"github.com/gorilla/websocket"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
)

// TerminalBridge handles WebSocket to Kubernetes exec bridge
type TerminalBridge struct {
	Client   kubernetes.Interface
	Config   *rest.Config
	upgrader websocket.Upgrader
}

// ControlMessage represents control messages sent through WebSocket
type ControlMessage struct {
	Type string `json:"type"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

// wsPty implements the necessary interfaces for kubectl exec
type wsPty struct {
	ws      *websocket.Conn
	sizeCh  chan remotecommand.TerminalSize
	stdinCh chan []byte
	mu      sync.Mutex
	closed  bool
	ctx     context.Context
	cancel  context.CancelFunc
}

// NewTerminalBridge creates a new terminal bridge instance
func NewTerminalBridge(client kubernetes.Interface, config *rest.Config) *TerminalBridge {
	return &TerminalBridge{
		Client: client,
		Config: config,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				return true // Allow all origins for development - tighten in production
			},
		},
	}
}

// HandleWS handles the WebSocket terminal bridge connection
func (tb *TerminalBridge) HandleWS(w http.ResponseWriter, r *http.Request) {
	// Extract parameters from URL query
	namespace := r.URL.Query().Get("ns")
	pod := r.URL.Query().Get("pod")
	container := r.URL.Query().Get("c")
	shell := r.URL.Query().Get("shell")
	sessionId := r.URL.Query().Get("sessionId")

	if namespace == "" {
		namespace = "default"
	}
	if container == "" {
		container = "terminal"
	}
	if shell == "" {
		shell = "sh" // Default to sh which is available in Alpine
	}

	logger.Info(fmt.Sprintf("WebSocket bridge connection request - Pod: %s, Namespace: %s, Shell: %s", pod, namespace, shell))

	// Debug: Check what container/image the pod is using
	logger.Debug(fmt.Sprintf("Attempting to connect to pod %s in namespace %s", pod, namespace))

	ws, err := tb.upgrader.Upgrade(w, r, nil)
	if err != nil {
		logger.Error("WebSocket upgrade failed", err)
		return
	}
	defer ws.Close()

	// Configure WebSocket with proper timeouts and handlers
	ws.SetReadDeadline(time.Now().Add(60 * time.Second))
	ws.SetWriteDeadline(time.Now().Add(10 * time.Second))

	ws.SetPongHandler(func(appData string) error {
		logger.Debug("WebSocket pong received from client")
		ws.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	// Create the kubectl exec request
	req := tb.Client.CoreV1().RESTClient().Post().
		Resource("pods").
		Name(pod).
		Namespace(namespace).
		SubResource("exec").
		Param("container", container).
		Param("stdin", "true").
		Param("stdout", "true").
		Param("stderr", "true").
		Param("tty", "true")

		// Choose the inner shell command with login+interactive flags
	var inner string
	switch shell {
	case "zsh":
		inner = "exec zsh -l -i"
	case "bash":
		inner = "exec bash -l -i"
	case "sh":
		inner = "exec sh -l -i"
	default:
		inner = "exec sh -l -i"
	}

	bootstrap := fmt.Sprintf(
		"export TERM=${TERM:-xterm-256color}; "+
			"export LANG=${LANG:-C.UTF-8}; "+
			"export LC_ALL=${LC_ALL:-$LANG}; "+
			"%s", inner)

	cmd := []string{"sh", "-lc", bootstrap}

	for _, c := range cmd {
		req = req.Param("command", c)
	}

	executor, err := remotecommand.NewSPDYExecutor(tb.Config, "POST", req.URL())
	if err != nil {
		logger.Error("Failed to create SPDY executor", err)
		ws.WriteMessage(websocket.TextMessage, []byte(fmt.Sprintf("Failed to create terminal: %v\n", err)))
		return
	}

	// Create context for WebSocket operations with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	// Create the WebSocket PTY interface
	pty := &wsPty{
		ws:      ws,
		sizeCh:  make(chan remotecommand.TerminalSize, 1),
		stdinCh: make(chan []byte, 100),
		ctx:     ctx,
		cancel:  cancel,
	}

	// Set initial terminal size
	pty.sizeCh <- remotecommand.TerminalSize{Width: 80, Height: 24}

	// Start the unified WebSocket message reader that handles both data and control messages
	go pty.readWebSocketMessages()

	// Start WebSocket keepalive ping
	go pty.startPing(sessionId)

	// Set up cleanup on WebSocket close
	defer func() {
		pty.mu.Lock()
		pty.closed = true
		pty.mu.Unlock()
		close(pty.sizeCh)
	}()

	logger.Info("Starting SPDY exec session with WebSocket bridge")

	// Execute the command with proper stream handling
	err = executor.StreamWithContext(pty.ctx, remotecommand.StreamOptions{
		Stdin:             pty,
		Stdout:            pty,
		Stderr:            pty, // Usually merged with stdout when TTY=true
		Tty:               true,
		TerminalSizeQueue: pty,
	})

	// Handle different error types gracefully
	if err != nil {
		// Check if it's a context cancellation (normal disconnect)
		if ctx.Err() != nil {
			logger.Info("SPDY exec session ended due to context cancellation (normal disconnect)")
		} else if strings.Contains(err.Error(), "No such exec instance") {
			logger.Info("SPDY exec session ended - exec instance already cleaned up")
		} else {
			logger.Error("SPDY exec session ended with error", err)
		}
	} else {
		logger.Info("SPDY exec session ended normally")
	}
}

// readWebSocketMessages reads WebSocket messages and handles both data and control messages
func (p *wsPty) readWebSocketMessages() {
	defer close(p.stdinCh)

	for {
		select {
		case <-p.ctx.Done():
			return
		default:
			// Set read deadline for WebSocket
			p.ws.SetReadDeadline(time.Now().Add(30 * time.Second))

			msgType, message, err := p.ws.ReadMessage()
			if err != nil {
				logger.Debug("WebSocket read error: " + err.Error())
				p.mu.Lock()
				p.closed = true
				p.mu.Unlock()
				return
			}

			// Handle different message types
			switch msgType {
			case websocket.BinaryMessage:
				// Raw terminal input - forward directly to stdin
				select {
				case p.stdinCh <- message:
				case <-p.ctx.Done():
					return
				}
				continue

			case websocket.TextMessage:
				if len(message) > 0 {
					// Try to parse as control message first
					var controlMsg ControlMessage
					if err := json.Unmarshal(message, &controlMsg); err == nil && controlMsg.Type != "" {
						// Handle control messages (resize, ping, etc.)
						switch controlMsg.Type {
						case "resize":
							if controlMsg.Cols > 0 && controlMsg.Rows > 0 {
								select {
								case p.sizeCh <- remotecommand.TerminalSize{Width: uint16(controlMsg.Cols), Height: uint16(controlMsg.Rows)}:
									logger.Debug(fmt.Sprintf("Terminal resize: %dx%d", controlMsg.Cols, controlMsg.Rows))
								case <-p.ctx.Done():
									return
								}
							}
						case "ping":
							// Respond to ping with pong
							p.ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
							pongMsg := ControlMessage{Type: "pong"}
							if pongData, err := json.Marshal(pongMsg); err == nil {
								p.ws.WriteMessage(websocket.TextMessage, pongData)
							}
						}
						continue // Don't forward control messages to stdin
					}
					// If not a control message, treat as text input
					select {
					case p.stdinCh <- message:
					case <-p.ctx.Done():
						return
					}
				}
			}
		}
	}
}

// Read implements io.Reader for stdin
func (p *wsPty) Read(buf []byte) (int, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return 0, io.EOF
	}
	p.mu.Unlock()

	// Read from the stdin channel instead of directly from WebSocket
	select {
	case message, ok := <-p.stdinCh:
		if !ok {
			return 0, io.EOF
		}
		n := copy(buf, message)
		return n, nil
	case <-p.ctx.Done():
		return 0, io.EOF
	}
}

// Write implements io.Writer for stdout/stderr
func (p *wsPty) Write(data []byte) (int, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return 0, io.ErrClosedPipe
	}
	p.mu.Unlock()

	// Set write deadline
	p.ws.SetWriteDeadline(time.Now().Add(10 * time.Second))

	err := p.ws.WriteMessage(websocket.BinaryMessage, data)
	if err != nil {
		p.mu.Lock()
		p.closed = true
		p.mu.Unlock()
		return 0, err
	}
	return len(data), nil
}

// Next implements remotecommand.TerminalSizeQueue
func (p *wsPty) Next() *remotecommand.TerminalSize {
	size, ok := <-p.sizeCh
	if !ok {
		return nil
	}
	return &size
}

// startPing sends WebSocket ping frames to keep connection alive
func (p *wsPty) startPing(sessionId string) {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			return
		}
		p.mu.Unlock()

		p.ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := p.ws.WriteControl(websocket.PingMessage, []byte{}, time.Now().Add(5*time.Second)); err != nil {
			logger.Error("WebSocket ping failed for session: "+sessionId, err)
			p.mu.Lock()
			p.closed = true
			p.mu.Unlock()
			return
		}
		logger.Debug("WebSocket ping sent to session: " + sessionId)
	}
}
