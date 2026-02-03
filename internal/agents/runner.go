// Package agents provides agent logic and tool execution
package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/hangnhat57/go-molt/internal/config"
	"github.com/hangnhat57/go-molt/internal/tools"
	"github.com/hangnhat57/go-molt/pkg/llm"
)

// Agent represents an AI agent
type Agent struct {
	ID       string
	Config   *config.AgentDef
	Provider llm.Provider
	Tools    *tools.Registry
	Logger   *slog.Logger
}

// NewAgent creates a new agent
func NewAgent(id string, cfg *config.AgentDef, provider llm.Provider, toolsRegistry *tools.Registry) *Agent {
	return &Agent{
		ID:       id,
		Config:   cfg,
		Provider: provider,
		Tools:    toolsRegistry,
		Logger:   slog.Default().With("agent", id),
	}
}

// RunOptions configures an agent run
type RunOptions struct {
	SessionKey  string
	Messages    []llm.ChatMessage
	Model       string
	MaxTurns    int
	OnText      func(text string)
	OnThinking  func(text string)
	OnToolCall  func(name string, args string)
	OnToolResult func(name string, result string)
}

// RunResult contains the result of an agent run
type RunResult struct {
	Response  string
	ToolCalls []ToolExecution
	Usage     *llm.Usage
	Duration  time.Duration
}

// ToolExecution records a tool execution
type ToolExecution struct {
	Name      string
	Args      string
	Result    string
	Error     string
	Duration  time.Duration
}

// Run executes the agent loop
func (a *Agent) Run(ctx context.Context, opts RunOptions) (*RunResult, error) {
	start := time.Now()

	if opts.MaxTurns == 0 {
		opts.MaxTurns = 10
	}

	messages := opts.Messages
	var allToolCalls []ToolExecution
	var totalUsage llm.Usage

	for turn := 0; turn < opts.MaxTurns; turn++ {
		// Build request
		req := &llm.ChatRequest{
			Model:    opts.Model,
			Messages: messages,
			Tools:    a.buildToolDefinitions(),
		}

		// Call LLM
		a.Logger.Debug("Calling LLM", "turn", turn, "model", req.Model)

		var resp *llm.ChatResponse
		var err error

		if opts.OnText != nil {
			// Use streaming
			stream, err := a.Provider.ChatStream(ctx, req)
			if err != nil {
				return nil, fmt.Errorf("LLM stream error: %w", err)
			}

			resp, err = a.handleStream(stream, opts.OnText, opts.OnThinking)
			if err != nil {
				return nil, fmt.Errorf("stream handling error: %w", err)
			}
		} else {
			// Non-streaming
			resp, err = a.Provider.Chat(ctx, req)
			if err != nil {
				return nil, fmt.Errorf("LLM error: %w", err)
			}
		}

		// Accumulate usage
		if resp.Usage != nil {
			totalUsage.PromptTokens += resp.Usage.PromptTokens
			totalUsage.CompletionTokens += resp.Usage.CompletionTokens
			totalUsage.TotalTokens += resp.Usage.TotalTokens
		}

		// Add assistant message to history
		messages = append(messages, resp.Message)

		// Check for tool calls
		if len(resp.Message.ToolCalls) > 0 {
			// Execute tools
			for _, tc := range resp.Message.ToolCalls {
				if opts.OnToolCall != nil {
					opts.OnToolCall(tc.Function.Name, tc.Function.Arguments)
				}

				toolStart := time.Now()
				result, toolErr := a.executeTool(ctx, tc.Function.Name, tc.Function.Arguments)
				toolDuration := time.Since(toolStart)

				exec := ToolExecution{
					Name:     tc.Function.Name,
					Args:     tc.Function.Arguments,
					Result:   result,
					Duration: toolDuration,
				}
				if toolErr != nil {
					exec.Error = toolErr.Error()
					result = fmt.Sprintf("Error: %s", toolErr)
				}
				allToolCalls = append(allToolCalls, exec)

				if opts.OnToolResult != nil {
					opts.OnToolResult(tc.Function.Name, result)
				}

				// Add tool result to messages
				messages = append(messages, llm.ChatMessage{
					Role:       "tool",
					Content:    result,
					ToolCallID: tc.ID,
				})
			}

			// Continue loop for next LLM call
			continue
		}

		// No tool calls - we're done
		content := ""
		if s, ok := resp.Message.Content.(string); ok {
			content = s
		}

		return &RunResult{
			Response:  content,
			ToolCalls: allToolCalls,
			Usage:     &totalUsage,
			Duration:  time.Since(start),
		}, nil
	}

	return nil, fmt.Errorf("max turns (%d) exceeded", opts.MaxTurns)
}

func (a *Agent) handleStream(stream llm.ChatStream, onText, onThinking func(string)) (*llm.ChatResponse, error) {
	defer stream.Close()

	var content strings.Builder
	var toolCalls []llm.ToolCall

	for {
		chunk, err := stream.Recv()
		if err != nil {
			if llm.IsEOF(err) {
				break
			}
			return nil, err
		}

		switch chunk.Type {
		case "text":
			content.WriteString(chunk.Text)
			if onText != nil {
				onText(chunk.Text)
			}
		case "thinking":
			if onThinking != nil {
				onThinking(chunk.Text)
			}
		case "tool_call":
			if chunk.Tool != nil {
				toolCalls = append(toolCalls, *chunk.Tool)
			}
		}
	}

	return &llm.ChatResponse{
		Message: llm.ChatMessage{
			Role:      "assistant",
			Content:   content.String(),
			ToolCalls: toolCalls,
		},
		FinishReason: "stop",
	}, nil
}

func (a *Agent) buildToolDefinitions() []llm.Tool {
	if a.Tools == nil {
		return nil
	}

	var defs []llm.Tool
	for _, tool := range a.Tools.List() {
		defs = append(defs, llm.Tool{
			Type: "function",
			Function: llm.FunctionDef{
				Name:        tool.Name,
				Description: tool.Description,
				Parameters:  tool.Parameters,
			},
		})
	}
	return defs
}

func (a *Agent) executeTool(ctx context.Context, name, argsJSON string) (string, error) {
	if a.Tools == nil {
		return "", fmt.Errorf("tool not found: %s", name)
	}

	tool, exists := a.Tools.Get(name)
	if !exists {
		return "", fmt.Errorf("tool not found: %s", name)
	}

	var args map[string]interface{}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		return "", fmt.Errorf("invalid tool arguments: %w", err)
	}

	return tool.Execute(ctx, args)
}
