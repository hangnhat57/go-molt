// Package canvas provides web-based canvas rendering for rich content
package canvas

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/chromedp/chromedp"
)

// Canvas manages web canvas rendering
type Canvas struct {
	workspaceDir string
	canvasDir    string
	browserCtx   context.Context
	browserCancel context.CancelFunc
	allocCtx     context.Context
	allocCancel  context.CancelFunc
	server       *http.Server
	port         int
	sessions     map[string]*Session
	mu           sync.RWMutex
	logger       *slog.Logger
}

// Session represents a canvas session
type Session struct {
	ID        string                 `json:"id"`
	URL       string                 `json:"url"`
	Width     int                    `json:"width"`
	Height    int                    `json:"height"`
	State     map[string]interface{} `json:"state"`
	CreatedAt time.Time              `json:"createdAt"`
}

// NewCanvas creates a new canvas manager
func NewCanvas(workspaceDir string, port int, logger *slog.Logger) *Canvas {
	if logger == nil {
		logger = slog.Default()
	}
	if port == 0 {
		port = 18790
	}

	canvasDir := filepath.Join(workspaceDir, "canvas")
	os.MkdirAll(canvasDir, 0755)

	return &Canvas{
		workspaceDir: workspaceDir,
		canvasDir:    canvasDir,
		port:         port,
		sessions:     make(map[string]*Session),
		logger:       logger.With("component", "canvas"),
	}
}

// Start initializes the canvas system
func (c *Canvas) Start(ctx context.Context) error {
	// Start local HTTP server for serving canvas content
	mux := http.NewServeMux()
	mux.HandleFunc("/", c.handleCanvas)
	mux.HandleFunc("/api/state", c.handleState)
	mux.HandleFunc("/api/eval", c.handleEval)

	c.server = &http.Server{
		Addr:    fmt.Sprintf("127.0.0.1:%d", c.port),
		Handler: mux,
	}

	go func() {
		if err := c.server.ListenAndServe(); err != http.ErrServerClosed {
			c.logger.Error("Canvas server error", "error", err)
		}
	}()

	// Initialize headless browser for rendering
	allocOpts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.Flag("headless", true),
		chromedp.Flag("disable-gpu", true),
		chromedp.Flag("no-sandbox", true),
	)

	c.allocCtx, c.allocCancel = chromedp.NewExecAllocator(ctx, allocOpts...)
	c.browserCtx, c.browserCancel = chromedp.NewContext(c.allocCtx)

	c.logger.Info("Canvas system started", "port", c.port)
	return nil
}

// Stop shuts down the canvas system
func (c *Canvas) Stop() error {
	if c.browserCancel != nil {
		c.browserCancel()
	}
	if c.allocCancel != nil {
		c.allocCancel()
	}
	if c.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c.server.Shutdown(ctx)
	}
	c.logger.Info("Canvas system stopped")
	return nil
}

// Present displays content on a canvas
func (c *Canvas) Present(sessionID string, content *Content) (*Session, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if sessionID == "" {
		sessionID = fmt.Sprintf("canvas-%d", time.Now().UnixNano())
	}

	// Save content to file
	contentPath := filepath.Join(c.canvasDir, sessionID+".html")
	html := c.generateHTML(content)
	if err := os.WriteFile(contentPath, []byte(html), 0644); err != nil {
		return nil, err
	}

	session := &Session{
		ID:        sessionID,
		URL:       fmt.Sprintf("http://127.0.0.1:%d/%s", c.port, sessionID),
		Width:     content.Width,
		Height:    content.Height,
		State:     make(map[string]interface{}),
		CreatedAt: time.Now(),
	}

	c.sessions[sessionID] = session
	return session, nil
}

