// Package skills provides a skill system compatible with OpenClaw SKILL.md format
package skills

import (
	"bufio"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// Skill represents a loaded skill
type Skill struct {
	Name        string            `json:"name" yaml:"name"`
	Description string            `json:"description" yaml:"description"`
	Homepage    string            `json:"homepage,omitempty" yaml:"homepage,omitempty"`
	Location    string            `json:"location,omitempty"` // Path to SKILL.md
	Content     string            `json:"content,omitempty"`  // Full markdown content
	Metadata    *SkillMetadata    `json:"metadata,omitempty" yaml:"metadata,omitempty"`
	Frontmatter map[string]string `json:"-"` // Raw frontmatter
}

// SkillMetadata contains OpenClaw-specific metadata
type SkillMetadata struct {
	OpenClaw *OpenClawMeta `json:"openclaw,omitempty" yaml:"openclaw,omitempty"`
}

// OpenClawMeta is the openclaw-specific portion of metadata
type OpenClawMeta struct {
	Always     bool              `json:"always,omitempty" yaml:"always,omitempty"`
	SkillKey   string            `json:"skillKey,omitempty" yaml:"skillKey,omitempty"`
	PrimaryEnv string            `json:"primaryEnv,omitempty" yaml:"primaryEnv,omitempty"`
	Emoji      string            `json:"emoji,omitempty" yaml:"emoji,omitempty"`
	OS         []string          `json:"os,omitempty" yaml:"os,omitempty"`
	Requires   *SkillRequires    `json:"requires,omitempty" yaml:"requires,omitempty"`
	Install    []SkillInstallSpec `json:"install,omitempty" yaml:"install,omitempty"`
}

// SkillRequires defines skill requirements
type SkillRequires struct {
	Bins    []string `json:"bins,omitempty" yaml:"bins,omitempty"`
	AnyBins []string `json:"anyBins,omitempty" yaml:"anyBins,omitempty"`
	Env     []string `json:"env,omitempty" yaml:"env,omitempty"`
	Config  []string `json:"config,omitempty" yaml:"config,omitempty"`
}

// SkillInstallSpec defines how to install a skill
type SkillInstallSpec struct {
	ID              string   `json:"id,omitempty" yaml:"id,omitempty"`
	Kind            string   `json:"kind" yaml:"kind"` // brew, node, go, uv, download
	Label           string   `json:"label,omitempty" yaml:"label,omitempty"`
	Bins            []string `json:"bins,omitempty" yaml:"bins,omitempty"`
	OS              []string `json:"os,omitempty" yaml:"os,omitempty"`
	Formula         string   `json:"formula,omitempty" yaml:"formula,omitempty"`
	Package         string   `json:"package,omitempty" yaml:"package,omitempty"`
	Module          string   `json:"module,omitempty" yaml:"module,omitempty"`
	URL             string   `json:"url,omitempty" yaml:"url,omitempty"`
	Archive         string   `json:"archive,omitempty" yaml:"archive,omitempty"`
	Extract         bool     `json:"extract,omitempty" yaml:"extract,omitempty"`
	StripComponents int      `json:"stripComponents,omitempty" yaml:"stripComponents,omitempty"`
	TargetDir       string   `json:"targetDir,omitempty" yaml:"targetDir,omitempty"`
}

// Manager manages skill loading and resolution
type Manager struct {
	skills     map[string]*Skill
	skillDirs  []string
	mu         sync.RWMutex
	logger     *slog.Logger
}

// NewManager creates a new skill manager
func NewManager(logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	return &Manager{
		skills:    make(map[string]*Skill),
		skillDirs: []string{},
		logger:    logger.With("component", "skills"),
	}
}

// AddSkillDir adds a directory to scan for skills
func (m *Manager) AddSkillDir(dir string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.skillDirs = append(m.skillDirs, dir)
}

// LoadAll loads all skills from configured directories
func (m *Manager) LoadAll() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, dir := range m.skillDirs {
		if err := m.loadFromDir(dir); err != nil {
			m.logger.Warn("Failed to load skills from directory", "dir", dir, "error", err)
		}
	}

	m.logger.Info("Skills loaded", "count", len(m.skills))
	return nil
}

