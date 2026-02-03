// Package controlui provides a web-based control interface for GoClaw
package controlui

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

//go:embed static/*
var staticFiles embed.FS

// Server manages the Control UI
type Server struct {
	port       int
	httpServer *http.Server
	upgrader   websocket.Upgrader
	clients    map[*websocket.Conn]bool
	clientsMu  sync.RWMutex
	logger     *slog.Logger
	
	// Callbacks
	onMessage func(sessionKey, message string) error
	getStatus func() *Status
	getSessions func() []*SessionInfo
}

// Status represents gateway status
type Status struct {
	Version    string    `json:"version"`
	Uptime     string    `json:"uptime"`
	StartedAt  time.Time `json:"startedAt"`
	Sessions   int       `json:"sessions"`
	Tools      int       `json:"tools"`
	Skills     int       `json:"skills"`
	CronJobs   int       `json:"cronJobs"`
	Memory     MemoryStatus `json:"memory"`
}

type MemoryStatus struct {
	Entries int `json:"entries"`
	Indexed bool `json:"indexed"`
}

// SessionInfo represents a session in the UI
type SessionInfo struct {
	Key       string    `json:"key"`
	Channel   string    `json:"channel"`
	UserID    string    `json:"userId"`
	UserName  string    `json:"userName"`
	Messages  int       `json:"messages"`
	CreatedAt time.Time `json:"createdAt"`
	LastAt    time.Time `json:"lastAt"`
}

// NewServer creates a new Control UI server
func NewServer(port int, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	
	return &Server{
		port:    port,
		clients: make(map[*websocket.Conn]bool),
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
		logger: logger.With("component", "controlui"),
	}
}

// SetCallbacks sets the callback functions
func (s *Server) SetCallbacks(
	onMessage func(sessionKey, message string) error,
	getStatus func() *Status,
	getSessions func() []*SessionInfo,
) {
	s.onMessage = onMessage
	s.getStatus = getStatus
	s.getSessions = getSessions
}

// Start starts the Control UI server
func (s *Server) Start(ctx context.Context) error {
	mux := http.NewServeMux()
	
	// API routes
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/sessions", s.handleSessions)
	mux.HandleFunc("/api/send", s.handleSend)
	mux.HandleFunc("/ws", s.handleWebSocket)
	
	// Static files
	staticFS, err := fs.Sub(staticFiles, "static")
	if err != nil {
		// Fallback to inline HTML if embed fails
		mux.HandleFunc("/", s.handleInlineUI)
	} else {
		mux.Handle("/", http.FileServer(http.FS(staticFS)))
	}
	
	s.httpServer = &http.Server{
		Addr:    fmt.Sprintf("127.0.0.1:%d", s.port),
		Handler: mux,
	}
	
	go func() {
		if err := s.httpServer.ListenAndServe(); err != http.ErrServerClosed {
			s.logger.Error("Control UI server error", "error", err)
		}
	}()
	
	s.logger.Info("Control UI started", "url", fmt.Sprintf("http://127.0.0.1:%d", s.port))
	return nil
}

// Stop stops the Control UI server
func (s *Server) Stop() error {
	s.clientsMu.Lock()
	for conn := range s.clients {
		conn.Close()
	}
	s.clients = make(map[*websocket.Conn]bool)
	s.clientsMu.Unlock()
	
	if s.httpServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return s.httpServer.Shutdown(ctx)
	}
	return nil
}

// Broadcast sends a message to all connected clients
func (s *Server) Broadcast(event string, data interface{}) {
	msg := map[string]interface{}{
		"event": event,
		"data":  data,
		"time":  time.Now().Unix(),
	}
	
	msgBytes, _ := json.Marshal(msg)
	
	s.clientsMu.RLock()
	defer s.clientsMu.RUnlock()
	
	for conn := range s.clients {
		conn.WriteMessage(websocket.TextMessage, msgBytes)
	}
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	
	if s.getStatus == nil {
		json.NewEncoder(w).Encode(map[string]string{"error": "not configured"})
		return
	}
	
	status := s.getStatus()
	json.NewEncoder(w).Encode(status)
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	
	if s.getSessions == nil {
		json.NewEncoder(w).Encode([]interface{}{})
		return
	}
	
	sessions := s.getSessions()
	json.NewEncoder(w).Encode(sessions)
}