// Content represents canvas content
type Content struct {
	Type    string                 `json:"type"` // html, markdown, chart, image
	Body    string                 `json:"body"`
	Width   int                    `json:"width"`
	Height  int                    `json:"height"`
	Title   string                 `json:"title"`
	CSS     string                 `json:"css"`
	JS      string                 `json:"js"`
	Data    map[string]interface{} `json:"data"`
}

func (c *Canvas) generateHTML(content *Content) string {
	width := content.Width
	if width == 0 {
		width = 800
	}
	height := content.Height
	if height == 0 {
		height = 600
	}

	title := content.Title
	if title == "" {
		title = "Canvas"
	}

	css := content.CSS
	if css == "" {
		css = `
			body { 
				font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif;
				margin: 0; padding: 20px;
				background: #fff;
			}
			.container { max-width: 100%; }
		`
	}

	body := content.Body
	if content.Type == "markdown" {
		// Simple markdown rendering (basic)
		body = "<div class='markdown'>" + body + "</div>"
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html>
<head>
	<meta charset="utf-8">
	<title>%s</title>
	<style>%s</style>
</head>
<body>
	<div class="container">%s</div>
	<script>%s</script>
</body>
</html>`, title, css, body, content.JS)
}

// Snapshot captures a screenshot of the canvas
func (c *Canvas) Snapshot(sessionID string, format string) ([]byte, error) {
	c.mu.RLock()
	session, exists := c.sessions[sessionID]
	c.mu.RUnlock()

	if !exists {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}

	var buf []byte
	err := chromedp.Run(c.browserCtx,
		chromedp.Navigate(session.URL),
		chromedp.Sleep(500*time.Millisecond), // Wait for render
		chromedp.CaptureScreenshot(&buf),
	)
	if err != nil {
		return nil, fmt.Errorf("screenshot failed: %w", err)
	}

	return buf, nil
}

// Eval executes JavaScript in the canvas
func (c *Canvas) Eval(sessionID string, script string) (interface{}, error) {
	c.mu.RLock()
	session, exists := c.sessions[sessionID]
	c.mu.RUnlock()

	if !exists {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}

	var result interface{}
	err := chromedp.Run(c.browserCtx,
		chromedp.Navigate(session.URL),
		chromedp.Evaluate(script, &result),
	)
	if err != nil {
		return nil, fmt.Errorf("eval failed: %w", err)
	}

	return result, nil
}

// Hide closes a canvas session
func (c *Canvas) Hide(sessionID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, exists := c.sessions[sessionID]; !exists {
		return fmt.Errorf("session not found: %s", sessionID)
	}

	delete(c.sessions, sessionID)

	// Remove content file
	contentPath := filepath.Join(c.canvasDir, sessionID+".html")
	os.Remove(contentPath)

	return nil
}

// ListSessions returns all active sessions
func (c *Canvas) ListSessions() []*Session {
	c.mu.RLock()
	defer c.mu.RUnlock()

	sessions := make([]*Session, 0, len(c.sessions))
	for _, s := range c.sessions {
		sessions = append(sessions, s)
	}
	return sessions
}

// HTTP handlers
func (c *Canvas) handleCanvas(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Path[1:] // Remove leading /
	if sessionID == "" {
		http.Error(w, "Session ID required", http.StatusBadRequest)
		return
	}

	contentPath := filepath.Join(c.canvasDir, sessionID+".html")
	http.ServeFile(w, r, contentPath)
}

func (c *Canvas) handleState(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("id")
	
	c.mu.RLock()
	session, exists := c.sessions[sessionID]
	c.mu.RUnlock()

	if !exists {
		http.Error(w, "Session not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(session)
}

func (c *Canvas) handleEval(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		SessionID string `json:"sessionId"`
		Script    string `json:"script"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	result, err := c.Eval(req.SessionID, req.Script)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"result": result,
	})
}

// SnapshotBase64 returns screenshot as base64
func (c *Canvas) SnapshotBase64(sessionID string) (string, error) {
	data, err := c.Snapshot(sessionID, "png")
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(data), nil
}
