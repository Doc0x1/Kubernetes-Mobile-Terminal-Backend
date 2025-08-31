package logger

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"runtime"
	"strings"
	"time"
)

type LogLevel int

const (
	DEBUG LogLevel = iota
	INFO
	WARN
	ERROR
	FATAL
)

var levelNames = map[LogLevel]string{
	DEBUG: "DEBUG",
	INFO:  "INFO",
	WARN:  "WARN",
	ERROR: "ERROR",
	FATAL: "FATAL",
}

type Logger struct {
	level      LogLevel
	jsonFormat bool
	output     io.Writer
}

type LogEntry struct {
	Timestamp   time.Time `json:"timestamp"`
	Level       string    `json:"level"`
	Message     string    `json:"message"`
	File        string    `json:"file,omitempty"`
	Line        int       `json:"line,omitempty"`
	Function    string    `json:"function,omitempty"`
	SessionID   string    `json:"session_id,omitempty"`
	UserID      string    `json:"user_id,omitempty"`
	PodName     string    `json:"pod_name,omitempty"`
	Command     string    `json:"command,omitempty"`
	Error       string    `json:"error,omitempty"`
	Duration    string    `json:"duration,omitempty"`
	RequestID   string    `json:"request_id,omitempty"`
	Component   string    `json:"component,omitempty"`
	Action      string    `json:"action,omitempty"`
	IPAddress   string    `json:"ip_address,omitempty"`
	UserAgent   string    `json:"user_agent,omitempty"`
	ExitCode    int       `json:"exit_code,omitempty"`
	OutputSize  int       `json:"output_size,omitempty"`
}

var defaultLogger *Logger

func init() {
	logLevel := DEBUG
	if level := os.Getenv("LOG_LEVEL"); level != "" {
		switch strings.ToUpper(level) {
		case "DEBUG":
			logLevel = DEBUG
		case "INFO":
			logLevel = INFO
		case "WARN":
			logLevel = WARN
		case "ERROR":
			logLevel = ERROR
		case "FATAL":
			logLevel = FATAL
		}
	}

	jsonFormat := os.Getenv("LOG_FORMAT") == "json"

	// Create logs directory if it doesn't exist
	if err := os.MkdirAll("logs", 0755); err != nil {
		log.Printf("Failed to create logs directory: %v", err)
	}

	// Create log file
	logFile, err := os.OpenFile("logs/terminal-backend.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		log.Printf("Failed to open log file: %v", err)
		defaultLogger = NewLogger(logLevel, jsonFormat, os.Stdout)
	} else {
		// Write to both file and stdout
		multiWriter := io.MultiWriter(os.Stdout, logFile)
		defaultLogger = NewLogger(logLevel, jsonFormat, multiWriter)
	}
}

func NewLogger(level LogLevel, jsonFormat bool, output io.Writer) *Logger {
	return &Logger{
		level:      level,
		jsonFormat: jsonFormat,
		output:     output,
	}
}

func (l *Logger) log(level LogLevel, entry LogEntry) {
	if level < l.level {
		return
	}

	entry.Timestamp = time.Now().UTC()
	entry.Level = levelNames[level]

	// Get caller info
	if pc, file, line, ok := runtime.Caller(3); ok {
		entry.File = file
		entry.Line = line
		if fn := runtime.FuncForPC(pc); fn != nil {
			entry.Function = fn.Name()
		}
	}

	if l.jsonFormat {
		jsonData, _ := json.Marshal(entry)
		fmt.Fprintln(l.output, string(jsonData))
	} else {
		timestamp := entry.Timestamp.Format("2006-01-02T15:04:05.000Z")
		fmt.Fprintf(l.output, "[%s] %s: %s", timestamp, entry.Level, entry.Message)
		if entry.SessionID != "" {
			fmt.Fprintf(l.output, " [session=%s]", entry.SessionID)
		}
		if entry.UserID != "" {
			fmt.Fprintf(l.output, " [user=%s]", entry.UserID)
		}
		if entry.PodName != "" {
			fmt.Fprintf(l.output, " [pod=%s]", entry.PodName)
		}
		if entry.Error != "" {
			fmt.Fprintf(l.output, " [error=%s]", entry.Error)
		}
		fmt.Fprintln(l.output)
	}
}