func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	
	var req struct {
		SessionKey string `json:"sessionKey"`
		Message    string `json:"message"`
	}
	
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	
	if s.onMessage == nil {
		http.Error(w, "not configured", http.StatusInternalServerError)
		return
	}
	
	if err := s.onMessage(req.SessionKey, req.Message); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "sent"})
}

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.logger.Error("WebSocket upgrade failed", "error", err)
		return
	}
	
	s.clientsMu.Lock()
	s.clients[conn] = true
	s.clientsMu.Unlock()
	
	defer func() {
		s.clientsMu.Lock()
		delete(s.clients, conn)
		s.clientsMu.Unlock()
		conn.Close()
	}()
	
	// Send initial status
	if s.getStatus != nil {
		status := s.getStatus()
		msg, _ := json.Marshal(map[string]interface{}{
			"event": "status",
			"data":  status,
		})
		conn.WriteMessage(websocket.TextMessage, msg)
	}
	
	// Read messages (keep connection alive)
	for {
		_, message, err := conn.ReadMessage()
		if err != nil {
			break
		}
		
		var req map[string]interface{}
		if err := json.Unmarshal(message, &req); err != nil {
			continue
		}
		
		// Handle client requests
		if action, ok := req["action"].(string); ok {
			switch action {
			case "status":
				if s.getStatus != nil {
					status := s.getStatus()
					msg, _ := json.Marshal(map[string]interface{}{
						"event": "status",
						"data":  status,
					})
					conn.WriteMessage(websocket.TextMessage, msg)
				}
			case "sessions":
				if s.getSessions != nil {
					sessions := s.getSessions()
					msg, _ := json.Marshal(map[string]interface{}{
						"event": "sessions",
						"data":  sessions,
					})
					conn.WriteMessage(websocket.TextMessage, msg)
				}
			}
		}
	}
}

func (s *Server) handleInlineUI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html")
	w.Write([]byte(inlineHTML))
}

