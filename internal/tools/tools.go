// Package tools provides tool definitions and execution
package tools

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Tool represents a callable tool
type Tool struct {
	Name        string
	Description string
	Parameters  interface{} // JSON Schema
	Execute     func(ctx context.Context, args map[string]interface{}) (string, error)
}

// Registry holds available tools
type Registry struct {
	tools map[string]*Tool
}

// NewRegistry creates a new tool registry
func NewRegistry() *Registry {
	return &Registry{
		tools: make(map[string]*Tool),
	}
}

// Register adds a tool to the registry
func (r *Registry) Register(tool *Tool) {
	r.tools[tool.Name] = tool
}

// Get retrieves a tool by name
func (r *Registry) Get(name string) (*Tool, bool) {
	tool, exists := r.tools[name]
	return tool, exists
}

// List returns all registered tools
func (r *Registry) List() []*Tool {
	tools := make([]*Tool, 0, len(r.tools))
	for _, t := range r.tools {
		tools = append(tools, t)
	}
	return tools
}

// RegisterDefaults registers the default set of tools
func (r *Registry) RegisterDefaults(workspaceDir string) {
	r.Register(NewExecTool())
	r.Register(NewReadTool(workspaceDir))
	r.Register(NewWriteTool(workspaceDir))
	r.Register(NewEditTool(workspaceDir))
}

// NewExecTool creates the exec (shell command) tool
func NewExecTool() *Tool {
	return &Tool{
		Name:        "exec",
		Description: "Execute a shell command. Returns stdout/stderr and exit code.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"command": map[string]interface{}{
					"type":        "string",
					"description": "The shell command to execute",
				},
				"workdir": map[string]interface{}{
					"type":        "string",
					"description": "Working directory for the command",
				},
				"timeout": map[string]interface{}{
					"type":        "number",
					"description": "Timeout in seconds (default 30)",
				},
			},
			"required": []string{"command"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			command, _ := args["command"].(string)
			if command == "" {
				return "", fmt.Errorf("command is required")
			}

			timeout := 30.0
			if t, ok := args["timeout"].(float64); ok {
				timeout = t
			}

			ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
			defer cancel()

			cmd := exec.CommandContext(ctx, "sh", "-c", command)

			if workdir, ok := args["workdir"].(string); ok && workdir != "" {
				cmd.Dir = workdir
			}

			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr

			err := cmd.Run()

			var result strings.Builder
			if stdout.Len() > 0 {
				result.WriteString(stdout.String())
			}
			if stderr.Len() > 0 {
				if result.Len() > 0 {
					result.WriteString("\n")
				}
				result.WriteString(stderr.String())
			}

			if err != nil {
				if ctx.Err() == context.DeadlineExceeded {
					return result.String(), fmt.Errorf("command timed out after %.0fs", timeout)
				}
				return result.String(), fmt.Errorf("command failed: %w", err)
			}

			if result.Len() == 0 {
				return "(no output)", nil
			}

			return result.String(), nil
		},
	}
}

// NewReadTool creates the file read tool
func NewReadTool(workspaceDir string) *Tool {
	return &Tool{
		Name:        "read",
		Description: "Read the contents of a file. Supports text files.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"path": map[string]interface{}{
					"type":        "string",
					"description": "Path to the file (relative to workspace or absolute)",
				},
				"offset": map[string]interface{}{
					"type":        "number",
					"description": "Line number to start reading from (1-indexed)",
				},
				"limit": map[string]interface{}{
					"type":        "number",
					"description": "Maximum number of lines to read",
				},
			},
			"required": []string{"path"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			path, _ := args["path"].(string)
			if path == "" {
				return "", fmt.Errorf("path is required")
			}

			// Resolve path
			if !filepath.IsAbs(path) {
				path = filepath.Join(workspaceDir, path)
			}

			// Expand home directory
			if strings.HasPrefix(path, "~/") {
				home, _ := os.UserHomeDir()
				path = filepath.Join(home, path[2:])
			}

			file, err := os.Open(path)
			if err != nil {
				return "", fmt.Errorf("failed to open file: %w", err)
			}
			defer file.Close()

			// Check file size
			stat, err := file.Stat()
			if err != nil {
				return "", fmt.Errorf("failed to stat file: %w", err)
			}

			if stat.IsDir() {
				return "", fmt.Errorf("path is a directory, not a file")
			}

			// Read with optional offset/limit
			offset := 1
			if o, ok := args["offset"].(float64); ok {
				offset = int(o)
			}

			limit := 2000
			if l, ok := args["limit"].(float64); ok {
				limit = int(l)
			}

			content, err := io.ReadAll(file)
			if err != nil {
				return "", fmt.Errorf("failed to read file: %w", err)
			}

			lines := strings.Split(string(content), "\n")

			// Apply offset
			startLine := offset - 1
			if startLine < 0 {
				startLine = 0
			}
			if startLine >= len(lines) {
				return "", fmt.Errorf("offset %d exceeds file length (%d lines)", offset, len(lines))
			}

			// Apply limit
			endLine := startLine + limit
			if endLine > len(lines) {
				endLine = len(lines)
			}

			result := strings.Join(lines[startLine:endLine], "\n")

			if endLine < len(lines) {
				result += fmt.Sprintf("\n\n[%d more lines in file. Use offset=%d to continue.]", len(lines)-endLine, endLine+1)
			}

			return result, nil
		},
	}
}

