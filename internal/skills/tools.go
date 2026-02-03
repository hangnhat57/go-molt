package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/hangnhat57/go-molt/internal/tools"
)

// RegisterTools registers skill-related tools
func RegisterTools(registry *tools.Registry, manager *Manager) {
	registry.Register(NewSkillsListTool(manager))
	registry.Register(NewSkillsSearchTool(manager))
	registry.Register(NewSkillsInfoTool(manager))
}

// NewSkillsListTool creates a tool to list available skills
func NewSkillsListTool(m *Manager) *tools.Tool {
	return &tools.Tool{
		Name:        "skills_list",
		Description: "List all available skills.",
		Parameters: map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			skills := m.List()

			if len(skills) == 0 {
				return "No skills available.", nil
			}

			type skillInfo struct {
				Name        string `json:"name"`
				Description string `json:"description"`
				Location    string `json:"location"`
				Emoji       string `json:"emoji,omitempty"`
			}

			var result []skillInfo
			for _, skill := range skills {
				info := skillInfo{
					Name:        skill.Name,
					Description: skill.Description,
					Location:    skill.Location,
				}
				if skill.Metadata != nil && skill.Metadata.OpenClaw != nil {
					info.Emoji = skill.Metadata.OpenClaw.Emoji
				}
				result = append(result, info)
			}

			data, _ := json.MarshalIndent(result, "", "  ")
			return string(data), nil
		},
	}
}

// NewSkillsSearchTool creates a tool to search skills
func NewSkillsSearchTool(m *Manager) *tools.Tool {
	return &tools.Tool{
		Name:        "skills_search",
		Description: "Search for skills by name or description.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"query": map[string]interface{}{
					"type":        "string",
					"description": "Search query",
				},
			},
			"required": []string{"query"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			query, _ := args["query"].(string)
			if query == "" {
				return "", fmt.Errorf("query is required")
			}

			skills := m.FindByDescription(query)

			if len(skills) == 0 {
				return fmt.Sprintf("No skills found matching '%s'.", query), nil
			}

			var sb strings.Builder
			sb.WriteString(fmt.Sprintf("Found %d skill(s):\n\n", len(skills)))

			for _, skill := range skills {
				sb.WriteString(fmt.Sprintf("• **%s**", skill.Name))
				if skill.Metadata != nil && skill.Metadata.OpenClaw != nil && skill.Metadata.OpenClaw.Emoji != "" {
					sb.WriteString(fmt.Sprintf(" %s", skill.Metadata.OpenClaw.Emoji))
				}
				sb.WriteString("\n")
				sb.WriteString(fmt.Sprintf("  %s\n", skill.Description))
				sb.WriteString(fmt.Sprintf("  Location: %s\n\n", skill.Location))
			}

			return sb.String(), nil
		},
	}
}

// NewSkillsInfoTool creates a tool to get detailed skill info
func NewSkillsInfoTool(m *Manager) *tools.Tool {
	return &tools.Tool{
		Name:        "skills_info",
		Description: "Get detailed information about a skill, including its content.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name": map[string]interface{}{
					"type":        "string",
					"description": "Skill name",
				},
			},
			"required": []string{"name"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			name, _ := args["name"].(string)
			if name == "" {
				return "", fmt.Errorf("name is required")
			}

			skill, ok := m.Get(name)
			if !ok {
				return fmt.Sprintf("Skill '%s' not found.", name), nil
			}

			type detailedInfo struct {
				Name        string           `json:"name"`
				Description string           `json:"description"`
				Homepage    string           `json:"homepage,omitempty"`
				Location    string           `json:"location"`
				Metadata    *SkillMetadata   `json:"metadata,omitempty"`
				CodeBlocks  []CodeBlock      `json:"codeBlocks,omitempty"`
				Content     string           `json:"content,omitempty"`
			}

			info := detailedInfo{
				Name:        skill.Name,
				Description: skill.Description,
				Homepage:    skill.Homepage,
				Location:    skill.Location,
				Metadata:    skill.Metadata,
				CodeBlocks:  ExtractCodeBlocks(skill.Content),
			}

			// Include truncated content
			if len(skill.Content) > 2000 {
				info.Content = skill.Content[:2000] + "\n\n[Truncated...]"
			} else {
				info.Content = skill.Content
			}

			data, _ := json.MarshalIndent(info, "", "  ")
			return string(data), nil
		},
	}
}

// DefaultEligibilityContext creates a default eligibility context for the current system
func DefaultEligibilityContext() *EligibilityContext {
	return &EligibilityContext{
		Platforms: []string{runtime.GOOS},
		HasBin: func(bin string) bool {
			_, err := exec.LookPath(bin)
			return err == nil
		},
		HasEnv: func(env string) bool {
			return os.Getenv(env) != ""
		},
	}
}
