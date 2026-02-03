// Package cron provides scheduled task execution
package cron

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
)

// Schedule represents when a job should run
type Schedule struct {
	Kind    string `json:"kind"`              // at, every, cron
	AtMs    int64  `json:"atMs,omitempty"`    // Unix timestamp for one-shot
	EveryMs int64  `json:"everyMs,omitempty"` // Interval in ms
	Expr    string `json:"expr,omitempty"`    // Cron expression
	TZ      string `json:"tz,omitempty"`      // Timezone (for cron)
}

// Payload represents what a job does
type Payload struct {
	Kind           string `json:"kind"`                     // systemEvent, agentTurn
	Text           string `json:"text,omitempty"`           // For systemEvent
	Message        string `json:"message,omitempty"`        // For agentTurn
	Model          string `json:"model,omitempty"`          // Model override
	TimeoutSeconds int    `json:"timeoutSeconds,omitempty"` // Execution timeout
	Deliver        bool   `json:"deliver,omitempty"`        // Deliver result to channel
	Channel        string `json:"channel,omitempty"`        // Target channel
	To             string `json:"to,omitempty"`             // Target chat ID
}

// Job represents a scheduled job
type Job struct {
	ID            string    `json:"id"`
	Name          string    `json:"name,omitempty"`
	Description   string    `json:"description,omitempty"`
	Enabled       bool      `json:"enabled"`
	DeleteAfterRun bool     `json:"deleteAfterRun,omitempty"`
	CreatedAtMs   int64     `json:"createdAtMs"`
	UpdatedAtMs   int64     `json:"updatedAtMs"`
	Schedule      Schedule  `json:"schedule"`
	SessionTarget string    `json:"sessionTarget"` // main, isolated
	Payload       Payload   `json:"payload"`
	State         JobState  `json:"state"`
}

// JobState tracks job execution state
type JobState struct {
	NextRunAtMs    int64  `json:"nextRunAtMs,omitempty"`
	RunningAtMs    int64  `json:"runningAtMs,omitempty"`
	LastRunAtMs    int64  `json:"lastRunAtMs,omitempty"`
	LastStatus     string `json:"lastStatus,omitempty"` // ok, error, skipped
	LastError      string `json:"lastError,omitempty"`
	LastDurationMs int64  `json:"lastDurationMs,omitempty"`
}

// JobHandler is called when a job executes
type JobHandler func(ctx context.Context, job *Job) error

// Scheduler manages cron jobs
type Scheduler struct {
	jobs       map[string]*Job
	timers     map[string]*time.Timer
	cronRunner *cron.Cron
	cronIDs    map[string]cron.EntryID
	handler    JobHandler
	storePath  string
	mu         sync.RWMutex
	logger     *slog.Logger
	ctx        context.Context
	cancel     context.CancelFunc
}

// NewScheduler creates a new scheduler
func NewScheduler(storePath string, handler JobHandler) *Scheduler {
	return &Scheduler{
		jobs:      make(map[string]*Job),
		timers:    make(map[string]*time.Timer),
		cronIDs:   make(map[string]cron.EntryID),
		handler:   handler,
		storePath: storePath,
		logger:    slog.Default().With("component", "cron"),
	}
}

// Start starts the scheduler
func (s *Scheduler) Start(ctx context.Context) error {
	s.ctx, s.cancel = context.WithCancel(ctx)

	// Initialize cron runner with seconds support
	s.cronRunner = cron.New(cron.WithSeconds())

	// Load persisted jobs
	if err := s.load(); err != nil {
		s.logger.Warn("Failed to load jobs", "error", err)
	}

	// Schedule all enabled jobs
	s.mu.RLock()
	for _, job := range s.jobs {
		if job.Enabled {
			s.scheduleJobLocked(job)
		}
	}
	s.mu.RUnlock()

	s.cronRunner.Start()
	s.logger.Info("Scheduler started", "jobs", len(s.jobs))

	return nil
}

