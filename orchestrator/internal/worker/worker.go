package worker

import (
	"context"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

type Request struct {
	Sprint model.SprintID
	Task   model.TaskID
	Role   model.Role
	Dir    string
}

type Result struct {
	Step     model.StepResult
	ExitCode int
	Stdout   []byte
	Stderr   []byte
}

type AgentRunner interface {
	Run(ctx context.Context, request Request) (Result, error)
}
