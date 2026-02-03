package tts

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hangnhat57/go-molt/internal/tools"
)

// RegisterTools registers TTS tools
func RegisterTools(registry *tools.Registry, service *Service) {
	registry.Register(NewTTSTool(service))
	registry.Register(NewTTSVoicesTool(service))
}

// NewTTSTool creates the TTS tool
func NewTTSTool(s *Service) *tools.Tool {
	return &tools.Tool{
		Name:        "tts",
		Description: "Convert text to speech. Returns path to audio file. Use for voice responses, storytelling, or audio content.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"text": map[string]interface{}{
					"type":        "string",
					"description": "Text to convert to speech",
				},
				"voice": map[string]interface{}{
					"type":        "string",
					"description": "Voice to use (e.g., 'alloy', 'nova' for OpenAI; voice ID for ElevenLabs)",
				},
				"speed": map[string]interface{}{
					"type":        "number",
					"description": "Speech speed (0.5-2.0, default 1.0)",
				},
			},
			"required": []string{"text"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			text, _ := args["text"].(string)
			if text == "" {
				return "", fmt.Errorf("text is required")
			}

			// Limit text length
			if len(text) > 4096 {
				text = text[:4096]
			}

			opts := &Options{}
			if voice, ok := args["voice"].(string); ok {
				opts.Voice = voice
			}
			if speed, ok := args["speed"].(float64); ok {
				opts.Speed = speed
			}

			path, err := s.Synthesize(ctx, text, opts)
			if err != nil {
				return "", err
			}

			// Return in MEDIA format for channel delivery
			return fmt.Sprintf("MEDIA: %s", path), nil
		},
	}
}

// NewTTSVoicesTool creates a tool to list available voices
func NewTTSVoicesTool(s *Service) *tools.Tool {
	return &tools.Tool{
		Name:        "tts_voices",
		Description: "List available TTS voices.",
		Parameters: map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			voices := s.ListVoices()

			var sb strings.Builder
			sb.WriteString("Available TTS voices:\n\n")

			for provider, voiceList := range voices {
				sb.WriteString(fmt.Sprintf("**%s:**\n", provider))
				for _, voice := range voiceList {
					sb.WriteString(fmt.Sprintf("  - %s\n", voice))
				}
				sb.WriteString("\n")
			}

			return sb.String(), nil
		},
	}
}

// NewTTSInfoTool creates a tool to get TTS service info
func NewTTSInfoTool(s *Service) *tools.Tool {
	return &tools.Tool{
		Name:        "tts_info",
		Description: "Get TTS service information and status.",
		Parameters: map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			info := map[string]interface{}{
				"default":   s.default_,
				"providers": []string{},
				"voices":    s.ListVoices(),
			}

			for name := range s.providers {
				info["providers"] = append(info["providers"].([]string), name)
			}

			data, _ := json.MarshalIndent(info, "", "  ")
			return string(data), nil
		},
	}
}
