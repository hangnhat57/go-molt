package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// OpenAIEmbedder uses OpenAI API for embeddings
type OpenAIEmbedder struct {
	apiKey string
	model  string
}

// NewOpenAIEmbedder creates an OpenAI embedder
func NewOpenAIEmbedder(apiKey string) *OpenAIEmbedder {
	return &OpenAIEmbedder{
		apiKey: apiKey,
		model:  "text-embedding-3-small",
	}
}

func (e *OpenAIEmbedder) Embed(ctx context.Context, text string) ([]float64, error) {
	reqBody := map[string]interface{}{
		"model": e.model,
		"input": text,
	}

	body, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.openai.com/v1/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e.apiKey)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("OpenAI API error: %s - %s", resp.Status, string(body))
	}

	var result struct {
		Data []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	if len(result.Data) == 0 {
		return nil, fmt.Errorf("no embedding returned")
	}

	return result.Data[0].Embedding, nil
}

// SimpleEmbedder provides basic TF-IDF-like embeddings without external API
type SimpleEmbedder struct {
	vocab map[string]int
	idf   map[string]float64
}

// NewSimpleEmbedder creates a simple local embedder
func NewSimpleEmbedder() *SimpleEmbedder {
	return &SimpleEmbedder{
		vocab: make(map[string]int),
		idf:   make(map[string]float64),
	}
}

func (e *SimpleEmbedder) Embed(ctx context.Context, text string) ([]float64, error) {
	// Simple bag-of-words hashing
	// This is a fallback when no API is available
	words := tokenize(text)
	
	// Use a fixed-size hash vector
	vectorSize := 256
	vector := make([]float64, vectorSize)
	
	for _, word := range words {
		// Simple hash to bucket
		hash := simpleHash(word) % vectorSize
		vector[hash] += 1.0
	}
	
	// Normalize
	var norm float64
	for _, v := range vector {
		norm += v * v
	}
	if norm > 0 {
		norm = 1.0 / sqrt(norm)
		for i := range vector {
			vector[i] *= norm
		}
	}
	
	return vector, nil
}

func tokenize(text string) []string {
	var words []string
	var current []byte
	
	for i := 0; i < len(text); i++ {
		c := text[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			if c >= 'A' && c <= 'Z' {
				c += 32 // lowercase
			}
			current = append(current, c)
		} else if len(current) > 0 {
			words = append(words, string(current))
			current = current[:0]
		}
	}
	if len(current) > 0 {
		words = append(words, string(current))
	}
	
	return words
}

func simpleHash(s string) int {
	h := 0
	for i := 0; i < len(s); i++ {
		h = h*31 + int(s[i])
	}
	if h < 0 {
		h = -h
	}
	return h
}

func sqrt(x float64) float64 {
	if x <= 0 {
		return 0
	}
	z := x
	for i := 0; i < 10; i++ {
		z = (z + x/z) / 2
	}
	return z
}
