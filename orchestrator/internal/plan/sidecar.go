package plan

import (
	"fmt"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

type Sidecar struct {
	Status    model.PlanStatus `json:"status"`
	PlanPath  string           `json:"plan_path"`
	SessionID string           `json:"session_id"`
	Iteration int              `json:"iteration"`
	Questions []model.Question `json:"questions"`
	Summary   string           `json:"summary"`
	TaskIDs   []model.TaskID   `json:"task_ids"`
	ADRPath   string           `json:"adr_path"`
}

func (sidecar Sidecar) Validate() error {
	if err := sidecar.Status.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidAgentResult, err)
	}
	if sidecar.Iteration < 0 {
		return fmt.Errorf("%w: negative iteration %d", ErrInvalidAgentResult, sidecar.Iteration)
	}
	if sidecar.Status == model.PlanStatusBlocked {
		return nil
	}
	if err := validateQuestions(sidecar.Questions); err != nil {
		return err
	}
	if sidecar.Status == model.PlanStatusSliced {
		if len(sidecar.TaskIDs) == 0 {
			return fmt.Errorf("%w: sliced sidecar without task ids", ErrInvalidAgentResult)
		}
		if err := validateTaskIDs(sidecar.TaskIDs); err != nil {
			return err
		}
	}
	return nil
}
