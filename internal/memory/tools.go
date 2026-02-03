package memory

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hangnhat57/go-molt/internal/tools"
)

// RegisterTools registers memory tools
func RegisterTools(registry *tools.Registry, mem *Memory) {
	registry.Register(NewMemorySearchTool(mem))
	registry.Register(NewMemoryGetTool(mem))
}

// NewMemorySearchTool creates the memory search tool
func NewMemorySearchTool(m *Memory) *tools.Tool {
	return &tools.Tool{
		Name:        "memory_search",
		Description: "Semantically search MEMORY.md + memory/*.md before answering questions about prior work, decisions, dates, people, preferences, or todos.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"query": map[string]interface{}{
					"type":        "string",
					"description": "Search query",
				},
				"maxResults": map[string]interface{}{
					"type":        "number",
					"description": "Maximum results to return (default 10)",
				},
			},
			"required": []string{"query"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			query, _ := args["query"].(string)
			if query == "" {
				return "", fmt.Errorf("query is required")
			}

			maxResults := 10
			if m, ok := args["maxResults"].(float64); ok {
				maxResults = int(m)
			}

			results, err := m.Search(ctx, query, maxResults)
			if err != nil {
				return "", err
			}

			if len(results) == 0 {
				return "No matching memories found.", nil
			}

			data, _ := json.MarshalIndent(results, "", "  ")
			return string(data), nil
		},
	}
}

// NewMemoryGetTool creates the memory get tool
func NewMemoryGetTool(m *Memory) *tools.Tool {
	return &tools.Tool{
		Name:        "memory_get",
		Description: "Read snippet from MEMORY.md, memory/*.md with optional from/lines parameters.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"path": map[string]interface{}{
					"type":        "string",
					"description": "Path to memory file (relative to workspace)",
				},
				"from": map[string]interface{}{
					"type":        "number",
					"description": "Starting line number (1-indexed)",
				},
				"lines": map[string]interface{}{
					"type":        "number",
					"description": "Number of lines to read",
				},
			},
			"required": []string{"path"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			path, _ := args["path"].(string)
			if path == "" {
				return "", fmt.Errorf("path is required")
			}

			from := 0
			if f, ok := args["from"].(float64); ok {
				from = int(f)
			}

			lines := 0
			if l, ok := args["lines"].(float64); ok {
				lines = int(l)
			}

			content, err := m.Get(path, from, lines)
			if err != nil {
				return "", err
			}

			return content, nil
		},
	}
}
