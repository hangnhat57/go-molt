package gateway

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/hangnhat57/go-molt/internal/config"
)

// ChannelMessage represents an incoming message from a channel
type ChannelMessage struct {
	Channel   string                 `json:"channel"`
	ChatID    string                 `json:"chatId"`
	MessageID string                 `json:"messageId"`
	From      string                 `json:"from"`
	FromID    string                 `json:"fromId"`
	Text      string                 `json:"text"`
	Media     []MediaAttachment      `json:"media,omitempty"`
	ReplyTo   string                 `json:"replyTo,omitempty"`
	Metadata  map[string]interface{} `json:"metadata,omitempty"`
}

// MediaAttachment represents a media attachment
type MediaAttachment struct {
	Type     string `json:"type"` // image, video, audio, document
	URL      string `json:"url,omitempty"`
	Path     string `json:"path,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
	Size     int64  `json:"size,omitempty"`
}

// OutgoingMessage represents an outgoing message to a channel
type OutgoingMessage struct {
	ChatID    string            `json:"chatId"`
	Text      string            `json:"text"`
	ReplyTo   string            `json:"replyTo,omitempty"`
	Media     []MediaAttachment `json:"media,omitempty"`
	ParseMode string            `json:"parseMode,omitempty"` // markdown, html
}

// Channel is the interface that all channel adapters must implement
type Channel interface {
	// ID returns the channel identifier
	ID() string

	// Name returns a human-readable name
	Name() string

	// Start initializes and starts the channel
	Start(ctx context.Context) error

	// Stop gracefully stops the channel
	Stop() error

	// Send sends a message through the channel
	Send(msg *OutgoingMessage) error

	// SetMessageHandler sets the handler for incoming messages
	SetMessageHandler(handler func(*ChannelMessage))

	// Status returns the channel status
	Status() ChannelStatus
}

// ChannelStatus represents the status of a channel
type ChannelStatus struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
	Error     string `json:"error,omitempty"`
}

// ChannelManager manages channel adapters
type ChannelManager struct {
	channels map[string]Channel
	msgCh    chan *ChannelMessage
	mu       sync.RWMutex
	cfg      *config.Config
	logger   *slog.Logger
}

// NewChannelManager creates a new channel manager
func NewChannelManager(cfg *config.Config) *ChannelManager {
	return &ChannelManager{
		channels: make(map[string]Channel),
		msgCh:    make(chan *ChannelMessage, 100),
		cfg:      cfg,
		logger:   slog.Default().With("component", "channels"),
	}
}

// Register adds a channel adapter
func (m *ChannelManager) Register(ch Channel) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ch.SetMessageHandler(func(msg *ChannelMessage) {
		m.msgCh <- msg
	})

	m.channels[ch.ID()] = ch
	m.logger.Info("Registered channel", "id", ch.ID(), "name", ch.Name())
}

// StartAll starts all registered channels
func (m *ChannelManager) StartAll(ctx context.Context) error {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for id, ch := range m.channels {
		if err := ch.Start(ctx); err != nil {
			m.logger.Error("Failed to start channel", "id", id, "error", err)
			// Continue starting other channels
		} else {
			m.logger.Info("Started channel", "id", id)
		}
	}

	return nil
}

// StopAll stops all registered channels
func (m *ChannelManager) StopAll() {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for id, ch := range m.channels {
		if err := ch.Stop(); err != nil {
			m.logger.Error("Failed to stop channel", "id", id, "error", err)
		}
	}
}

// Send sends a message through a specific channel
func (m *ChannelManager) Send(channelID string, msg *OutgoingMessage) error {
	m.mu.RLock()
	ch, exists := m.channels[channelID]
	m.mu.RUnlock()

	if !exists {
		return fmt.Errorf("channel not found: %s", channelID)
	}

	return ch.Send(msg)
}

// Messages returns the channel for incoming messages
func (m *ChannelManager) Messages() <-chan *ChannelMessage {
	return m.msgCh
}

// List returns status of all channels
func (m *ChannelManager) List() []ChannelStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()

	statuses := make([]ChannelStatus, 0, len(m.channels))
	for _, ch := range m.channels {
		statuses = append(statuses, ch.Status())
	}
	return statuses
}

// Get returns a channel by ID
func (m *ChannelManager) Get(id string) (Channel, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ch, exists := m.channels[id]
	return ch, exists
}
