// Package memory provides file-based and vector memory system
package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Memory represents the memory system
type Memory struct {
	workspaceDir string
	memoryDir    string
	embedder     Embedder
	index        *VectorIndex
	logger       *slog.Logger
	mu           sync.RWMutex
}

// Embedder interface for generating embeddings
type Embedder interface {
	Embed(ctx context.Context, text string) ([]float64, error)
}

// MemoryEntry represents a searchable memory entry
type MemoryEntry struct {
	Path      string    `json:"path"`
	LineStart int       `json:"lineStart"`
	LineEnd   int       `json:"lineEnd"`
	Content   string    `json:"content"`
	Embedding []float64 `json:"-"`
	Score     float64   `json:"score,omitempty"`
}

// VectorIndex stores embeddings for fast similarity search
type VectorIndex struct {
	entries  []MemoryEntry
	mu       sync.RWMutex
}

// NewMemory creates a new memory system
func NewMemory(workspaceDir string, embedder Embedder, logger *slog.Logger) *Memory {
	if logger == nil {
		logger = slog.Default()
	}
	
	memoryDir := filepath.Join(workspaceDir, "memory")
	os.MkdirAll(memoryDir, 0755)
	
	return &Memory{
		workspaceDir: workspaceDir,
		memoryDir:    memoryDir,
		embedder:     embedder,
		index:        &VectorIndex{entries: []MemoryEntry{}},
		logger:       logger.With("component", "memory"),
	}
}

// Search searches memory using semantic similarity
func (m *Memory) Search(ctx context.Context, query string, maxResults int) ([]MemoryEntry, error) {
	if m.embedder == nil {
		// Fallback to keyword search if no embedder
		return m.keywordSearch(query, maxResults)
	}
	
	queryEmbed, err := m.embedder.Embed(ctx, query)
	if err != nil {
		m.logger.Warn("Embedding failed, falling back to keyword search", "error", err)
		return m.keywordSearch(query, maxResults)
	}
	
	m.index.mu.RLock()
	defer m.index.mu.RUnlock()
	
	type scored struct {
		entry MemoryEntry
		score float64
	}
	
	var results []scored
	for _, entry := range m.index.entries {
		if len(entry.Embedding) == 0 {
			continue
		}
		score := cosineSimilarity(queryEmbed, entry.Embedding)
		results = append(results, scored{entry: entry, score: score})
	}
	
	// Sort by score descending
	sort.Slice(results, func(i, j int) bool {
		return results[i].score > results[j].score
	})
	
	// Return top results
	if maxResults <= 0 {
		maxResults = 10
	}
	if len(results) > maxResults {
		results = results[:maxResults]
	}
	
	var entries []MemoryEntry
	for _, r := range results {
		entry := r.entry
		entry.Score = r.score
		entries = append(entries, entry)
	}
	
	return entries, nil
}

// keywordSearch performs simple keyword-based search
func (m *Memory) keywordSearch(query string, maxResults int) ([]MemoryEntry, error) {
	query = strings.ToLower(query)
	keywords := strings.Fields(query)
	
	m.index.mu.RLock()
	defer m.index.mu.RUnlock()
	
	type scored struct {
		entry MemoryEntry
		score float64
	}
	
	var results []scored
	for _, entry := range m.index.entries {
		content := strings.ToLower(entry.Content)
		score := 0.0
		for _, kw := range keywords {
			if strings.Contains(content, kw) {
				score += 1.0
			}
		}
		if score > 0 {
			results = append(results, scored{entry: entry, score: score / float64(len(keywords))})
		}
	}
	
	sort.Slice(results, func(i, j int) bool {
		return results[i].score > results[j].score
	})
	
	if maxResults <= 0 {
		maxResults = 10
	}
	if len(results) > maxResults {
		results = results[:maxResults]
	}
	
	var entries []MemoryEntry
	for _, r := range results {
		entry := r.entry
		entry.Score = r.score
		entries = append(entries, entry)
	}
	
	return entries, nil
}

// Get retrieves content from a memory file
func (m *Memory) Get(path string, from, lines int) (string, error) {
	// Resolve path relative to workspace
	fullPath := path
	if !filepath.IsAbs(path) {
		fullPath = filepath.Join(m.workspaceDir, path)
	}
	
	// Security: ensure path is within workspace
	absPath, err := filepath.Abs(fullPath)
	if err != nil {
		return "", err
	}
	absWorkspace, _ := filepath.Abs(m.workspaceDir)
	if !strings.HasPrefix(absPath, absWorkspace) {
		return "", fmt.Errorf("path outside workspace")
	}
	
	content, err := os.ReadFile(fullPath)
	if err != nil {
		return "", err
	}
	
	allLines := strings.Split(string(content), "\n")
	
	// Apply from/lines if specified
	if from > 0 {
		from-- // Convert to 0-indexed
		if from >= len(allLines) {
			return "", nil
		}
		allLines = allLines[from:]
	}
	
	if lines > 0 && lines < len(allLines) {
		allLines = allLines[:lines]
	}
	
	return strings.Join(allLines, "\n"), nil
}