const inlineHTML = `<!DOCTYPE html>
<html>
<head>
	<meta charset="utf-8">
	<title>GoClaw Control UI</title>
	<style>
		* { box-sizing: border-box; margin: 0; padding: 0; }
		body { 
			font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif;
			background: #1a1a2e; color: #eee;
			min-height: 100vh;
		}
		.container { max-width: 1200px; margin: 0 auto; padding: 20px; }
		h1 { color: #00d4ff; margin-bottom: 20px; }
		.grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(300px, 1fr)); gap: 20px; }
		.card { 
			background: #16213e; border-radius: 12px; padding: 20px;
			box-shadow: 0 4px 6px rgba(0,0,0,0.3);
		}
		.card h2 { color: #00d4ff; font-size: 1.1rem; margin-bottom: 15px; }
		.stat { display: flex; justify-content: space-between; padding: 8px 0; border-bottom: 1px solid #2a2a4a; }
		.stat:last-child { border-bottom: none; }
		.stat-label { color: #888; }
		.stat-value { color: #00d4ff; font-weight: 600; }
		.sessions { margin-top: 20px; }
		.session { 
			background: #1a1a2e; padding: 12px; border-radius: 8px; margin-bottom: 10px;
			display: flex; justify-content: space-between; align-items: center;
		}
		.session-info { flex: 1; }
		.session-name { font-weight: 600; color: #fff; }
		.session-meta { font-size: 0.85rem; color: #666; }
		.btn { 
			background: #00d4ff; color: #000; border: none; padding: 8px 16px;
			border-radius: 6px; cursor: pointer; font-weight: 600;
		}
		.btn:hover { background: #00a8cc; }
		.status-dot { 
			width: 10px; height: 10px; border-radius: 50%; 
			display: inline-block; margin-right: 8px;
		}
		.status-dot.online { background: #00ff88; }
		.status-dot.offline { background: #ff4444; }
		#log { 
			background: #0a0a15; border-radius: 8px; padding: 15px;
			height: 200px; overflow-y: auto; font-family: monospace; font-size: 0.85rem;
			margin-top: 20px;
		}
		.log-entry { padding: 4px 0; border-bottom: 1px solid #1a1a2e; }
		.log-time { color: #666; }
		.log-event { color: #00d4ff; }
	</style>
</head>
<body>
	<div class="container">
		<h1>🦀 GoClaw Control UI</h1>
		
		<div class="grid">
			<div class="card">
				<h2>📊 Status</h2>
				<div class="stat">
					<span class="stat-label">Status</span>
					<span class="stat-value"><span class="status-dot online"></span><span id="status">Connecting...</span></span>
				</div>
				<div class="stat">
					<span class="stat-label">Version</span>
					<span class="stat-value" id="version">-</span>
				</div>
				<div class="stat">
					<span class="stat-label">Uptime</span>
					<span class="stat-value" id="uptime">-</span>
				</div>
				<div class="stat">
					<span class="stat-label">Sessions</span>
					<span class="stat-value" id="sessions">0</span>
				</div>
				<div class="stat">
					<span class="stat-label">Tools</span>
					<span class="stat-value" id="tools">0</span>
				</div>
				<div class="stat">
					<span class="stat-label">Skills</span>
					<span class="stat-value" id="skills">0</span>
				</div>
			</div>
			
			<div class="card">
				<h2>💬 Active Sessions</h2>
				<div id="session-list" class="sessions">
					<p style="color: #666;">No active sessions</p>
				</div>
			</div>
		</div>
		
		<div class="card" style="margin-top: 20px;">
			<h2>📜 Event Log</h2>
			<div id="log"></div>
		</div>
	</div>
	
	<script>
		let ws;
		const log = document.getElementById('log');
		
		function addLog(event, data) {
			const time = new Date().toLocaleTimeString();
			const entry = document.createElement('div');
			entry.className = 'log-entry';
			entry.innerHTML = '<span class="log-time">[' + time + ']</span> <span class="log-event">' + event + '</span>: ' + JSON.stringify(data).substring(0, 100);
			log.insertBefore(entry, log.firstChild);
			if (log.children.length > 50) log.removeChild(log.lastChild);
		}
		
		function updateStatus(data) {
			document.getElementById('status').textContent = 'Online';
			document.getElementById('version').textContent = data.version || '-';
			document.getElementById('uptime').textContent = data.uptime || '-';
			document.getElementById('sessions').textContent = data.sessions || 0;
			document.getElementById('tools').textContent = data.tools || 0;
			document.getElementById('skills').textContent = data.skills || 0;
		}
		
		function updateSessions(sessions) {
			const list = document.getElementById('session-list');
			if (!sessions || sessions.length === 0) {
				list.innerHTML = '<p style="color: #666;">No active sessions</p>';
				return;
			}
			list.innerHTML = sessions.map(s => 
				'<div class="session">' +
				'<div class="session-info">' +
				'<div class="session-name">' + (s.userName || s.userId || s.key) + '</div>' +
				'<div class="session-meta">' + s.channel + ' • ' + s.messages + ' messages</div>' +
				'</div></div>'
			).join('');
		}
		
		function connect() {
			ws = new WebSocket('ws://' + window.location.host + '/ws');
			
			ws.onopen = () => {
				document.getElementById('status').textContent = 'Online';
				addLog('connected', {});
				ws.send(JSON.stringify({action: 'status'}));
				ws.send(JSON.stringify({action: 'sessions'}));
			};
			
			ws.onclose = () => {
				document.getElementById('status').textContent = 'Offline';
				addLog('disconnected', {});
				setTimeout(connect, 3000);
			};
			
			ws.onmessage = (e) => {
				const msg = JSON.parse(e.data);
				addLog(msg.event, msg.data);
				
				if (msg.event === 'status') updateStatus(msg.data);
				if (msg.event === 'sessions') updateSessions(msg.data);
			};
		}
		
		connect();
		
		// Refresh status every 30s
		setInterval(() => {
			if (ws && ws.readyState === WebSocket.OPEN) {
				ws.send(JSON.stringify({action: 'status'}));
				ws.send(JSON.stringify({action: 'sessions'}));
			}
		}, 30000);
	</script>
</body>
</html>`