// Terminal-specific logging functions
func SessionStart(sessionID, userID, shell, image, ipAddress, userAgent string) {
	defaultLogger.log(INFO, LogEntry{
		Message:   "Terminal session started",
		Component: "session",
		Action:    "start",
		SessionID: sessionID,
		UserID:    userID,
		Command:   shell,
		IPAddress: ipAddress,
		UserAgent: userAgent,
	})
}

func SessionEnd(sessionID, userID string, duration time.Duration) {
	defaultLogger.log(INFO, LogEntry{
		Message:   "Terminal session ended",
		Component: "session",
		Action:    "end",
		SessionID: sessionID,
		UserID:    userID,
		Duration:  duration.String(),
	})
}

func CommandExecution(sessionID, userID, podName, command string, duration time.Duration, exitCode int, outputSize int, err error) {
	entry := LogEntry{
		Message:    "Command executed",
		Component:  "command",
		Action:     "execute",
		SessionID:  sessionID,
		UserID:     userID,
		PodName:    podName,
		Command:    command,
		Duration:   duration.String(),
		ExitCode:   exitCode,
		OutputSize: outputSize,
	}
	
	if err != nil {
		entry.Error = err.Error()
		defaultLogger.log(ERROR, entry)
	} else {
		defaultLogger.log(INFO, entry)
	}
}

func WebSocketConnection(sessionID, userID, ipAddress string, connected bool) {
	action := "connect"
	message := "WebSocket connected"
	if !connected {
		action = "disconnect"
		message = "WebSocket disconnected"
	}
	
	defaultLogger.log(INFO, LogEntry{
		Message:   message,
		Component: "websocket",
		Action:    action,
		SessionID: sessionID,
		UserID:    userID,
		IPAddress: ipAddress,
	})
}

func PodOperation(sessionID, podName, namespace, operation string, duration time.Duration, err error) {
	entry := LogEntry{
		Message:   fmt.Sprintf("Pod %s", operation),
		Component: "kubernetes",
		Action:    operation,
		SessionID: sessionID,
		PodName:   podName,
		Duration:  duration.String(),
	}
	
	if err != nil {
		entry.Error = err.Error()
		defaultLogger.log(ERROR, entry)
	} else {
		defaultLogger.log(INFO, entry)
	}
}

// HTTP request/response logging
func HTTPRequest(requestID, method, path, userIP, userAgent string) {
	defaultLogger.log(INFO, LogEntry{
		Message:   "HTTP Request",
		Component: "http",
		Action:    "request",
		RequestID: requestID,
		Command:   fmt.Sprintf("%s %s", method, path),
		IPAddress: userIP,
		UserAgent: userAgent,
	})
}

func HTTPResponse(requestID, method, path string, statusCode int, duration time.Duration) {
	level := INFO
	if statusCode >= 400 {
		level = WARN
	}
	if statusCode >= 500 {
		level = ERROR
	}
	
	defaultLogger.log(level, LogEntry{
		Message:   "HTTP Response",
		Component: "http",
		Action:    "response",
		RequestID: requestID,
		Command:   fmt.Sprintf("%s %s", method, path),
		ExitCode:  statusCode,
		Duration:  duration.String(),
	})
}

func PanicRecovered(requestID, panicMsg string) {
	defaultLogger.log(ERROR, LogEntry{
		Message:   "Panic recovered",
		Component: "http",
		Action:    "panic",
		RequestID: requestID,
		Error:     panicMsg,
	})
}

// Standard logging functions
func Debug(message string) {
	defaultLogger.log(DEBUG, LogEntry{Message: message})
}

func Info(message string) {
	defaultLogger.log(INFO, LogEntry{Message: message})
}

func Warn(message string) {
	defaultLogger.log(WARN, LogEntry{Message: message})
}

func Error(message string, err error) {
	entry := LogEntry{Message: message}
	if err != nil {
		entry.Error = err.Error()
	}
	defaultLogger.log(ERROR, entry)
}

func Fatal(message string, err error) {
	entry := LogEntry{Message: message}
	if err != nil {
		entry.Error = err.Error()
	}
	defaultLogger.log(FATAL, entry)
	os.Exit(1)
}