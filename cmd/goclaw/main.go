// GoClaw - Personal AI Gateway written in Go
// Inspired by OpenClaw (https://github.com/openclaw/openclaw)
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/hangnhat57/goclaw/internal/browser"
	"github.com/hangnhat57/goclaw/internal/canvas"
	"github.com/hangnhat57/goclaw/internal/channels"
	"github.com/hangnhat57/goclaw/internal/config"
	"github.com/hangnhat57/goclaw/internal/controlui"
	"github.com/hangnhat57/goclaw/internal/cron"
	"github.com/hangnhat57/goclaw/internal/gateway"
	"github.com/hangnhat57/goclaw/internal/memory"
	"github.com/hangnhat57/goclaw/internal/prompt"
	"github.com/hangnhat57/goclaw/internal/skills"
	"github.com/hangnhat57/goclaw/internal/tools"
	"github.com/hangnhat57/goclaw/internal/tts"
)

var version = "0.1.0"

func main() {
	rootCmd := &cobra.Command{
		Use:   "goclaw",
		Short: "GoClaw - Personal AI Gateway",
		Long: `GoClaw is a personal AI gateway that bridges messaging platforms 
(Telegram, Discord, WhatsApp) with AI agents (Claude, GPT, etc.)

Inspired by OpenClaw (https://github.com/openclaw/openclaw)`,
		Version: version,
	}

	// Gateway command
	gatewayCmd := &cobra.Command{
		Use:   "gateway",
		Short: "Start the gateway server",
		RunE:  runGateway,
	}
	gatewayCmd.Flags().IntP("port", "p", 18789, "Port to listen on")
	gatewayCmd.Flags().StringP("config", "c", "", "Path to config file")
	gatewayCmd.Flags().String("bind", "loopback", "Bind mode: loopback, lan")
	gatewayCmd.Flags().Bool("headless", true, "Run browser in headless mode")
	rootCmd.AddCommand(gatewayCmd)

	// Status command
	statusCmd := &cobra.Command{
		Use:   "status",
		Short: "Show gateway status",
		RunE:  runStatus,
	}
	rootCmd.AddCommand(statusCmd)

	// Config command
	configCmd := &cobra.Command{
		Use:   "config",
		Short: "Manage configuration",
	}

	configShowCmd := &cobra.Command{
		Use:   "show",
		Short: "Show current configuration",
		RunE:  runConfigShow,
	}
	configCmd.AddCommand(configShowCmd)

	configInitCmd := &cobra.Command{
		Use:   "init",
		Short: "Initialize a new configuration file",
		RunE:  runConfigInit,
	}
	configCmd.AddCommand(configInitCmd)

	rootCmd.AddCommand(configCmd)

	// Doctor command
	doctorCmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check system health and configuration",
		RunE:  runDoctor,
	}
	rootCmd.AddCommand(doctorCmd)

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func runGateway(cmd *cobra.Command, args []string) error {
	port, _ := cmd.Flags().GetInt("port")
	configPath, _ := cmd.Flags().GetString("config")
	bind, _ := cmd.Flags().GetString("bind")
	headless, _ := cmd.Flags().GetBool("headless")

	// Setup logging
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	// Load configuration
	cfg, err := config.Load(configPath)
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	// Apply command line overrides
	if port != 18789 {
		cfg.Gateway.Port = port
	}
	if bind != "" {
		cfg.Gateway.Bind = bind
	}

	// Create gateway server
	server := gateway.NewServer(cfg, logger)

	// Register channels
	if cfg.Telegram.Enabled && cfg.Telegram.BotToken != "" {
		telegramCh, err := channels.NewTelegramChannel(&cfg.Telegram)
		if err != nil {
			logger.Error("Failed to create Telegram channel", "error", err)
		} else {
			server.Channels().Register(telegramCh)
		}
	}

	// Initialize tool registry
	home, _ := os.UserHomeDir()
	workspaceDir := filepath.Join(home, ".goclaw", "workspace")
	os.MkdirAll(workspaceDir, 0755)

	toolRegistry := tools.NewRegistry()
	toolRegistry.RegisterDefaults(workspaceDir)

	// Initialize skills manager
	skillManager := skills.NewManager(logger)
	
	// Add skill directories (OpenClaw compatible)
	// 1. Bundled skills (from goclaw installation)
	// 2. Managed skills (~/.goclaw/skills)
	// 3. Workspace skills (workspace/skills)
	managedSkillsDir := filepath.Join(home, ".goclaw", "skills")
	workspaceSkillsDir := filepath.Join(workspaceDir, "skills")
	
	skillManager.AddSkillDir(managedSkillsDir)
	skillManager.AddSkillDir(workspaceSkillsDir)
	
	// Also load from OpenClaw skills directory if exists
	openclawSkillsDir := filepath.Join(home, ".openclaw", "workspace", "skills")
	if _, err := os.Stat(openclawSkillsDir); err == nil {
		skillManager.AddSkillDir(openclawSkillsDir)
	}
	
	if err := skillManager.LoadAll(); err != nil {
		logger.Warn("Failed to load skills", "error", err)
	}
	skills.RegisterTools(toolRegistry, skillManager)

	// Initialize memory system
	var embedder memory.Embedder
	if cfg.Agents.Defaults.OpenAIKey != "" {
		embedder = memory.NewOpenAIEmbedder(cfg.Agents.Defaults.OpenAIKey)
	} else {
		embedder = memory.NewSimpleEmbedder() // Fallback to local embeddings
	}
	
	memorySystem := memory.NewMemory(workspaceDir, embedder, logger)
	// Index will be done after ctx is created
	memory.RegisterTools(toolRegistry, memorySystem)

	// Build dynamic system prompt
	promptBuilder := prompt.NewBuilder(workspaceDir, skillManager, &prompt.PromptConfig{
		AgentName:      cfg.Agents.Default,
		Model:          cfg.Agents.Defaults.Model,
		Channel:        "telegram", // TODO: detect from active channel
		Timezone:       "Asia/Bangkok",
		EnableMemory:   true,
		EnableSkills:   true,
		WorkspaceFiles: prompt.DefaultWorkspaceFiles(),
	})
	
	systemPrompt := promptBuilder.Build()
	logger.Debug("Generated system prompt", "length", len(systemPrompt))

	// Initialize browser controller
	browserCtrl, err := browser.NewController(browser.Options{
		Headless: headless,
	})
	if err != nil {
		logger.Warn("Failed to create browser controller", "error", err)
	} else {
		browser.RegisterTools(toolRegistry, browserCtrl)
	}

	// Initialize cron scheduler
	cronStorePath := filepath.Join(home, ".goclaw", "cron-jobs.json")
	scheduler := cron.NewScheduler(cronStorePath, func(ctx context.Context, job *cron.Job) error {
		logger.Info("Cron job executing", "id", job.ID, "name", job.Name, "payload", job.Payload.Kind)
		// TODO: Connect to agent runner
		return nil
	})
	cron.RegisterTools(toolRegistry, scheduler)

	// Initialize TTS service
	ttsCacheDir := filepath.Join(home, ".goclaw", "tts-cache")
	ttsService := tts.NewService(ttsCacheDir)
	if cfg.Agents.Defaults.OpenAIKey != "" {
		ttsService.RegisterProvider(tts.NewOpenAIProvider(cfg.Agents.Defaults.OpenAIKey))
	}
	tts.RegisterTools(toolRegistry, ttsService)

	// Initialize Canvas (will start later with ctx)
	canvasSystem := canvas.NewCanvas(workspaceDir, 18790, logger)
	canvas.RegisterTools(toolRegistry, canvasSystem)

	// Initialize Control UI (will start later with ctx)
	var controlUI *controlui.Server
	if cfg.Gateway.ControlUI.Enabled {
		controlUI = controlui.NewServer(18791, logger)
		controlUI.SetCallbacks(
			// onMessage
			func(sessionKey, message string) error {
				logger.Info("Control UI message", "session", sessionKey, "message", message)
				return nil
			},
			// getStatus
			func() *controlui.Status {
				return &controlui.Status{
					Version:  version,
					Sessions: len(server.Sessions().List()),
					Tools:    len(toolRegistry.List()),
					Skills:   len(skillManager.List()),
					CronJobs: len(scheduler.ListJobs()),
				}
			},
			// getSessions
			func() []*controlui.SessionInfo {
				var sessions []*controlui.SessionInfo
				for _, s := range server.Sessions().List() {
					sessions = append(sessions, &controlui.SessionInfo{
						Key:      s.Key,
						Channel:  s.Channel,
						Messages: len(s.Messages),
					})
				}
				return sessions
			},
		)
	}

	// Handle shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-sigCh
		logger.Info("Shutting down...")
		cancel()

		// Stop components
		if browserCtrl != nil {
			browserCtrl.Stop()
		}
		if canvasSystem != nil {
			canvasSystem.Stop()
		}
		if controlUI != nil {
			controlUI.Stop()
		}
		scheduler.Stop()
		server.Stop(context.Background())
	}()

	// Start components
	if browserCtrl != nil {
		if err := browserCtrl.Start(ctx); err != nil {
			logger.Warn("Failed to start browser", "error", err)
		}
	}

	if err := scheduler.Start(ctx); err != nil {
		logger.Warn("Failed to start scheduler", "error", err)
	}

	// Index memory after ctx is available
	if err := memorySystem.IndexWorkspace(ctx); err != nil {
		logger.Warn("Failed to index memory", "error", err)
	}

	// Start Canvas
	if err := canvasSystem.Start(ctx); err != nil {
		logger.Warn("Failed to start canvas", "error", err)
	}

	// Start Control UI
	if controlUI != nil {
		if err := controlUI.Start(ctx); err != nil {
			logger.Warn("Failed to start control UI", "error", err)
		}
	}

	// Start server
	logger.Info("Starting GoClaw gateway",
		"version", version,
		"port", cfg.Gateway.Port,
		"tools", len(toolRegistry.List()),
		"controlUI", cfg.Gateway.ControlUI.Enabled,
	)

	if err := server.Start(); err != nil {
		if ctx.Err() != nil {
			return nil // Normal shutdown
		}
		return fmt.Errorf("gateway error: %w", err)
	}

	return nil
}