// Stop stops the scheduler
func (s *Scheduler) Stop() error {
	if s.cancel != nil {
		s.cancel()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Stop all timers
	for id, timer := range s.timers {
		timer.Stop()
		delete(s.timers, id)
	}

	// Stop cron runner
	if s.cronRunner != nil {
		ctx := s.cronRunner.Stop()
		<-ctx.Done()
	}

	// Save state
	if err := s.saveLocked(); err != nil {
		s.logger.Error("Failed to save jobs", "error", err)
	}

	s.logger.Info("Scheduler stopped")
	return nil
}

// AddJob adds a new job
func (s *Scheduler) AddJob(job *Job) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if job.ID == "" {
		job.ID = fmt.Sprintf("job-%d", time.Now().UnixNano())
	}

	now := time.Now().UnixMilli()
	job.CreatedAtMs = now
	job.UpdatedAtMs = now

	s.jobs[job.ID] = job

	if job.Enabled {
		s.scheduleJobLocked(job)
	}

	if err := s.saveLocked(); err != nil {
		s.logger.Error("Failed to save jobs", "error", err)
	}

	s.logger.Info("Job added", "id", job.ID, "name", job.Name)
	return nil
}

// UpdateJob updates an existing job
func (s *Scheduler) UpdateJob(id string, updates *Job) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	job, exists := s.jobs[id]
	if !exists {
		return fmt.Errorf("job not found: %s", id)
	}

	// Unschedule existing
	s.unscheduleJobLocked(id)

	// Apply updates
	if updates.Name != "" {
		job.Name = updates.Name
	}
	if updates.Description != "" {
		job.Description = updates.Description
	}
	job.Enabled = updates.Enabled
	job.Schedule = updates.Schedule
	job.Payload = updates.Payload
	job.SessionTarget = updates.SessionTarget
	job.UpdatedAtMs = time.Now().UnixMilli()

	// Reschedule if enabled
	if job.Enabled {
		s.scheduleJobLocked(job)
	}

	if err := s.saveLocked(); err != nil {
		s.logger.Error("Failed to save jobs", "error", err)
	}

	s.logger.Info("Job updated", "id", id)
	return nil
}

// RemoveJob removes a job
func (s *Scheduler) RemoveJob(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.jobs[id]; !exists {
		return fmt.Errorf("job not found: %s", id)
	}

	s.unscheduleJobLocked(id)
	delete(s.jobs, id)

	if err := s.saveLocked(); err != nil {
		s.logger.Error("Failed to save jobs", "error", err)
	}

	s.logger.Info("Job removed", "id", id)
	return nil
}

// GetJob returns a job by ID
func (s *Scheduler) GetJob(id string) (*Job, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	job, exists := s.jobs[id]
	if !exists {
		return nil, false
	}
	// Return a copy
	jobCopy := *job
	return &jobCopy, true
}

// ListJobs returns all jobs
func (s *Scheduler) ListJobs() []*Job {
	s.mu.RLock()
	defer s.mu.RUnlock()

	jobs := make([]*Job, 0, len(s.jobs))
	for _, job := range s.jobs {
		jobCopy := *job
		jobs = append(jobs, &jobCopy)
	}
	return jobs
}

// RunNow triggers a job immediately
func (s *Scheduler) RunNow(id string) error {
	s.mu.RLock()
	job, exists := s.jobs[id]
	s.mu.RUnlock()

	if !exists {
		return fmt.Errorf("job not found: %s", id)
	}

	go s.executeJob(job)
	return nil
}

