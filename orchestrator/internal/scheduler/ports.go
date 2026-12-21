package scheduler

import (
	"context"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

type TaskSource interface {
	Tasks(ctx context.Context, sprint model.SprintID) ([]model.Task, error)
}
