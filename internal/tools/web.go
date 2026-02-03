package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// NewWebSearchTool creates a web search tool using Brave Search API
func NewWebSearchTool(apiKey string) *Tool {
	return &Tool{
		Name:        "web_search",
		Description: "Search the web using Brave Search API. Returns titles, URLs, and snippets.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"query": map[string]interface{}{
					"type":        "string",
					"description": "Search query string",
				},
				"count": map[string]interface{}{
					"type":        "number",
					"description": "Number of results (1-10, default 5)",
				},
			},
			"required": []string{"query"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			query, _ := args["query"].(string)
			if query == "" {
				return "", fmt.Errorf("query is required")
			}

			count := 5
			if c, ok := args["count"].(float64); ok {
				count = int(c)
				if count < 1 {
					count = 1
				} else if count > 10 {
					count = 10
				}
			}

			searchURL := fmt.Sprintf(
				"https://api.search.brave.com/res/v1/web/search?q=%s&count=%d",
				url.QueryEscape(query),
				count,
			)

			req, err := http.NewRequestWithContext(ctx, "GET", searchURL, nil)
			if err != nil {
				return "", err
			}

			req.Header.Set("Accept", "application/json")
			req.Header.Set("X-Subscription-Token", apiKey)

			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return "", fmt.Errorf("search request failed: %w", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				body, _ := io.ReadAll(resp.Body)
				return "", fmt.Errorf("search API error: %s - %s", resp.Status, string(body))
			}

			var result braveSearchResult
			if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
				return "", fmt.Errorf("failed to parse search results: %w", err)
			}

			var sb strings.Builder
			for i, item := range result.Web.Results {
				sb.WriteString(fmt.Sprintf("%d. **%s**\n", i+1, item.Title))
				sb.WriteString(fmt.Sprintf("   URL: %s\n", item.URL))
				if item.Description != "" {
					sb.WriteString(fmt.Sprintf("   %s\n", item.Description))
				}
				sb.WriteString("\n")
			}

			if sb.Len() == 0 {
				return "No results found.", nil
			}

			return sb.String(), nil
		},
	}
}

type braveSearchResult struct {
	Web struct {
		Results []struct {
			Title       string `json:"title"`
			URL         string `json:"url"`
			Description string `json:"description"`
		} `json:"results"`
	} `json:"web"`
}

// NewWebFetchTool creates a tool to fetch and extract content from URLs
func NewWebFetchTool() *Tool {
	return &Tool{
		Name:        "web_fetch",
		Description: "Fetch and extract readable content from a URL (HTML → text).",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"url": map[string]interface{}{
					"type":        "string",
					"description": "URL to fetch",
				},
				"maxChars": map[string]interface{}{
					"type":        "number",
					"description": "Maximum characters to return (default 50000)",
				},
			},
			"required": []string{"url"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			urlStr, _ := args["url"].(string)
			if urlStr == "" {
				return "", fmt.Errorf("url is required")
			}

			maxChars := 50000
			if m, ok := args["maxChars"].(float64); ok {
				maxChars = int(m)
			}

			req, err := http.NewRequestWithContext(ctx, "GET", urlStr, nil)
			if err != nil {
				return "", err
			}

			req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; GoClaw/1.0)")

			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return "", fmt.Errorf("fetch failed: %w", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				return "", fmt.Errorf("HTTP error: %s", resp.Status)
			}

			contentType := resp.Header.Get("Content-Type")
			if !strings.Contains(contentType, "text/html") {
				// Not HTML, just return raw text
				body, err := io.ReadAll(io.LimitReader(resp.Body, int64(maxChars)))
				if err != nil {
					return "", err
				}
				return string(body), nil
			}

			// Parse HTML and extract text
			doc, err := html.Parse(resp.Body)
			if err != nil {
				return "", fmt.Errorf("failed to parse HTML: %w", err)
			}

			text := extractText(doc)
			if len(text) > maxChars {
				text = text[:maxChars] + "\n\n[Truncated]"
			}

			return text, nil
		},
	}
}

func extractText(n *html.Node) string {
	var sb strings.Builder
	var extract func(*html.Node)

	extract = func(n *html.Node) {
		if n.Type == html.TextNode {
			text := strings.TrimSpace(n.Data)
			if text != "" {
				sb.WriteString(text)
				sb.WriteString(" ")
			}
		}

		// Skip script, style, nav, footer, header
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "nav", "footer", "header", "aside":
				return
			case "p", "div", "br", "h1", "h2", "h3", "h4", "h5", "h6", "li":
				sb.WriteString("\n")
			}
		}

		for c := n.FirstChild; c != nil; c = c.NextSibling {
			extract(c)
		}
	}

	extract(n)
	return strings.TrimSpace(sb.String())
}