// NewWriteTool creates the file write tool
func NewWriteTool(workspaceDir string) *Tool {
	return &Tool{
		Name:        "write",
		Description: "Write content to a file. Creates parent directories if needed.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"path": map[string]interface{}{
					"type":        "string",
					"description": "Path to the file (relative to workspace or absolute)",
				},
				"content": map[string]interface{}{
					"type":        "string",
					"description": "Content to write to the file",
				},
			},
			"required": []string{"path", "content"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			path, _ := args["path"].(string)
			content, _ := args["content"].(string)

			if path == "" {
				return "", fmt.Errorf("path is required")
			}

			// Resolve path
			if !filepath.IsAbs(path) {
				path = filepath.Join(workspaceDir, path)
			}

			// Expand home directory
			if strings.HasPrefix(path, "~/") {
				home, _ := os.UserHomeDir()
				path = filepath.Join(home, path[2:])
			}

			// Create parent directories
			dir := filepath.Dir(path)
			if err := os.MkdirAll(dir, 0755); err != nil {
				return "", fmt.Errorf("failed to create directory: %w", err)
			}

			// Write file
			if err := os.WriteFile(path, []byte(content), 0644); err != nil {
				return "", fmt.Errorf("failed to write file: %w", err)
			}

			return fmt.Sprintf("Successfully wrote %d bytes to %s", len(content), path), nil
		},
	}
}

// NewEditTool creates the file edit tool
func NewEditTool(workspaceDir string) *Tool {
	return &Tool{
		Name:        "edit",
		Description: "Edit a file by replacing exact text. The oldText must match exactly.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"path": map[string]interface{}{
					"type":        "string",
					"description": "Path to the file",
				},
				"oldText": map[string]interface{}{
					"type":        "string",
					"description": "Exact text to find and replace",
				},
				"newText": map[string]interface{}{
					"type":        "string",
					"description": "New text to replace with",
				},
			},
			"required": []string{"path", "oldText", "newText"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			path, _ := args["path"].(string)
			oldText, _ := args["oldText"].(string)
			newText, _ := args["newText"].(string)

			if path == "" {
				return "", fmt.Errorf("path is required")
			}

			// Resolve path
			if !filepath.IsAbs(path) {
				path = filepath.Join(workspaceDir, path)
			}

			if strings.HasPrefix(path, "~/") {
				home, _ := os.UserHomeDir()
				path = filepath.Join(home, path[2:])
			}

			// Read file
			content, err := os.ReadFile(path)
			if err != nil {
				return "", fmt.Errorf("failed to read file: %w", err)
			}

			// Check if oldText exists
			if !strings.Contains(string(content), oldText) {
				return "", fmt.Errorf("oldText not found in file")
			}

			// Replace
			newContent := strings.Replace(string(content), oldText, newText, 1)

			// Write back
			if err := os.WriteFile(path, []byte(newContent), 0644); err != nil {
				return "", fmt.Errorf("failed to write file: %w", err)
			}

			return fmt.Sprintf("Successfully replaced text in %s", path), nil
		},
	}
}
