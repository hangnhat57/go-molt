// Package browser provides browser automation using chromedp
package browser

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/dom"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// Controller manages browser automation
type Controller struct {
	ctx       context.Context
	cancel    context.CancelFunc
	allocCtx  context.Context
	allocCancel context.CancelFunc
	tabs      map[string]*Tab
	tabsMu    sync.RWMutex
	logger    *slog.Logger
	opts      Options
}

// Options configures the browser controller
type Options struct {
	Headless    bool
	RemoteURL   string // CDP endpoint for existing browser
	UserDataDir string
	Timeout     time.Duration
}

// Tab represents a browser tab
type Tab struct {
	ID       string
	URL      string
	Title    string
	ctx      context.Context
	cancel   context.CancelFunc
}

// NewController creates a new browser controller
func NewController(opts Options) (*Controller, error) {
	if opts.Timeout == 0 {
		opts.Timeout = 30 * time.Second
	}

	c := &Controller{
		tabs:   make(map[string]*Tab),
		logger: slog.Default().With("component", "browser"),
		opts:   opts,
	}

	return c, nil
}

// Start initializes the browser
func (c *Controller) Start(ctx context.Context) error {
	var allocOpts []chromedp.ExecAllocatorOption

	if c.opts.RemoteURL != "" {
		// Connect to existing browser
		c.allocCtx, c.allocCancel = chromedp.NewRemoteAllocator(ctx, c.opts.RemoteURL)
	} else {
		// Launch new browser
		allocOpts = append(chromedp.DefaultExecAllocatorOptions[:],
			chromedp.Flag("headless", c.opts.Headless),
			chromedp.Flag("disable-gpu", true),
			chromedp.Flag("no-sandbox", true),
			chromedp.Flag("disable-dev-shm-usage", true),
		)

		if c.opts.UserDataDir != "" {
			allocOpts = append(allocOpts, chromedp.UserDataDir(c.opts.UserDataDir))
		}

		c.allocCtx, c.allocCancel = chromedp.NewExecAllocator(ctx, allocOpts...)
	}

	c.ctx, c.cancel = chromedp.NewContext(c.allocCtx)

	// Navigate to blank page to initialize
	if err := chromedp.Run(c.ctx, chromedp.Navigate("about:blank")); err != nil {
		return fmt.Errorf("failed to initialize browser: %w", err)
	}

	c.logger.Info("Browser started", "headless", c.opts.Headless)
	return nil
}

// Stop closes the browser
func (c *Controller) Stop() error {
	c.tabsMu.Lock()
	for _, tab := range c.tabs {
		if tab.cancel != nil {
			tab.cancel()
		}
	}
	c.tabs = make(map[string]*Tab)
	c.tabsMu.Unlock()

	if c.cancel != nil {
		c.cancel()
	}
	if c.allocCancel != nil {
		c.allocCancel()
	}

	c.logger.Info("Browser stopped")
	return nil
}

// Navigate opens a URL in a new or existing tab
func (c *Controller) Navigate(url string, tabID string) (*Tab, error) {
	ctx, cancel := chromedp.NewContext(c.ctx)

	var title string
	err := chromedp.Run(ctx,
		chromedp.Navigate(url),
		chromedp.WaitReady("body", chromedp.ByQuery),
		chromedp.Title(&title),
	)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("navigation failed: %w", err)
	}

	if tabID == "" {
		tabID = fmt.Sprintf("tab-%d", time.Now().UnixNano())
	}

	tab := &Tab{
		ID:     tabID,
		URL:    url,
		Title:  title,
		ctx:    ctx,
		cancel: cancel,
	}

	c.tabsMu.Lock()
	c.tabs[tabID] = tab
	c.tabsMu.Unlock()

	c.logger.Debug("Navigated to URL", "url", url, "title", title, "tabId", tabID)
	return tab, nil
}

// Screenshot takes a screenshot of the current page
func (c *Controller) Screenshot(tabID string, fullPage bool) ([]byte, error) {
	tab := c.getTab(tabID)
	if tab == nil {
		return nil, fmt.Errorf("tab not found: %s", tabID)
	}

	var buf []byte
	var err error

	if fullPage {
		err = chromedp.Run(tab.ctx, chromedp.FullScreenshot(&buf, 90))
	} else {
		err = chromedp.Run(tab.ctx, chromedp.CaptureScreenshot(&buf))
	}

	if err != nil {
		return nil, fmt.Errorf("screenshot failed: %w", err)
	}

	return buf, nil
}

// ScreenshotBase64 returns screenshot as base64 string
func (c *Controller) ScreenshotBase64(tabID string, fullPage bool) (string, error) {
	data, err := c.Screenshot(tabID, fullPage)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(data), nil
}

// GetSnapshot returns the page content as text (accessibility tree)
func (c *Controller) GetSnapshot(tabID string) (*Snapshot, error) {
	tab := c.getTab(tabID)
	if tab == nil {
		return nil, fmt.Errorf("tab not found: %s", tabID)
	}

	var url, title string
	var nodes []*cdp.Node

	err := chromedp.Run(tab.ctx,
		chromedp.Location(&url),
		chromedp.Title(&title),
		chromedp.Nodes("body", &nodes, chromedp.ByQuery),
	)
	if err != nil {
		return nil, fmt.Errorf("snapshot failed: %w", err)
	}

	// Extract text content
	var textContent string
	if len(nodes) > 0 {
		err = chromedp.Run(tab.ctx,
			chromedp.ActionFunc(func(ctx context.Context) error {
				node, err := dom.GetDocument().Do(ctx)
				if err != nil {
					return err
				}
				text, err := dom.GetOuterHTML().WithNodeID(node.NodeID).Do(ctx)
				if err != nil {
					return err
				}
				textContent = extractTextFromHTML(text)
				return nil
			}),
		)
		if err != nil {
			c.logger.Warn("Failed to extract text content", "error", err)
		}
	}

	return &Snapshot{
		URL:     url,
		Title:   title,
		Content: textContent,
	}, nil
}