// IndexWorkspace indexes all memory files
func (m *Memory) IndexWorkspace(ctx context.Context) error {
	m.logger.Info("Indexing workspace memory files")
	
	var entries []MemoryEntry
	
	// Index MEMORY.md
	memoryFile := filepath.Join(m.workspaceDir, "MEMORY.md")
	if fileEntries, err := m.indexFile(ctx, memoryFile); err == nil {
		entries = append(entries, fileEntries...)
	}
	
	// Index memory/*.md
	memoryGlob := filepath.Join(m.memoryDir, "*.md")
	files, _ := filepath.Glob(memoryGlob)
	for _, file := range files {
		if fileEntries, err := m.indexFile(ctx, file); err == nil {
			entries = append(entries, fileEntries...)
		}
	}
	
	m.index.mu.Lock()
	m.index.entries = entries
	m.index.mu.Unlock()
	
	m.logger.Info("Indexed memory files", "entries", len(entries))
	return nil
}

func (m *Memory) indexFile(ctx context.Context, path string) ([]MemoryEntry, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	
	// Split into chunks (by section or fixed size)
	chunks := m.chunkContent(string(content), path)
	
	var entries []MemoryEntry
	for _, chunk := range chunks {
		entry := MemoryEntry{
			Path:      path,
			LineStart: chunk.lineStart,
			LineEnd:   chunk.lineEnd,
			Content:   chunk.content,
		}
		
		// Generate embedding if embedder available
		if m.embedder != nil {
			if embed, err := m.embedder.Embed(ctx, chunk.content); err == nil {
				entry.Embedding = embed
			}
		}
		
		entries = append(entries, entry)
	}
	
	return entries, nil
}

type chunk struct {
	content   string
	lineStart int
	lineEnd   int
}

func (m *Memory) chunkContent(content, path string) []chunk {
	lines := strings.Split(content, "\n")
	var chunks []chunk
	
	// Split by headers or fixed chunks
	var currentChunk strings.Builder
	chunkStart := 1
	
	headerRe := regexp.MustCompile(`^#{1,3}\s+`)
	
	for i, line := range lines {
		lineNum := i + 1
		
		// Start new chunk on headers
		if headerRe.MatchString(line) && currentChunk.Len() > 0 {
			chunks = append(chunks, chunk{
				content:   strings.TrimSpace(currentChunk.String()),
				lineStart: chunkStart,
				lineEnd:   lineNum - 1,
			})
			currentChunk.Reset()
			chunkStart = lineNum
		}
		
		currentChunk.WriteString(line)
		currentChunk.WriteString("\n")
		
		// Also split on size (max ~500 chars per chunk)
		if currentChunk.Len() > 500 && !headerRe.MatchString(line) {
			chunks = append(chunks, chunk{
				content:   strings.TrimSpace(currentChunk.String()),
				lineStart: chunkStart,
				lineEnd:   lineNum,
			})
			currentChunk.Reset()
			chunkStart = lineNum + 1
		}
	}
	
	// Add remaining content
	if currentChunk.Len() > 0 {
		chunks = append(chunks, chunk{
			content:   strings.TrimSpace(currentChunk.String()),
			lineStart: chunkStart,
			lineEnd:   len(lines),
		})
	}
	
	return chunks
}

// Write writes to a memory file
func (m *Memory) Write(path, content string) error {
	fullPath := path
	if !filepath.IsAbs(path) {
		fullPath = filepath.Join(m.workspaceDir, path)
	}
	
	// Ensure directory exists
	dir := filepath.Dir(fullPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	
	return os.WriteFile(fullPath, []byte(content), 0644)
}

// AppendDaily appends to today's memory file
func (m *Memory) AppendDaily(content string) error {
	today := time.Now().Format("2006-01-02")
	path := filepath.Join(m.memoryDir, today+".md")
	
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	
	_, err = f.WriteString(content + "\n")
	return err
}

// GetDailyPath returns path to today's memory file
func (m *Memory) GetDailyPath() string {
	today := time.Now().Format("2006-01-02")
	return filepath.Join(m.memoryDir, today+".md")
}

// cosineSimilarity computes cosine similarity between two vectors
func cosineSimilarity(a, b []float64) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	
	var dotProduct, normA, normB float64
	for i := range a {
		dotProduct += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	
	if normA == 0 || normB == 0 {
		return 0
	}
	
	return dotProduct / (math.Sqrt(normA) * math.Sqrt(normB))
}

// SaveIndex persists the index to disk
func (m *Memory) SaveIndex(path string) error {
	m.index.mu.RLock()
	defer m.index.mu.RUnlock()
	
	data, err := json.MarshalIndent(m.index.entries, "", "  ")
	if err != nil {
		return err
	}
	
	return os.WriteFile(path, data, 0644)
}

// LoadIndex loads index from disk
func (m *Memory) LoadIndex(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	
	var entries []MemoryEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return err
	}
	
	m.index.mu.Lock()
	m.index.entries = entries
	m.index.mu.Unlock()
	
	return nil
}
