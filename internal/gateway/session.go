package gateway

import (
	"sync"
	"time"
)

// Session represents a chat session
type Session struct {
	Key        string                 `json:"key"`
	Channel    string                 `json:"channel"`
	ChatID     string                 `json:"chatId"`
	AgentID    string                 `json:"agentId,omitempty"`
	Messages   []Message              `json:"messages"`
	CreatedAt  time.Time              `json:"createdAt"`
	LastActive time.Time              `json:"lastActive"`
	Metadata   map[string]interface{} `json:"metadata,omitempty"`
	mu         sync.RWMutex
}

// Message represents a chat message
type Message struct {
	Role      string                 `json:"role"` // user, assistant, system, tool
	Content   string                 `json:"content"`
	Timestamp time.Time              `json:"timestamp"`
	ToolCalls []ToolCall             `json:"toolCalls,omitempty"`
	Metadata  map[string]interface{} `json:"metadata,omitempty"`
}

// ToolCall represents a tool invocation
type ToolCall struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Args     string `json:"args"`
	Result   string `json:"result,omitempty"`
	Status   string `json:"status,omitempty"` // pending, success, error
}

// AddMessage adds a message to the session
func (s *Session) AddMessage(msg Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Messages = append(s.Messages, msg)
	s.LastActive = time.Now()
}

// GetMessages returns a copy of all messages
func (s *Session) GetMessages() []Message {
	s.mu.RLock()
	defer s.mu.RUnlock()
	msgs := make([]Message, len(s.Messages))
	copy(msgs, s.Messages)
	return msgs
}

// GetRecentMessages returns the last n messages
func (s *Session) GetRecentMessages(n int) []Message {
	s.mu.RLock()
	defer s.mu.RUnlock()
	
	if n >= len(s.Messages) {
		msgs := make([]Message, len(s.Messages))
		copy(msgs, s.Messages)
		return msgs
	}
	
	msgs := make([]Message, n)
	copy(msgs, s.Messages[len(s.Messages)-n:])
	return msgs
}

// SessionManager manages chat sessions
type SessionManager struct {
	sessions map[string]*Session
	mu       sync.RWMutex
}

// NewSessionManager creates a new session manager
func NewSessionManager() *SessionManager {
	return &SessionManager{
		sessions: make(map[string]*Session),
	}
}

// Get retrieves a session by key
func (m *SessionManager) Get(key string) *Session {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.sessions[key]
}

// GetOrCreate gets an existing session or creates a new one
func (m *SessionManager) GetOrCreate(key, channel, chatID string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()

	if session, exists := m.sessions[key]; exists {
		return session
	}

	session := &Session{
		Key:        key,
		Channel:    channel,
		ChatID:     chatID,
		Messages:   make([]Message, 0),
		CreatedAt:  time.Now(),
		LastActive: time.Now(),
		Metadata:   make(map[string]interface{}),
	}
	m.sessions[key] = session
	return session
}

// Delete removes a session
func (m *SessionManager) Delete(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, key)
}

// List returns all sessions
func (m *SessionManager) List() []*Session {
	m.mu.RLock()
	defer m.mu.RUnlock()

	sessions := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	return sessions
}

// Count returns the number of sessions
func (m *SessionManager) Count() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.sessions)
}

// Cleanup removes stale sessions
func (m *SessionManager) Cleanup(maxAge time.Duration) int {
	m.mu.Lock()
	defer m.mu.Unlock()

	cutoff := time.Now().Add(-maxAge)
	removed := 0

	for key, session := range m.sessions {
		if session.LastActive.Before(cutoff) {
			delete(m.sessions, key)
			removed++
		}
	}

	return removed
}
