package browser

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hangnhat57/go-molt/internal/tools"
)

// RegisterTools registers browser tools with the tool registry
func RegisterTools(registry *tools.Registry, controller *Controller) {
	registry.Register(NewNavigateTool(controller))
	registry.Register(NewScreenshotTool(controller))
	registry.Register(NewSnapshotTool(controller))
	registry.Register(NewClickTool(controller))
	registry.Register(NewTypeTool(controller))
	registry.Register(NewEvaluateTool(controller))
}

// NewNavigateTool creates the browser navigate tool
func NewNavigateTool(c *Controller) *tools.Tool {
	return &tools.Tool{
		Name:        "browser_navigate",
		Description: "Navigate to a URL in the browser. Returns page title.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"url": map[string]interface{}{
					"type":        "string",
					"description": "URL to navigate to",
				},
				"tabId": map[string]interface{}{
					"type":        "string",
					"description": "Tab ID (optional, creates new tab if empty)",
				},
			},
			"required": []string{"url"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			url, _ := args["url"].(string)
			tabID, _ := args["tabId"].(string)

			if url == "" {
				return "", fmt.Errorf("url is required")
			}

			tab, err := c.Navigate(url, tabID)
			if err != nil {
				return "", err
			}

			return fmt.Sprintf("Navigated to: %s\nTitle: %s\nTab ID: %s", tab.URL, tab.Title, tab.ID), nil
		},
	}
}

// NewScreenshotTool creates the browser screenshot tool
func NewScreenshotTool(c *Controller) *tools.Tool {
	return &tools.Tool{
		Name:        "browser_screenshot",
		Description: "Take a screenshot of the current page. Returns base64 encoded PNG.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"tabId": map[string]interface{}{
					"type":        "string",
					"description": "Tab ID (optional, uses active tab)",
				},
				"fullPage": map[string]interface{}{
					"type":        "boolean",
					"description": "Capture full page (default: false)",
				},
			},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			tabID, _ := args["tabId"].(string)
			fullPage, _ := args["fullPage"].(bool)

			data, err := c.ScreenshotBase64(tabID, fullPage)
			if err != nil {
				return "", err
			}

			// Return as data URL for easy display
			return fmt.Sprintf("data:image/png;base64,%s", data), nil
		},
	}
}

// NewSnapshotTool creates the browser snapshot tool
func NewSnapshotTool(c *Controller) *tools.Tool {
	return &tools.Tool{
		Name:        "browser_snapshot",
		Description: "Get the current page content as text. Useful for reading page content.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"tabId": map[string]interface{}{
					"type":        "string",
					"description": "Tab ID (optional, uses active tab)",
				},
			},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			tabID, _ := args["tabId"].(string)

			snapshot, err := c.GetSnapshot(tabID)
			if err != nil {
				return "", err
			}

			result, _ := json.MarshalIndent(snapshot, "", "  ")
			return string(result), nil
		},
	}
}

// NewClickTool creates the browser click tool
func NewClickTool(c *Controller) *tools.Tool {
	return &tools.Tool{
		Name:        "browser_click",
		Description: "Click an element on the page using CSS selector.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"selector": map[string]interface{}{
					"type":        "string",
					"description": "CSS selector of element to click",
				},
				"tabId": map[string]interface{}{
					"type":        "string",
					"description": "Tab ID (optional)",
				},
			},
			"required": []string{"selector"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			selector, _ := args["selector"].(string)
			tabID, _ := args["tabId"].(string)

			if selector == "" {
				return "", fmt.Errorf("selector is required")
			}

			if err := c.Click(tabID, selector); err != nil {
				return "", err
			}

			return fmt.Sprintf("Clicked element: %s", selector), nil
		},
	}
}

// NewTypeTool creates the browser type tool
func NewTypeTool(c *Controller) *tools.Tool {
	return &tools.Tool{
		Name:        "browser_type",
		Description: "Type text into an input element.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"selector": map[string]interface{}{
					"type":        "string",
					"description": "CSS selector of input element",
				},
				"text": map[string]interface{}{
					"type":        "string",
					"description": "Text to type",
				},
				"tabId": map[string]interface{}{
					"type":        "string",
					"description": "Tab ID (optional)",
				},
			},
			"required": []string{"selector", "text"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			selector, _ := args["selector"].(string)
			text, _ := args["text"].(string)
			tabID, _ := args["tabId"].(string)

			if selector == "" || text == "" {
				return "", fmt.Errorf("selector and text are required")
			}

			if err := c.Type(tabID, selector, text); err != nil {
				return "", err
			}

			return fmt.Sprintf("Typed into %s: %s", selector, text), nil
		},
	}
}

// NewEvaluateTool creates the browser evaluate (JavaScript) tool
func NewEvaluateTool(c *Controller) *tools.Tool {
	return &tools.Tool{
		Name:        "browser_evaluate",
		Description: "Execute JavaScript code in the browser and return the result.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"script": map[string]interface{}{
					"type":        "string",
					"description": "JavaScript code to execute",
				},
				"tabId": map[string]interface{}{
					"type":        "string",
					"description": "Tab ID (optional)",
				},
			},
			"required": []string{"script"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			script, _ := args["script"].(string)
			tabID, _ := args["tabId"].(string)

			if script == "" {
				return "", fmt.Errorf("script is required")
			}

			result, err := c.Evaluate(tabID, script)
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