func (m *Manager) loadFromDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		skillPath := filepath.Join(dir, entry.Name(), "SKILL.md")
		if _, err := os.Stat(skillPath); os.IsNotExist(err) {
			continue
		}

		skill, err := m.loadSkillFile(skillPath)
		if err != nil {
			m.logger.Warn("Failed to load skill", "path", skillPath, "error", err)
			continue
		}

		// Use directory name if skill name not in frontmatter
		if skill.Name == "" {
			skill.Name = entry.Name()
		}

		m.skills[skill.Name] = skill
		m.logger.Debug("Loaded skill", "name", skill.Name, "path", skillPath)
	}

	return nil
}

func (m *Manager) loadSkillFile(path string) (*Skill, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	skill := &Skill{
		Location:    path,
		Frontmatter: make(map[string]string),
	}

	// Parse frontmatter
	lines := strings.Split(string(content), "\n")
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		// Find closing ---
		endIdx := -1
		for i := 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "---" {
				endIdx = i
				break
			}
		}

		if endIdx > 0 {
			frontmatterLines := lines[1:endIdx]
			frontmatterStr := strings.Join(frontmatterLines, "\n")

			// Parse YAML frontmatter
			var fm struct {
				Name        string `yaml:"name"`
				Description string `yaml:"description"`
				Homepage    string `yaml:"homepage"`
				Metadata    string `yaml:"metadata"` // JSON string in OpenClaw format
			}

			if err := yaml.Unmarshal([]byte(frontmatterStr), &fm); err == nil {
				skill.Name = fm.Name
				skill.Description = fm.Description
				skill.Homepage = fm.Homepage

				// Parse metadata JSON if present
				if fm.Metadata != "" {
					var meta SkillMetadata
					// Try to parse as YAML (which is superset of JSON)
					if err := yaml.Unmarshal([]byte(fm.Metadata), &meta); err == nil {
						skill.Metadata = &meta
					}
				}
			}

			// Store raw frontmatter values
			scanner := bufio.NewScanner(strings.NewReader(frontmatterStr))
			for scanner.Scan() {
				line := scanner.Text()
				if idx := strings.Index(line, ":"); idx > 0 {
					key := strings.TrimSpace(line[:idx])
					value := strings.TrimSpace(line[idx+1:])
					skill.Frontmatter[key] = value
				}
			}

			// Content is everything after frontmatter
			skill.Content = strings.Join(lines[endIdx+1:], "\n")
		} else {
			skill.Content = string(content)
		}
	} else {
		skill.Content = string(content)
	}

	return skill, nil
}

// Get returns a skill by name
func (m *Manager) Get(name string) (*Skill, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	skill, ok := m.skills[name]
	return skill, ok
}

// List returns all loaded skills
func (m *Manager) List() []*Skill {
	m.mu.RLock()
	defer m.mu.RUnlock()

	skills := make([]*Skill, 0, len(m.skills))
	for _, skill := range m.skills {
		skills = append(skills, skill)
	}
	return skills
}

// ListEligible returns skills that meet requirements
func (m *Manager) ListEligible(ctx *EligibilityContext) []*Skill {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var eligible []*Skill
	for _, skill := range m.skills {
		if m.isEligible(skill, ctx) {
			eligible = append(eligible, skill)
		}
	}
	return eligible
}

// EligibilityContext provides context for checking skill eligibility
type EligibilityContext struct {
	Platforms []string
	HasBin    func(string) bool
	HasEnv    func(string) bool
}

