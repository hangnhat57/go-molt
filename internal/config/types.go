// Package config provides configuration types and loading for GoClaw
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Config represents the main GoClaw configuration
type Config struct {
	Gateway  GatewayConfig  `json:"gateway,omitempty"`
	Agents   AgentsConfig   `json:"agents,omitempty"`
	Models   []ModelConfig  `json:"models,omitempty"`
	Telegram TelegramConfig `json:"telegram,omitempty"`
	Discord  DiscordConfig  `json:"discord,omitempty"`
	Cron     CronConfig     `json:"cron,omitempty"`
	Memory   MemoryConfig   `json:"memory,omitempty"`
}

// GatewayConfig holds gateway server settings
type GatewayConfig struct {
	Port      int           `json:"port,omitempty"`
	Bind      string        `json:"bind,omitempty"` // loopback, lan, tailnet
	Auth      AuthConfig    `json:"auth,omitempty"`
	ControlUI ControlUIConf `json:"controlUi,omitempty"`
}

type AuthConfig struct {
	Token string `json:"token,omitempty"`
}

type ControlUIConf struct {
	Enabled bool `json:"enabled,omitempty"`
}

// AgentsConfig holds agent-level settings
type AgentsConfig struct {
	Default        string              `json:"default,omitempty"`
	Defaults       AgentDefaults       `json:"defaults,omitempty"`
	Configurations map[string]AgentDef `json:"configurations,omitempty"`
}

type AgentDefaults struct {
	Model           string        `json:"model,omitempty"`
	Fallback        string        `json:"fallback,omitempty"`
	Thinking        string        `json:"thinking,omitempty"`
	Tools           ToolsConfig   `json:"tools,omitempty"`
	MemorySearch    *MemorySearch `json:"memorySearch,omitempty"`
	// API Keys for providers
	AnthropicKey    string        `json:"anthropicKey,omitempty"`
	OpenAIKey       string        `json:"openaiKey,omitempty"`
	GitHubCopilotToken string     `json:"githubCopilotToken,omitempty"`
}

type AgentDef struct {
	Name         string `json:"name,omitempty"`
	Description  string `json:"description,omitempty"`
	Model        string `json:"model,omitempty"`
	WorkspaceDir string `json:"workspaceDir,omitempty"`
}

type ToolsConfig struct {
	Exec     ExecPolicy     `json:"exec,omitempty"`
	Browser  BrowserPolicy  `json:"browser,omitempty"`
	Elevated ElevatedPolicy `json:"elevated,omitempty"`
}

type ExecPolicy struct {
	Security  string   `json:"security,omitempty"` // deny, allowlist, full
	Allowlist []string `json:"allowlist,omitempty"`
}

type BrowserPolicy struct {
	Enabled bool `json:"enabled,omitempty"`
}

type ElevatedPolicy struct {
	Enabled bool `json:"enabled,omitempty"`
}

type MemorySearch struct {
	Enabled   bool     `json:"enabled,omitempty"`
	Sources   []string `json:"sources,omitempty"`
	MinScore  float64  `json:"minScore,omitempty"`
	MaxResult int      `json:"maxResults,omitempty"`
}

// ModelConfig defines an LLM model
type ModelConfig struct {
	ID       string `json:"id"`
	Provider string `json:"provider"` // anthropic, openai, google, etc.
	Model    string `json:"model"`
	APIKey   string `json:"apiKey,omitempty"`
	BaseURL  string `json:"baseUrl,omitempty"`
}

// TelegramConfig holds Telegram bot settings
type TelegramConfig struct {
	BotToken   string   `json:"botToken,omitempty"`
	Allowlist  []int64  `json:"allowlist,omitempty"`
	AdminUsers []int64  `json:"adminUsers,omitempty"`
	Enabled    bool     `json:"enabled,omitempty"`
}

// DiscordConfig holds Discord bot settings
type DiscordConfig struct {
	BotToken  string   `json:"botToken,omitempty"`
	Allowlist []string `json:"allowlist,omitempty"`
	Enabled   bool     `json:"enabled,omitempty"`
}

// CronConfig holds scheduled job settings
type CronConfig struct {
	Jobs []CronJob `json:"jobs,omitempty"`
}

type CronJob struct {
	ID            string       `json:"id"`
	Name          string       `json:"name,omitempty"`
	Enabled       bool         `json:"enabled"`
	Schedule      CronSchedule `json:"schedule"`
	SessionTarget string       `json:"sessionTarget"` // main, isolated
	Payload       CronPayload  `json:"payload"`
}

type CronSchedule struct {
	Kind    string `json:"kind"` // at, every, cron
	AtMs    int64  `json:"atMs,omitempty"`
	EveryMs int64  `json:"everyMs,omitempty"`
	Expr    string `json:"expr,omitempty"`
	TZ      string `json:"tz,omitempty"`
}

type CronPayload struct {
	Kind    string `json:"kind"` // systemEvent, agentTurn
	Text    string `json:"text,omitempty"`
	Message string `json:"message,omitempty"`
	Model   string `json:"model,omitempty"`
}

// MemoryConfig holds memory/persistence settings
type MemoryConfig struct {
	Provider string `json:"provider,omitempty"` // file, lancedb
	Path     string `json:"path,omitempty"`
}

// DefaultConfigPath returns the default config file path
func DefaultConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".goclaw", "config.json")
}

// Load reads configuration from a file
func Load(path string) (*Config, error) {
	if path == "" {
		path = DefaultConfigPath()
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Config{}, nil
		}
		return nil, err
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}

	// Apply defaults
	if cfg.Gateway.Port == 0 {
		cfg.Gateway.Port = 18789
	}
	if cfg.Gateway.Bind == "" {
		cfg.Gateway.Bind = "loopback"
	}

	return &cfg, nil
}

// Save writes configuration to a file
func (c *Config) Save(path string) error {
	if path == "" {
		path = DefaultConfigPath()
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(path, data, 0644)
}
