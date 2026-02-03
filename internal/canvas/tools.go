package canvas

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hangnhat57/go-molt/internal/tools"
)

// RegisterTools registers canvas tools
func RegisterTools(registry *tools.Registry, canvas *Canvas) {
	registry.Register(NewCanvasPresentTool(canvas))
	registry.Register(NewCanvasSnapshotTool(canvas))
	registry.Register(NewCanvasEvalTool(canvas))
	registry.Register(NewCanvasHideTool(canvas))
	registry.Register(NewCanvasListTool(canvas))
}

// NewCanvasPresentTool creates the canvas present tool
func NewCanvasPresentTool(c *Canvas) *tools.Tool {
	return &tools.Tool{
		Name:        "canvas_present",
		Description: "Present HTML/markdown content on a canvas. Returns session ID and URL.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"type": map[string]interface{}{
					"type":        "string",
					"description": "Content type: html, markdown",
					"enum":        []string{"html", "markdown"},
				},
				"body": map[string]interface{}{
					"type":        "string",
					"description": "HTML or markdown content",
				},
				"title": map[string]interface{}{
					"type":        "string",
					"description": "Page title",
				},
				"width": map[string]interface{}{
					"type":        "number",
					"description": "Canvas width (default 800)",
				},
				"height": map[string]interface{}{
					"type":        "number",
					"description": "Canvas height (default 600)",
				},
				"css": map[string]interface{}{
					"type":        "string",
					"description": "Custom CSS styles",
				},
				"js": map[string]interface{}{
					"type":        "string",
					"description": "Custom JavaScript",
				},
			},
			"required": []string{"body"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			body, _ := args["body"].(string)
			if body == "" {
				return "", fmt.Errorf("body is required")
			}

			content := &Content{
				Type:  "html",
				Body:  body,
				Title: "Canvas",
			}

			if t, ok := args["type"].(string); ok {
				content.Type = t
			}
			if title, ok := args["title"].(string); ok {
				content.Title = title
			}
			if w, ok := args["width"].(float64); ok {
				content.Width = int(w)
			}
			if h, ok := args["height"].(float64); ok {
				content.Height = int(h)
			}
			if css, ok := args["css"].(string); ok {
				content.CSS = css
			}
			if js, ok := args["js"].(string); ok {
				content.JS = js
			}

			session, err := c.Present("", content)
			if err != nil {
				return "", err
			}

			result := map[string]interface{}{
				"sessionId": session.ID,
				"url":       session.URL,
				"width":     session.Width,
				"height":    session.Height,
			}

			data, _ := json.MarshalIndent(result, "", "  ")
			return string(data), nil
		},
	}
}

// NewCanvasSnapshotTool creates the canvas snapshot tool
func NewCanvasSnapshotTool(c *Canvas) *tools.Tool {
	return &tools.Tool{
		Name:        "canvas_snapshot",
		Description: "Capture a screenshot of the canvas. Returns base64 PNG.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"sessionId": map[string]interface{}{
					"type":        "string",
					"description": "Canvas session ID",
				},
			},
			"required": []string{"sessionId"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			sessionID, _ := args["sessionId"].(string)
			if sessionID == "" {
				return "", fmt.Errorf("sessionId is required")
			}

			base64Data, err := c.SnapshotBase64(sessionID)
			if err != nil {
				return "", err
			}

			return fmt.Sprintf("data:image/png;base64,%s", base64Data), nil
		},
	}
}

// NewCanvasEvalTool creates the canvas eval tool
func NewCanvasEvalTool(c *Canvas) *tools.Tool {
	return &tools.Tool{
		Name:        "canvas_eval",
		Description: "Execute JavaScript in a canvas session.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"sessionId": map[string]interface{}{
					"type":        "string",
					"description": "Canvas session ID",
				},
				"script": map[string]interface{}{
					"type":        "string",
					"description": "JavaScript code to execute",
				},
			},
			"required": []string{"sessionId", "script"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			sessionID, _ := args["sessionId"].(string)
			script, _ := args["script"].(string)

			if sessionID == "" || script == "" {
				return "", fmt.Errorf("sessionId and script are required")
			}

			result, err := c.Eval(sessionID, script)
			if err != nil {
				return "", err
			}

			if result == nil {
				return "undefined", nil
			}

			data, err := json.Marshal(result)
			if err != nil {
				return fmt.Sprintf("%v", result), nil
			}

			return string(data), nil
		},
	}
}

// NewCanvasHideTool creates the canvas hide tool
func NewCanvasHideTool(c *Canvas) *tools.Tool {
	return &tools.Tool{
		Name:        "canvas_hide",
		Description: "Close a canvas session.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"sessionId": map[string]interface{}{
					"type":        "string",
					"description": "Canvas session ID",
				},
			},
			"required": []string{"sessionId"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			sessionID, _ := args["sessionId"].(string)
			if sessionID == "" {
				return "", fmt.Errorf("sessionId is required")
			}

			if err := c.Hide(sessionID); err != nil {
				return "", err
			}

			return fmt.Sprintf("Canvas session %s closed.", sessionID), nil
		},
	}
}

// NewCanvasListTool creates the canvas list tool
func NewCanvasListTool(c *Canvas) *tools.Tool {
	return &tools.Tool{
		Name:        "canvas_list",
		Description: "List all active canvas sessions.",
		Parameters: map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			sessions := c.ListSessions()

			if len(sessions) == 0 {
				return "No active canvas sessions.", nil
			}

			data, _ := json.MarshalIndent(sessions, "", "  ")
			return string(data), nil
		},
	}
}
