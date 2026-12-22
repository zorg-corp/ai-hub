package model

import "time"

const (
	PlanEventStatementSubmitted = "statement.submitted"
	PlanEventPlanReady          = "plan.ready"
	PlanEventPlanFeedback       = "plan.feedback"
	PlanEventPlanApproved       = "plan.approved"
	PlanEventTasksSliced        = "tasks.sliced"
)

func IsPlanEvent(name string) bool {
	switch name {
	case PlanEventStatementSubmitted,
		PlanEventPlanReady,
		PlanEventPlanFeedback,
		PlanEventPlanApproved,
		PlanEventTasksSliced:
		return true
	default:
		return false
	}
}

type Event struct {
	SchemaVersion int            `json:"schema_version" yaml:"schema_version"`
	EventID       string         `json:"event_id" yaml:"event_id"`
	Event         string         `json:"event" yaml:"event"`
	ProjectID     string         `json:"project_id" yaml:"project_id"`
	SprintID      SprintID       `json:"sprint_id" yaml:"sprint_id"`
	TaskID        TaskID         `json:"task_id" yaml:"task_id"`
	Role          Role           `json:"role" yaml:"role"`
	Status        Status         `json:"status" yaml:"status"`
	Payload       map[string]any `json:"payload" yaml:"payload"`
	Timestamp     time.Time      `json:"timestamp" yaml:"timestamp"`
}

type StepResult struct {
	TaskID  TaskID         `json:"task_id" yaml:"task_id"`
	Role    Role           `json:"role" yaml:"role"`
	Status  Status         `json:"status" yaml:"status"`
	Verdict string         `json:"verdict,omitempty" yaml:"verdict,omitempty"`
	Payload map[string]any `json:"payload,omitempty" yaml:"payload,omitempty"`
}