func runStatus(cmd *cobra.Command, args []string) error {
	// TODO: Connect to gateway and fetch status
	fmt.Println("Gateway status: checking...")
	fmt.Printf("  Endpoint: ws://127.0.0.1:18789\n")
	fmt.Printf("  Version: %s\n", version)
	return nil
}

func runConfigShow(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load("")
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	fmt.Printf("Configuration file: %s\n\n", config.DefaultConfigPath())
	fmt.Printf("Gateway:\n")
	fmt.Printf("  Port: %d\n", cfg.Gateway.Port)
	fmt.Printf("  Bind: %s\n", cfg.Gateway.Bind)
	fmt.Printf("\n")

	if cfg.Telegram.Enabled {
		fmt.Printf("Telegram: enabled\n")
	} else {
		fmt.Printf("Telegram: disabled\n")
	}

	if cfg.Discord.Enabled {
		fmt.Printf("Discord: enabled\n")
	} else {
		fmt.Printf("Discord: disabled\n")
	}

	return nil
}

func runConfigInit(cmd *cobra.Command, args []string) error {
	path := config.DefaultConfigPath()

	// Check if config already exists
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("config file already exists at %s", path)
	}

	cfg := &config.Config{
		Gateway: config.GatewayConfig{
			Port: 18789,
			Bind: "loopback",
			ControlUI: config.ControlUIConf{
				Enabled: true,
			},
		},
		Agents: config.AgentsConfig{
			Default: "main",
			Defaults: config.AgentDefaults{
				Model: "anthropic/claude-sonnet-4-20250514",
			},
		},
	}

	if err := cfg.Save(path); err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}

	fmt.Printf("Created config file at %s\n", path)
	return nil
}

func runDoctor(cmd *cobra.Command, args []string) error {
	fmt.Println("🔍 Running GoClaw doctor...")
	fmt.Println()

	// Check config
	configPath := config.DefaultConfigPath()
	fmt.Printf("Config file: %s\n", configPath)
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		fmt.Println("  ❌ Config file not found. Run 'goclaw config init' to create one.")
	} else {
		cfg, err := config.Load("")
		if err != nil {
			fmt.Printf("  ❌ Failed to load config: %v\n", err)
		} else {
			fmt.Println("  ✅ Config file is valid")

			// Check channels
			if cfg.Telegram.Enabled {
				if cfg.Telegram.BotToken == "" {
					fmt.Println("  ⚠️  Telegram enabled but botToken is missing")
				} else {
					fmt.Println("  ✅ Telegram configured")
				}
			}

			if cfg.Discord.Enabled {
				if cfg.Discord.BotToken == "" {
					fmt.Println("  ⚠️  Discord enabled but botToken is missing")
				} else {
					fmt.Println("  ✅ Discord configured")
				}
			}
		}
	}

	fmt.Println()
	fmt.Println("✅ Doctor check complete")
	return nil
}
