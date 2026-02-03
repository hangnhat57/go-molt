// Package llm provides interfaces and implementations for LLM providers
package llm

import (
	"context"
	"io"
)

// Provider is the interface for LLM providers
type Provider interface {
	// ID returns the provider identifier
	ID() string

	// Chat sends a chat completion request
	Chat(ctx context.Context, req *ChatRequest) (*ChatResponse, error)

	// ChatStream sends a streaming chat completion request
	ChatStream(ctx context.Context, req *ChatRequest) (ChatStream, error)
}

// ChatRequest represents a chat completion request
type ChatRequest struct {
	Model       string         `json:"model"`
	Messages    []ChatMessage  `json:"messages"`
	Temperature *float64       `json:"temperature,omitempty"`
	MaxTokens   *int           `json:"max_tokens,omitempty"`
	Tools       []Tool         `json:"tools,omitempty"`
	ToolChoice  interface{}    `json:"tool_choice,omitempty"` // auto, none, or specific tool
	System      string         `json:"system,omitempty"`
	Thinking    *ThinkingLevel `json:"thinking,omitempty"`
}

// ThinkingLevel controls extended thinking/reasoning
type ThinkingLevel struct {
	Level string `json:"level"` // off, low, medium, high
}

// ChatMessage represents a message in the conversation
type ChatMessage struct {
	Role       string      `json:"role"` // system, user, assistant, tool
	Content    interface{} `json:"content"` // string or []ContentBlock
	Name       string      `json:"name,omitempty"`
	ToolCallID string      `json:"tool_call_id,omitempty"`
	ToolCalls  []ToolCall  `json:"tool_calls,omitempty"`
}

// ContentBlock represents a content block (for multi-modal)
type ContentBlock struct {
	Type   string      `json:"type"` // text, image, image_url
	Text   string      `json:"text,omitempty"`
	Source *ImageSource `json:"source,omitempty"`
}

// ImageSource represents an image source
type ImageSource struct {
	Type      string `json:"type"` // base64, url
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

// Tool represents a tool/function that can be called
type Tool struct {
	Type     string       `json:"type"` // function
	Function FunctionDef  `json:"function"`
}

// FunctionDef defines a function tool
type FunctionDef struct {
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	Parameters  interface{} `json:"parameters,omitempty"` // JSON Schema
}

// ToolCall represents a tool invocation by the model
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"` // function
	Function FunctionCall `json:"function"`
}

// FunctionCall represents a function call
type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"` // JSON string
}

// ChatResponse represents a chat completion response
type ChatResponse struct {
	ID           string       `json:"id"`
	Model        string       `json:"model"`
	Message      ChatMessage  `json:"message"`
	FinishReason string       `json:"finish_reason"` // stop, tool_calls, length
	Usage        *Usage       `json:"usage,omitempty"`
	Thinking     string       `json:"thinking,omitempty"`
}

// Usage represents token usage
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// ChatStream is the interface for streaming responses
type ChatStream interface {
	// Recv receives the next chunk
	Recv() (*StreamChunk, error)

	// Close closes the stream
	Close() error
}

// StreamChunk represents a chunk in a streaming response
type StreamChunk struct {
	ID      string `json:"id,omitempty"`
	Type    string `json:"type"` // text, tool_call, thinking, done
	Text    string `json:"text,omitempty"`
	Tool    *ToolCall `json:"tool,omitempty"`
	Finish  string `json:"finish,omitempty"`
}

// ErrStream wraps streaming errors
type ErrStream struct {
	Err error
}

func (e *ErrStream) Error() string {
	return e.Err.Error()
}

func (e *ErrStream) Unwrap() error {
	return e.Err
}

// IsEOF checks if the error is end of stream
func IsEOF(err error) bool {
	return err == io.EOF
}
