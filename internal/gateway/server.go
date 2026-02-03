// Package gateway implements the main GoClaw gateway server
package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/hangnhat57/goclaw/internal/config"
)

// Server represents the gateway server
type Server struct {
	cfg       *config.Config
	httpSrv   *http.Server
	upgrader  websocket.Upgrader
	sessions  *SessionManager
	channels  *ChannelManager
	clients   map[*websocket.Conn]bool
	clientsMu sync.RWMutex
	logger    *slog.Logger
	ctx       context.Context
	cancel    context.CancelFunc
}

// NewServer creates a new gateway server
func NewServer(cfg *config.Config, logger *slog.Logger) *Server {
	ctx, cancel := context.WithCancel(context.Background())

	s := &Server{
		cfg:      cfg,
		sessions: NewSessionManager(),
		channels: NewChannelManager(cfg),
		clients:  make(map[*websocket.Conn]bool),
		logger:   logger.With("component", "gateway"),
		ctx:      ctx,
		cancel:   cancel,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 1024,
			CheckOrigin: func(r *http.Request) bool {
				return true // TODO: implement proper origin check
			},
		},
	}

	return s
}

// Start starts the gateway server
func (s *Server) Start() error {
	bind := "127.0.0.1"
	if s.cfg.Gateway.Bind == "lan" {
		bind = "0.0.0.0"
	}

	addr := fmt.Sprintf("%s:%d", bind, s.cfg.Gateway.Port)

	mux := http.NewServeMux()
	s.setupRoutes(mux)

	s.httpSrv = &http.Server{
		Addr:         addr,
		Handler:      mux,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
	}

	s.logger.Info("Starting gateway server", "addr", addr)

	// Start channel plugins
	if err := s.channels.StartAll(s.ctx); err != nil {
		return fmt.Errorf("failed to start channels: %w", err)
	}

	// Listen for incoming messages from channels
	go s.handleChannelMessages()

	return s.httpSrv.ListenAndServe()
}

// Stop gracefully stops the server
func (s *Server) Stop(ctx context.Context) error {
	s.cancel()

	// Stop channels
	s.channels.StopAll()

	// Close all WebSocket connections
	s.clientsMu.Lock()
	for conn := range s.clients {
		conn.Close()
	}
	s.clientsMu.Unlock()

	return s.httpSrv.Shutdown(ctx)
}

func (s *Server) setupRoutes(mux *http.ServeMux) {
	// WebSocket endpoint
	mux.HandleFunc("/ws", s.handleWebSocket)

	// Health check
	mux.HandleFunc("/health", s.handleHealth)

	// API endpoints
	mux.HandleFunc("/api/v1/status", s.handleStatus)
	mux.HandleFunc("/api/v1/sessions", s.handleSessions)
	mux.HandleFunc("/api/v1/config", s.handleConfig)

	// OpenAI-compatible endpoints
	mux.HandleFunc("/v1/chat/completions", s.handleChatCompletions)
}

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	// Check auth token if configured
	if s.cfg.Gateway.Auth.Token != "" {
		token := r.URL.Query().Get("token")
		if token == "" {
			token = r.Header.Get("Authorization")
		}
		if token != s.cfg.Gateway.Auth.Token && token != "Bearer "+s.cfg.Gateway.Auth.Token {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
	}

	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.logger.Error("WebSocket upgrade failed", "error", err)
		return
	}

	s.clientsMu.Lock()
	s.clients[conn] = true
	s.clientsMu.Unlock()

	s.logger.Info("Client connected", "addr", conn.RemoteAddr())

	go s.handleConnection(conn)
}

func (s *Server) handleConnection(conn *websocket.Conn) {
	defer func() {
		s.clientsMu.Lock()
		delete(s.clients, conn)
		s.clientsMu.Unlock()
		conn.Close()
		s.logger.Info("Client disconnected", "addr", conn.RemoteAddr())
	}()

	for {
		select {
		case <-s.ctx.Done():
			return
		default:
			_, message, err := conn.ReadMessage()
			if err != nil {
				if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
					s.logger.Error("WebSocket read error", "error", err)
				}
				return
			}

			s.handleWSMessage(conn, message)
		}
	}
}