func (s *Scheduler) scheduleJobLocked(job *Job) {
	switch job.Schedule.Kind {
	case "at":
		// One-shot at specific time
		runAt := time.UnixMilli(job.Schedule.AtMs)
		delay := time.Until(runAt)
		if delay < 0 {
			s.logger.Warn("Job scheduled in the past", "id", job.ID, "scheduledAt", runAt)
			return
		}

		timer := time.AfterFunc(delay, func() {
			s.executeJob(job)
			if job.DeleteAfterRun {
				s.RemoveJob(job.ID)
			}
		})
		s.timers[job.ID] = timer
		job.State.NextRunAtMs = job.Schedule.AtMs

	case "every":
		// Recurring interval
		interval := time.Duration(job.Schedule.EveryMs) * time.Millisecond
		if interval < time.Second {
			interval = time.Second
		}

		// Calculate next run
		job.State.NextRunAtMs = time.Now().Add(interval).UnixMilli()

		go func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()

			for {
				select {
				case <-s.ctx.Done():
					return
				case <-ticker.C:
					s.mu.RLock()
					currentJob, exists := s.jobs[job.ID]
					s.mu.RUnlock()

					if !exists || !currentJob.Enabled {
						return
					}

					s.executeJob(currentJob)

					s.mu.Lock()
					if j, ok := s.jobs[job.ID]; ok {
						j.State.NextRunAtMs = time.Now().Add(interval).UnixMilli()
					}
					s.mu.Unlock()
				}
			}
		}()

	case "cron":
		// Cron expression
		var loc *time.Location
		if job.Schedule.TZ != "" {
			var err error
			loc, err = time.LoadLocation(job.Schedule.TZ)
			if err != nil {
				s.logger.Error("Invalid timezone", "tz", job.Schedule.TZ, "error", err)
				loc = time.Local
			}
		} else {
			loc = time.Local
		}

		// Parse and validate expression
		parser := cron.NewParser(cron.SecondOptional | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
		schedule, err := parser.Parse(job.Schedule.Expr)
		if err != nil {
			s.logger.Error("Invalid cron expression", "expr", job.Schedule.Expr, "error", err)
			return
		}

		// Add to cron runner
		entryID, err := s.cronRunner.AddFunc(job.Schedule.Expr, func() {
			s.mu.RLock()
			currentJob, exists := s.jobs[job.ID]
			s.mu.RUnlock()

			if !exists || !currentJob.Enabled {
				return
			}

			s.executeJob(currentJob)
		})

		if err != nil {
			s.logger.Error("Failed to schedule cron job", "id", job.ID, "error", err)
			return
		}

		s.cronIDs[job.ID] = entryID
		job.State.NextRunAtMs = schedule.Next(time.Now().In(loc)).UnixMilli()
	}

	s.logger.Debug("Job scheduled", "id", job.ID, "kind", job.Schedule.Kind, "nextRun", job.State.NextRunAtMs)
}

func (s *Scheduler) unscheduleJobLocked(id string) {
	// Stop timer if exists
	if timer, exists := s.timers[id]; exists {
		timer.Stop()
		delete(s.timers, id)
	}

	// Remove from cron runner if exists
	if entryID, exists := s.cronIDs[id]; exists {
		s.cronRunner.Remove(entryID)
		delete(s.cronIDs, id)
	}
}

func (s *Scheduler) executeJob(job *Job) {
	s.logger.Info("Executing job", "id", job.ID, "name", job.Name)

	start := time.Now()

	s.mu.Lock()
	if j, exists := s.jobs[job.ID]; exists {
		j.State.RunningAtMs = start.UnixMilli()
	}
	s.mu.Unlock()

	// Create context with timeout
	timeout := 5 * time.Minute
	if job.Payload.TimeoutSeconds > 0 {
		timeout = time.Duration(job.Payload.TimeoutSeconds) * time.Second
	}

	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	defer cancel()

	// Execute handler
	var execErr error
	if s.handler != nil {
		execErr = s.handler(ctx, job)
	}

	duration := time.Since(start)

	// Update state
	s.mu.Lock()
	if j, exists := s.jobs[job.ID]; exists {
		j.State.RunningAtMs = 0
		j.State.LastRunAtMs = start.UnixMilli()
		j.State.LastDurationMs = duration.Milliseconds()

		if execErr != nil {
			j.State.LastStatus = "error"
			j.State.LastError = execErr.Error()
			s.logger.Error("Job execution failed", "id", job.ID, "error", execErr, "duration", duration)
		} else {
			j.State.LastStatus = "ok"
			j.State.LastError = ""
			s.logger.Info("Job executed successfully", "id", job.ID, "duration", duration)
		}
	}
	s.saveLocked()
	s.mu.Unlock()
}

func (s *Scheduler) load() error {
	if s.storePath == "" {
		return nil
	}

	data, err := os.ReadFile(s.storePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	var jobs []*Job
	if err := json.Unmarshal(data, &jobs); err != nil {
		return err
	}

	for _, job := range jobs {
		s.jobs[job.ID] = job
	}

	return nil
}

func (s *Scheduler) saveLocked() error {
	if s.storePath == "" {
		return nil
	}

	jobs := make([]*Job, 0, len(s.jobs))
	for _, job := range s.jobs {
		jobs = append(jobs, job)
	}

	data, err := json.MarshalIndent(jobs, "", "  ")
	if err != nil {
		return err
	}

	dir := filepath.Dir(s.storePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	return os.WriteFile(s.storePath, data, 0644)
}
