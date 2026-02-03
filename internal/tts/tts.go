// Package tts provides text-to-speech functionality
package tts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Provider interface for TTS providers
type Provider interface {
	Synthesize(ctx context.Context, text string, opts *Options) ([]byte, error)
	Name() string
}

// Options configures TTS synthesis
type Options struct {
	Voice  string  // Voice ID or name
	Speed  float64 // Speech rate (0.5-2.0)
	Format string  // Output format: mp3, wav, opus
}

// OpenAIProvider uses OpenAI TTS API
type OpenAIProvider struct {
	apiKey  string
	baseURL string
}

// NewOpenAIProvider creates an OpenAI TTS provider
func NewOpenAIProvider(apiKey string) *OpenAIProvider {
	return &OpenAIProvider{
		apiKey:  apiKey,
		baseURL: "https://api.openai.com/v1",
	}
}

func (p *OpenAIProvider) Name() string {
	return "openai"
}

func (p *OpenAIProvider) Synthesize(ctx context.Context, text string, opts *Options) ([]byte, error) {
	if opts == nil {
		opts = &Options{}
	}

	voice := opts.Voice
	if voice == "" {
		voice = "alloy" // Default voice
	}

	speed := opts.Speed
	if speed == 0 {
		speed = 1.0
	}

	format := opts.Format
	if format == "" {
		format = "mp3"
	}

	reqBody := map[string]interface{}{
		"model":           "tts-1",
		"input":           text,
		"voice":           voice,
		"speed":           speed,
		"response_format": format,
	}

	body, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, "POST", p.baseURL+"/audio/speech", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("TTS request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("TTS API error: %s - %s", resp.Status, string(errBody))
	}

	return io.ReadAll(resp.Body)
}

// ElevenLabsProvider uses ElevenLabs TTS API
type ElevenLabsProvider struct {
	apiKey  string
	baseURL string
}

// NewElevenLabsProvider creates an ElevenLabs TTS provider
func NewElevenLabsProvider(apiKey string) *ElevenLabsProvider {
	return &ElevenLabsProvider{
		apiKey:  apiKey,
		baseURL: "https://api.elevenlabs.io/v1",
	}
}

func (p *ElevenLabsProvider) Name() string {
	return "elevenlabs"
}

func (p *ElevenLabsProvider) Synthesize(ctx context.Context, text string, opts *Options) ([]byte, error) {
	if opts == nil {
		opts = &Options{}
	}

	voiceID := opts.Voice
	if voiceID == "" {
		voiceID = "21m00Tcm4TlvDq8ikWAM" // Rachel (default)
	}

	reqBody := map[string]interface{}{
		"text":     text,
		"model_id": "eleven_monolingual_v1",
		"voice_settings": map[string]interface{}{
			"stability":        0.5,
			"similarity_boost": 0.75,
		},
	}

	body, _ := json.Marshal(reqBody)
	url := fmt.Sprintf("%s/text-to-speech/%s", p.baseURL, voiceID)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("xi-api-key", p.apiKey)
	req.Header.Set("Accept", "audio/mpeg")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("TTS request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("TTS API error: %s - %s", resp.Status, string(errBody))
	}

	return io.ReadAll(resp.Body)
}

// Service manages TTS providers and caching
type Service struct {
	providers map[string]Provider
	cacheDir  string
	default_  string
}

// NewService creates a new TTS service
func NewService(cacheDir string) *Service {
	os.MkdirAll(cacheDir, 0755)
	return &Service{
		providers: make(map[string]Provider),
		cacheDir:  cacheDir,
	}
}

// RegisterProvider registers a TTS provider
func (s *Service) RegisterProvider(provider Provider) {
	s.providers[provider.Name()] = provider
	if s.default_ == "" {
		s.default_ = provider.Name()
	}
}

// SetDefault sets the default provider
func (s *Service) SetDefault(name string) {
	s.default_ = name
}

// Synthesize converts text to speech
func (s *Service) Synthesize(ctx context.Context, text string, opts *Options) (string, error) {
	if opts == nil {
		opts = &Options{}
	}

	provider := s.providers[s.default_]
	if provider == nil {
		return "", fmt.Errorf("no TTS provider available")
	}

	// Generate audio
	audio, err := provider.Synthesize(ctx, text, opts)
	if err != nil {
		return "", err
	}

	// Save to cache
	format := opts.Format
	if format == "" {
		format = "mp3"
	}

	filename := fmt.Sprintf("tts-%d.%s", time.Now().UnixNano(), format)
	path := filepath.Join(s.cacheDir, filename)

	if err := os.WriteFile(path, audio, 0644); err != nil {
		return "", fmt.Errorf("failed to save audio: %w", err)
	}

	return path, nil
}

// ListVoices returns available voices (provider-specific)
func (s *Service) ListVoices() map[string][]string {
	return map[string][]string{
		"openai": {
			"alloy", "echo", "fable", "onyx", "nova", "shimmer",
		},
		"elevenlabs": {
			"Rachel", "Domi", "Bella", "Antoni", "Elli", "Josh",
			"Arnold", "Adam", "Sam",
		},
	}
}
