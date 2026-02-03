package cron

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/hangnhat57/go-molt/internal/tools"
)

// RegisterTools registers cron tools with the tool registry
func RegisterTools(registry *tools.Registry, scheduler *Scheduler) {
	registry.Register(NewCronListTool(scheduler))
	registry.Register(NewCronAddTool(scheduler))
	registry.Register(NewCronRemoveTool(scheduler))
	registry.Register(NewCronRunTool(scheduler))
	registry.Register(NewCronStatusTool(scheduler))
}

// NewCronListTool creates the cron list tool
func NewCronListTool(s *Scheduler) *tools.Tool {
	return &tools.Tool{
		Name:        "cron_list",
		Description: "List all scheduled cron jobs.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"includeDisabled": map[string]interface{}{
					"type":        "boolean",
					"description": "Include disabled jobs (default: true)",
				},
			},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			includeDisabled := true
			if v, ok := args["includeDisabled"].(bool); ok {
				includeDisabled = v
			}

			jobs := s.ListJobs()

			var filtered []*Job
			for _, job := range jobs {
				if includeDisabled || job.Enabled {
					filtered = append(filtered, job)
				}
			}

			if len(filtered) == 0 {
				return "No cron jobs found.", nil
			}

			data, _ := json.MarshalIndent(filtered, "", "  ")
			return string(data), nil
		},
	}
}

// NewCronAddTool creates the cron add tool
func NewCronAddTool(s *Scheduler) *tools.Tool {
	return &tools.Tool{
		Name:        "cron_add",
		Description: "Add a new scheduled job. Schedule kinds: 'at' (one-shot), 'every' (interval), 'cron' (expression).",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"name": map[string]interface{}{
					"type":        "string",
					"description": "Job name",
				},
				"scheduleKind": map[string]interface{}{
					"type":        "string",
					"description": "Schedule type: at, every, cron",
					"enum":        []string{"at", "every", "cron"},
				},
				"atMs": map[string]interface{}{
					"type":        "number",
					"description": "Unix timestamp in ms (for 'at' kind)",
				},
				"everyMs": map[string]interface{}{
					"type":        "number",
					"description": "Interval in ms (for 'every' kind)",
				},
				"expr": map[string]interface{}{
					"type":        "string",
					"description": "Cron expression (for 'cron' kind), e.g., '0 7 * * *'",
				},
				"tz": map[string]interface{}{
					"type":        "string",
					"description": "Timezone for cron (e.g., 'Asia/Bangkok')",
				},
				"payloadKind": map[string]interface{}{
					"type":        "string",
					"description": "Payload type: systemEvent, agentTurn",
					"enum":        []string{"systemEvent", "agentTurn"},
				},
				"text": map[string]interface{}{
					"type":        "string",
					"description": "Text for systemEvent or message for agentTurn",
				},
				"sessionTarget": map[string]interface{}{
					"type":        "string",
					"description": "Session target: main, isolated",
					"enum":        []string{"main", "isolated"},
				},
			},
			"required": []string{"name", "scheduleKind", "payloadKind", "text"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			name, _ := args["name"].(string)
			scheduleKind, _ := args["scheduleKind"].(string)
			payloadKind, _ := args["payloadKind"].(string)
			text, _ := args["text"].(string)
			sessionTarget, _ := args["sessionTarget"].(string)

			if name == "" || scheduleKind == "" || payloadKind == "" || text == "" {
				return "", fmt.Errorf("name, scheduleKind, payloadKind, and text are required")
			}

			if sessionTarget == "" {
				sessionTarget = "main"
			}

			schedule := Schedule{Kind: scheduleKind}

			switch scheduleKind {
			case "at":
				if atMs, ok := args["atMs"].(float64); ok {
					schedule.AtMs = int64(atMs)
				} else {
					return "", fmt.Errorf("atMs is required for 'at' schedule")
				}
			case "every":
				if everyMs, ok := args["everyMs"].(float64); ok {
					schedule.EveryMs = int64(everyMs)
				} else {
					return "", fmt.Errorf("everyMs is required for 'every' schedule")
				}
			case "cron":
				if expr, ok := args["expr"].(string); ok && expr != "" {
					schedule.Expr = expr
				} else {
					return "", fmt.Errorf("expr is required for 'cron' schedule")
				}
				if tz, ok := args["tz"].(string); ok {
					schedule.TZ = tz
				}
			default:
				return "", fmt.Errorf("invalid scheduleKind: %s", scheduleKind)
			}

			payload := Payload{Kind: payloadKind}
			if payloadKind == "systemEvent" {
				payload.Text = text
			} else {
				payload.Message = text
			}

			job := &Job{
				Name:          name,
				Enabled:       true,
				Schedule:      schedule,
				SessionTarget: sessionTarget,
				Payload:       payload,
			}

			if err := s.AddJob(job); err != nil {
				return "", err
			}

			return fmt.Sprintf("Job created with ID: %s\nName: %s\nSchedule: %s\nNext run: %s",
				job.ID,
				job.Name,
				scheduleKind,
				time.UnixMilli(job.State.NextRunAtMs).Format(time.RFC3339),
			), nil
		},
	}
}

// NewCronRemoveTool creates the cron remove tool
func NewCronRemoveTool(s *Scheduler) *tools.Tool {
	return &tools.Tool{
		Name:        "cron_remove",
		Description: "Remove a scheduled job.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"jobId": map[string]interface{}{
					"type":        "string",
					"description": "Job ID to remove",
				},
			},
			"required": []string{"jobId"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			jobID, _ := args["jobId"].(string)
			if jobID == "" {
				return "", fmt.Errorf("jobId is required")
			}

			if err := s.RemoveJob(jobID); err != nil {
				return "", err
			}

			return fmt.Sprintf("Job removed: %s", jobID), nil
		},
	}
}

// NewCronRunTool creates the cron run tool
func NewCronRunTool(s *Scheduler) *tools.Tool {
	return &tools.Tool{
		Name:        "cron_run",
		Description: "Trigger a job to run immediately.",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"jobId": map[string]interface{}{
					"type":        "string",
					"description": "Job ID to run",
				},
			},
			"required": []string{"jobId"},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			jobID, _ := args["jobId"].(string)
			if jobID == "" {
				return "", fmt.Errorf("jobId is required")
			}

			if err := s.RunNow(jobID); err != nil {
				return "", err
			}

			return fmt.Sprintf("Job triggered: %s", jobID), nil
		},
	}
}

// NewCronStatusTool creates the cron status tool
func NewCronStatusTool(s *Scheduler) *tools.Tool {
	return &tools.Tool{
		Name:        "cron_status",
		Description: "Get status of the cron scheduler.",
		Parameters: map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{},
		},
		Execute: func(ctx context.Context, args map[string]interface{}) (string, error) {
			jobs := s.ListJobs()

			enabledCount := 0
			for _, job := range jobs {
				if job.Enabled {
					enabledCount++
				}
			}

			status := map[string]interface{}{
				"totalJobs":   len(jobs),
				"enabledJobs": enabledCount,
				"status":      "running",
			}

			data, _ := json.MarshalIndent(status, "", "  ")
			return string(data), nil
		},
	}
}