// WSMessage represents a WebSocket message
type WSMessage struct {
	Type    string          `json:"type"`
	ID      string          `json:"id,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// WSResponse represents a WebSocket response
type WSResponse struct {
	Type    string      `json:"type"`
	ID      string      `json:"id,omitempty"`
	Success bool        `json:"success"`
	Data    interface{} `json:"data,omitempty"`
	Error   string      `json:"error,omitempty"`
}

func (s *Server) handleWSMessage(conn *websocket.Conn, msg []byte) {
	var wsMsg WSMessage
	if err := json.Unmarshal(msg, &wsMsg); err != nil {
		s.sendError(conn, "", "invalid message format")
		return
	}

	s.logger.Debug("Received WS message", "type", wsMsg.Type)

	switch wsMsg.Type {
	case "ping":
		s.sendResponse(conn, wsMsg.ID, "pong", nil)

	case "chat":
		var chatReq ChatRequest
		if err := json.Unmarshal(wsMsg.Payload, &chatReq); err != nil {
			s.sendError(conn, wsMsg.ID, "invalid chat request")
			return
		}
		go s.handleChat(conn, wsMsg.ID, &chatReq)

	case "sessions.list":
		sessions := s.sessions.List()
		s.sendResponse(conn, wsMsg.ID, "sessions.list", sessions)

	case "config.get":
		s.sendResponse(conn, wsMsg.ID, "config.get", s.cfg)

	default:
		s.sendError(conn, wsMsg.ID, "unknown message type: "+wsMsg.Type)
	}
}

func (s *Server) sendResponse(conn *websocket.Conn, id, msgType string, data interface{}) {
	resp := WSResponse{
		Type:    msgType,
		ID:      id,
		Success: true,
		Data:    data,
	}
	s.sendJSON(conn, resp)
}

func (s *Server) sendError(conn *websocket.Conn, id, errMsg string) {
	resp := WSResponse{
		Type:    "error",
		ID:      id,
		Success: false,
		Error:   errMsg,
	}
	s.sendJSON(conn, resp)
}

func (s *Server) sendJSON(conn *websocket.Conn, v interface{}) {
	data, err := json.Marshal(v)
	if err != nil {
		s.logger.Error("Failed to marshal response", "error", err)
		return
	}
	if err := conn.WriteMessage(websocket.TextMessage, data); err != nil {
		s.logger.Error("Failed to send message", "error", err)
	}
}

// Broadcast sends a message to all connected clients
func (s *Server) Broadcast(msgType string, data interface{}) {
	resp := WSResponse{
		Type:    msgType,
		Success: true,
		Data:    data,
	}

	s.clientsMu.RLock()
	defer s.clientsMu.RUnlock()

	for conn := range s.clients {
		s.sendJSON(conn, resp)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	status := map[string]interface{}{
		"version":  "0.1.0",
		"uptime":   time.Since(time.Now()).String(), // TODO: track actual uptime
		"sessions": s.sessions.Count(),
		"channels": s.channels.List(),
	}
	json.NewEncoder(w).Encode(status)
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	sessions := s.sessions.List()
	json.NewEncoder(w).Encode(sessions)
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s.cfg)
}

func (s *Server) handleChatCompletions(w http.ResponseWriter, r *http.Request) {
	// OpenAI-compatible chat completions endpoint
	// TODO: implement
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotImplemented)
	json.NewEncoder(w).Encode(map[string]string{"error": "not implemented"})
}

func (s *Server) handleChannelMessages() {
	msgCh := s.channels.Messages()
	for {
		select {
		case <-s.ctx.Done():
			return
		case msg := <-msgCh:
			s.processIncomingMessage(msg)
		}
	}
}

func (s *Server) processIncomingMessage(msg *ChannelMessage) {
	s.logger.Info("Received message",
		"channel", msg.Channel,
		"from", msg.From,
		"text", msg.Text,
	)

	// Get or create session
	sessionKey := fmt.Sprintf("%s:%s", msg.Channel, msg.ChatID)
	session := s.sessions.GetOrCreate(sessionKey, msg.Channel, msg.ChatID)

	// Add message to session history
	session.AddMessage(Message{
		Role:      "user",
		Content:   msg.Text,
		Timestamp: time.Now(),
		Metadata: map[string]interface{}{
			"from":      msg.From,
			"messageId": msg.MessageID,
		},
	})

	// TODO: Run agent and send response
	// For now, echo back
	resp := fmt.Sprintf("Echo: %s", msg.Text)

	// Send response back through channel
	s.channels.Send(msg.Channel, &OutgoingMessage{
		ChatID:  msg.ChatID,
		Text:    resp,
		ReplyTo: msg.MessageID,
	})

	// Add assistant response to session
	session.AddMessage(Message{
		Role:      "assistant",
		Content:   resp,
		Timestamp: time.Now(),
	})
}

// ChatRequest represents a chat request
type ChatRequest struct {
	SessionKey string `json:"sessionKey,omitempty"`
	Message    string `json:"message"`
	Model      string `json:"model,omitempty"`
}

func (s *Server) handleChat(conn *websocket.Conn, id string, req *ChatRequest) {
	// TODO: implement full chat handling with agent
	s.sendResponse(conn, id, "chat.response", map[string]string{
		"text": "Echo: " + req.Message,
	})
}
