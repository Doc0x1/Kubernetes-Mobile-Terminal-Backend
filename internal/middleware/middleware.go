package middleware

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"terminal-backend/internal/logger"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// RequestContext keys for storing values in request context
type contextKey string

const (
	RequestIDKey contextKey = "requestId"
	UserIPKey    contextKey = "userIP"
	UserAgentKey contextKey = "userAgent"
	StartTimeKey contextKey = "startTime"
)

// RequestIDMiddleware adds a unique request ID to each request
func RequestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := uuid.New().String()
		ctx := context.WithValue(r.Context(), RequestIDKey, requestID)
		ctx = context.WithValue(ctx, StartTimeKey, time.Now())
		
		// Add request ID to response headers for debugging
		w.Header().Set("X-Request-ID", requestID)
		
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// LoggingMiddleware logs HTTP requests with structured logging
func LoggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		startTime := time.Now()
		requestID := GetRequestID(r.Context())
		userIP := GetUserIP(r)
		userAgent := r.Header.Get("User-Agent")
		
		// Add user info to context
		ctx := context.WithValue(r.Context(), UserIPKey, userIP)
		ctx = context.WithValue(ctx, UserAgentKey, userAgent)
		
		// Create a response writer wrapper to capture status code
		wrapped := &responseWriterWrapper{ResponseWriter: w, statusCode: http.StatusOK}
		
		logger.Info(fmt.Sprintf("HTTP Request - %s %s", r.Method, r.URL.Path))
		logger.HTTPRequest(requestID, r.Method, r.URL.Path, userIP, userAgent)
		
		next.ServeHTTP(wrapped, r.WithContext(ctx))
		
		duration := time.Since(startTime)
		logger.HTTPResponse(requestID, r.Method, r.URL.Path, wrapped.statusCode, duration)
	})
}

// CORSMiddleware handles Cross-Origin Resource Sharing with production safety
func CORSMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		
		// Production-safe CORS handling
		if isAllowedOrigin(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		} else {
			// For development, allow all origins
			if getEnvironment() == "development" {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			}
			// In production, deny unknown origins (no CORS headers = browser blocks)
		}
		
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With")
		w.Header().Set("Access-Control-Max-Age", "3600")
		
		// Handle preflight requests
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}
		
		next.ServeHTTP(w, r)
	})
}

// ValidationMiddleware validates common request parameters
func ValidationMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Validate session ID format if present in URL
		vars := mux.Vars(r)
		if sessionID, exists := vars["sessionId"]; exists {
			if !isValidUUID(sessionID) {
				http.Error(w, "Invalid session ID format", http.StatusBadRequest)
				return
			}
		}
		
		// Validate content type for POST requests
		if r.Method == "POST" {
			contentType := r.Header.Get("Content-Type")
			if contentType == "" || !strings.HasPrefix(strings.ToLower(contentType), "application/json") {
				http.Error(w, "Content-Type must be application/json", http.StatusBadRequest)
				return
			}
		}
		
		next.ServeHTTP(w, r)
	})
}

// RecoveryMiddleware recovers from panics and logs them
func RecoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				requestID := GetRequestID(r.Context())
				logger.Error(fmt.Sprintf("Panic recovered: %v", err), fmt.Errorf("%v", err))
				logger.PanicRecovered(requestID, fmt.Sprintf("%v", err))
				
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			}
		}()
		
		next.ServeHTTP(w, r)
	})
}

// SecurityMiddleware adds basic security headers
func SecurityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-XSS-Protection", "1; mode=block")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		
		// Add CSP for WebSocket connections
		if r.URL.Path == "/ws/terminal/" {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self' ws: wss:")
		}
		
		next.ServeHTTP(w, r)
	})
}

// Helper functions

type responseWriterWrapper struct {
	http.ResponseWriter
	statusCode int
}

func (w *responseWriterWrapper) WriteHeader(statusCode int) {
	w.statusCode = statusCode
	w.ResponseWriter.WriteHeader(statusCode)
}

func GetRequestID(ctx context.Context) string {
	if requestID, ok := ctx.Value(RequestIDKey).(string); ok {
		return requestID
	}
	return ""
}

func GetUserIP(r *http.Request) string {
	// Try X-Forwarded-For header first (for reverse proxies)
	if ip := r.Header.Get("X-Forwarded-For"); ip != "" {
		return ip
	}
	
	// Try X-Real-IP header
	if ip := r.Header.Get("X-Real-IP"); ip != "" {
		return ip
	}
	
	// Fall back to RemoteAddr
	return r.RemoteAddr
}

func isValidUUID(str string) bool {
	_, err := uuid.Parse(str)
	return err == nil
}

// isAllowedOrigin checks if the origin is allowed for CORS
func isAllowedOrigin(origin string) bool {
	if origin == "" {
		return false
	}
	
	// Get allowed origins from environment or use defaults
	allowedOrigins := getAllowedOrigins()
	
	for _, allowed := range allowedOrigins {
		if origin == allowed {
			return true
		}
	}
	
	return false
}

// getAllowedOrigins returns list of allowed origins for CORS
func getAllowedOrigins() []string {
	// Check environment variable for custom origins
	if origins := os.Getenv("HACKTERM_ALLOWED_ORIGINS"); origins != "" {
		return strings.Split(origins, ",")
	}
	
	// Default allowed origins for production
	return []string{
		"https://hackterm.app",
		"https://www.hackterm.app",
		"https://app.hackterm.io",
		"http://localhost:3000",  // Flutter development
		"http://localhost:8080",  // Alternative dev port
	}
}

// getEnvironment returns the current environment
func getEnvironment() string {
	if env := os.Getenv("GO_ENV"); env != "" {
		return env
	}
	return "development"
}