// Snapshot represents a page snapshot
type Snapshot struct {
	URL     string `json:"url"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

// Click clicks an element
func (c *Controller) Click(tabID string, selector string) error {
	tab := c.getTab(tabID)
	if tab == nil {
		return fmt.Errorf("tab not found: %s", tabID)
	}

	return chromedp.Run(tab.ctx,
		chromedp.WaitVisible(selector, chromedp.ByQuery),
		chromedp.Click(selector, chromedp.ByQuery),
	)
}

// Type types text into an element
func (c *Controller) Type(tabID string, selector string, text string) error {
	tab := c.getTab(tabID)
	if tab == nil {
		return fmt.Errorf("tab not found: %s", tabID)
	}

	return chromedp.Run(tab.ctx,
		chromedp.WaitVisible(selector, chromedp.ByQuery),
		chromedp.Clear(selector, chromedp.ByQuery),
		chromedp.SendKeys(selector, text, chromedp.ByQuery),
	)
}

// Submit submits a form
func (c *Controller) Submit(tabID string, selector string) error {
	tab := c.getTab(tabID)
	if tab == nil {
		return fmt.Errorf("tab not found: %s", tabID)
	}

	return chromedp.Run(tab.ctx,
		chromedp.Submit(selector, chromedp.ByQuery),
	)
}

// WaitVisible waits for an element to be visible
func (c *Controller) WaitVisible(tabID string, selector string, timeout time.Duration) error {
	tab := c.getTab(tabID)
	if tab == nil {
		return fmt.Errorf("tab not found: %s", tabID)
	}

	ctx, cancel := context.WithTimeout(tab.ctx, timeout)
	defer cancel()

	return chromedp.Run(ctx,
		chromedp.WaitVisible(selector, chromedp.ByQuery),
	)
}

// Evaluate runs JavaScript and returns the result
func (c *Controller) Evaluate(tabID string, script string) (interface{}, error) {
	tab := c.getTab(tabID)
	if tab == nil {
		return nil, fmt.Errorf("tab not found: %s", tabID)
	}

	var result interface{}
	err := chromedp.Run(tab.ctx,
		chromedp.Evaluate(script, &result),
	)
	if err != nil {
		return nil, fmt.Errorf("eval failed: %w", err)
	}

	return result, nil
}

// PDF generates a PDF of the page
func (c *Controller) PDF(tabID string) ([]byte, error) {
	tab := c.getTab(tabID)
	if tab == nil {
		return nil, fmt.Errorf("tab not found: %s", tabID)
	}

	var buf []byte
	err := chromedp.Run(tab.ctx,
		chromedp.ActionFunc(func(ctx context.Context) error {
			var err error
			buf, _, err = page.PrintToPDF().
				WithPrintBackground(true).
				WithPreferCSSPageSize(true).
				Do(ctx)
			return err
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("PDF generation failed: %w", err)
	}

	return buf, nil
}

// CloseTab closes a tab
func (c *Controller) CloseTab(tabID string) error {
	c.tabsMu.Lock()
	defer c.tabsMu.Unlock()

	tab, exists := c.tabs[tabID]
	if !exists {
		return fmt.Errorf("tab not found: %s", tabID)
	}

	if tab.cancel != nil {
		tab.cancel()
	}
	delete(c.tabs, tabID)

	return nil
}

// ListTabs returns all open tabs
func (c *Controller) ListTabs() []*Tab {
	c.tabsMu.RLock()
	defer c.tabsMu.RUnlock()

	tabs := make([]*Tab, 0, len(c.tabs))
	for _, t := range c.tabs {
		tabs = append(tabs, &Tab{
			ID:    t.ID,
			URL:   t.URL,
			Title: t.Title,
		})
	}
	return tabs
}

func (c *Controller) getTab(tabID string) *Tab {
	c.tabsMu.RLock()
	defer c.tabsMu.RUnlock()

	if tabID == "" {
		// Return first tab if no ID specified
		for _, t := range c.tabs {
			return t
		}
		return nil
	}

	return c.tabs[tabID]
}

// extractTextFromHTML is a simple text extractor
func extractTextFromHTML(html string) string {
	// Simple extraction - remove tags
	var result strings.Builder
	inTag := false
	inScript := false
	inStyle := false

	for i := 0; i < len(html); i++ {
		c := html[i]

		if c == '<' {
			inTag = true
			// Check for script/style
			remaining := strings.ToLower(html[i:])
			if strings.HasPrefix(remaining, "<script") {
				inScript = true
			} else if strings.HasPrefix(remaining, "</script") {
				inScript = false
			} else if strings.HasPrefix(remaining, "<style") {
				inStyle = true
			} else if strings.HasPrefix(remaining, "</style") {
				inStyle = false
			}
			continue
		}

		if c == '>' {
			inTag = false
			continue
		}

		if !inTag && !inScript && !inStyle {
			result.WriteByte(c)
		}
	}

	// Clean up whitespace
	text := result.String()
	lines := strings.Split(text, "\n")
	var cleaned []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			cleaned = append(cleaned, line)
		}
	}

	return strings.Join(cleaned, "\n")
}
