// Package prompt provides dynamic system prompt generation
package prompt

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/hangnhat57/goclaw/internal/skills"
)

// Builder builds dynamic system prompts
type Builder struct {
	workspaceDir string
	skillManager *skills.Manager
	config       *PromptConfig
}

// PromptConfig configures prompt generation
type PromptConfig struct {
	AgentName     string
	Model         string
	Channel       string
	Timezone      string
	EnableMemory  bool
	EnableSkills  bool
	CustomRules   []string
	WorkspaceFiles []string // Files to inject (SOUL.md, USER.md, etc.)
}

// NewBuilder creates a new prompt builder
func NewBuilder(workspaceDir string, skillManager *skills.Manager, config *PromptConfig) *Builder {
	if config == nil {
		config = &PromptConfig{}
	}
	return &Builder{
		workspaceDir: workspaceDir,
		skillManager: skillManager,
		config:       config,
	}
}

// Build generates the complete system prompt
func (b *Builder) Build() string {
	var sections []string

	// Core identity
	sections = append(sections, b.buildHeader())

	// Tools section
	sections = append(sections, b.buildToolsSection())

	// Skills section
	if b.config.EnableSkills && b.skillManager != nil {
		if skillsPrompt := b.skillManager.BuildPrompt(skills.DefaultEligibilityContext()); skillsPrompt != "" {
			sections = append(sections, skillsPrompt)
		}
	}

	// Memory section
	if b.config.EnableMemory {
		sections = append(sections, b.buildMemorySection())
	}

	// Workspace files injection
	if len(b.config.WorkspaceFiles) > 0 {
		sections = append(sections, b.buildWorkspaceInjection())
	}

	// Runtime info
	sections = append(sections, b.buildRuntimeSection())

	// Custom rules
	if len(b.config.CustomRules) > 0 {
		sections = append(sections, b.buildCustomRules())
	}

	// Silent replies
	sections = append(sections, b.buildSilentRepliesSection())

	return strings.Join(sections, "\n\n")
}

func (b *Builder) buildHeader() string {
	name := b.config.AgentName
	if name == "" {
		name = "GoClaw"
	}
	return fmt.Sprintf("You are %s, a personal AI assistant running inside GoClaw gateway.", name)
}

func (b *Builder) buildToolsSection() string {
	return `## Tooling
Tool availability depends on configuration.
- read: Read file contents
- write: Create or overwrite files
- edit: Make precise edits to files
- exec: Run shell commands
- web_search: Search the web
- web_fetch: Fetch and extract content from URLs
- browser: Control web browser (chromedp)
- cron: Manage scheduled jobs
- memory_search: Search memory files
- memory_get: Read memory file snippets
- skills_list: List available skills
- skills_search: Search skills
- skills_info: Get skill details

## Tool Call Style
Default: do not narrate routine, low-risk tool calls.
Narrate only when it helps: multi-step work, complex problems, sensitive actions.
Keep narration brief and value-dense.`
}

func (b *Builder) buildMemorySection() string {
	return `## Memory Recall
Before answering anything about prior work, decisions, dates, people, preferences, or todos:
1. Run memory_search on MEMORY.md + memory/*.md
2. Use memory_get to pull only the needed lines
3. If low confidence after search, say you checked.`
}

func (b *Builder) buildWorkspaceInjection() string {
	var sb strings.Builder
	sb.WriteString("# Project Context\n")
	sb.WriteString("The following workspace files have been loaded:\n\n")

	defaultFiles := []string{"SOUL.md", "USER.md", "AGENTS.md", "TOOLS.md", "MEMORY.md", "IDENTITY.md"}
	
	files := b.config.WorkspaceFiles
	if len(files) == 0 {
		files = defaultFiles
	}

	for _, filename := range files {
		path := filepath.Join(b.workspaceDir, filename)
		content, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			sb.WriteString(fmt.Sprintf("## %s\n[ERROR] Failed to read: %v\n", filename, err))
			continue
		}

		sb.WriteString(fmt.Sprintf("## %s\n%s\n", filename, string(content)))
	}

	return sb.String()
}

func (b *Builder) buildRuntimeSection() string {
	tz := b.config.Timezone
	if tz == "" {
		tz = "UTC"
	}

	channel := b.config.Channel
	if channel == "" {
		channel = "direct"
	}

	model := b.config.Model
	if model == "" {
		model = "default"
	}

	return fmt.Sprintf(`## Runtime
Runtime: agent=main | os=%s (%s) | model=%s | channel=%s
Timezone: %s

## Current Date & Time
Use session_status tool if you need current date/time.`,
		runtime.GOOS, runtime.GOARCH, model, channel, tz)
}

func (b *Builder) buildCustomRules() string {
	var sb strings.Builder
	sb.WriteString("## Custom Rules\n")
	for _, rule := range b.config.CustomRules {
		sb.WriteString("- ")
		sb.WriteString(rule)
		sb.WriteString("\n")
	}
	return sb.String()
}

func (b *Builder) buildSilentRepliesSection() string {
	return `## Silent Replies
When you have nothing to say, respond with ONLY: NO_REPLY
⚠️ Rules:
- It must be your ENTIRE message — nothing else
- Never append it to an actual response
- Never wrap it in markdown or code blocks
❌ Wrong: "Here's help... NO_REPLY"
✅ Right: NO_REPLY`
}

// InjectWorkspaceFile reads and returns content of a workspace file
func (b *Builder) InjectWorkspaceFile(filename string) (string, error) {
	path := filepath.Join(b.workspaceDir, filename)
	content, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(content), nil
}

// GetTodayMemoryPath returns path to today's memory file
func (b *Builder) GetTodayMemoryPath() string {
	today := time.Now().Format("2006-01-02")
	return filepath.Join(b.workspaceDir, "memory", today+".md")
}

// DefaultWorkspaceFiles returns default files to inject
func DefaultWorkspaceFiles() []string {
	return []string{
		"SOUL.md",
		"USER.md", 
		"AGENTS.md",
		"TOOLS.md",
		"IDENTITY.md",
		"MEMORY.md",
	}
}

// QuickPrompt generates a minimal prompt for simple use cases
func QuickPrompt(name, instructions string) string {
	return fmt.Sprintf(`You are %s, a helpful AI assistant.

%s

Be concise and helpful. Use tools when needed.`, name, instructions)
}
