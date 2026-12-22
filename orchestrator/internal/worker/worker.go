package worker

import (
	"context"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

type Mode string

const (
	ModeExec Mode = "exec"
	ModePlan Mode = "plan"
)

type Request struct {
	Sprint    model.SprintID
	Task      model.TaskID
	Statement model.TaskID
	Role      model.Role
	Mode      Mode
	SessionID string
	Approved  bool
	Feedback  string
	Dir       string
}

type Result struct {
	Step      model.StepResult
	Plan      model.PlanStepResult
	SessionID string
	ExitCode  int
	Stdout    []byte
	Stderr    []byte
}

type AgentRunner interface {
	Run(ctx context.Context, request Request) (Result, error)
}