func (m *Manager) isEligible(skill *Skill, ctx *EligibilityContext) bool {
	if skill.Metadata == nil || skill.Metadata.OpenClaw == nil {
		return true // No requirements = eligible
	}

	meta := skill.Metadata.OpenClaw

	// Check OS
	if len(meta.OS) > 0 && ctx != nil && len(ctx.Platforms) > 0 {
		found := false
		for _, os := range meta.OS {
			for _, platform := range ctx.Platforms {
				if strings.EqualFold(os, platform) {
					found = true
					break
				}
			}
		}
		if !found {
			return false
		}
	}

	// Check required binaries
	if meta.Requires != nil && ctx != nil && ctx.HasBin != nil {
		for _, bin := range meta.Requires.Bins {
			if !ctx.HasBin(bin) {
				return false
			}
		}

		// Check anyBins - at least one must exist
		if len(meta.Requires.AnyBins) > 0 {
			found := false
			for _, bin := range meta.Requires.AnyBins {
				if ctx.HasBin(bin) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}

		// Check required env vars
		if ctx.HasEnv != nil {
			for _, env := range meta.Requires.Env {
				if !ctx.HasEnv(env) {
					return false
				}
			}
		}
	}

	return true
}

// BuildPrompt builds the skills prompt for the agent
func (m *Manager) BuildPrompt(ctx *EligibilityContext) string {
	skills := m.ListEligible(ctx)
	if len(skills) == 0 {
		return ""
	}

	var sb strings.Builder
	sb.WriteString("## Skills (mandatory)\n")
	sb.WriteString("Before replying: scan <available_skills> <description> entries.\n")
	sb.WriteString("- If exactly one skill clearly applies: read its SKILL.md at <location> with `read`, then follow it.\n")
	sb.WriteString("- If multiple could apply: choose the most specific one, then read/follow it.\n")
	sb.WriteString("- If none clearly apply: do not read any SKILL.md.\n")
	sb.WriteString("Constraints: never read more than one skill up front; only read after selecting.\n\n")
	sb.WriteString("<available_skills>\n")

	for _, skill := range skills {
		sb.WriteString("  <skill>\n")
		sb.WriteString(fmt.Sprintf("    <name>%s</name>\n", skill.Name))
		sb.WriteString(fmt.Sprintf("    <description>%s</description>\n", skill.Description))
		sb.WriteString(fmt.Sprintf("    <location>%s</location>\n", skill.Location))
		sb.WriteString("  </skill>\n")
	}

	sb.WriteString("</available_skills>\n")
	return sb.String()
}

// FindByDescription finds skills matching a description/query
func (m *Manager) FindByDescription(query string) []*Skill {
	m.mu.RLock()
	defer m.mu.RUnlock()

	query = strings.ToLower(query)
	var matches []*Skill

	for _, skill := range m.skills {
		// Check name
		if strings.Contains(strings.ToLower(skill.Name), query) {
			matches = append(matches, skill)
			continue
		}
		// Check description
		if strings.Contains(strings.ToLower(skill.Description), query) {
			matches = append(matches, skill)
			continue
		}
	}

	return matches
}

// ResolveSkillDir resolves a skill's directory from its SKILL.md path
func ResolveSkillDir(skillPath string) string {
	return filepath.Dir(skillPath)
}

// ResolveRelativePath resolves a path relative to a skill's directory
func ResolveRelativePath(skillPath, relativePath string) string {
	skillDir := ResolveSkillDir(skillPath)
	return filepath.Join(skillDir, relativePath)
}

// ExtractCodeBlocks extracts code blocks from skill content
func ExtractCodeBlocks(content string) []CodeBlock {
	var blocks []CodeBlock

	// Match ```lang\n...\n```
	re := regexp.MustCompile("(?s)```(\\w*)\\n(.*?)```")
	matches := re.FindAllStringSubmatch(content, -1)

	for _, match := range matches {
		blocks = append(blocks, CodeBlock{
			Language: match[1],
			Code:     strings.TrimSpace(match[2]),
		})
	}

	return blocks
}

// CodeBlock represents a code block in skill content
type CodeBlock struct {
	Language string
	Code     string
}
