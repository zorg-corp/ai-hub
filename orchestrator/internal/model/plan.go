package model

import "fmt"

type PlanStatus string

const (
	PlanStatusAwaitingApproval PlanStatus = "awaiting_approval"
	PlanStatusSliced           PlanStatus = "sliced"
	PlanStatusBlocked          PlanStatus = "blocked"
)

func (status PlanStatus) Validate() error {
	switch status {
	case PlanStatusAwaitingApproval, PlanStatusSliced, PlanStatusBlocked:
		return nil
	default:
		return fmt.Errorf("invalid plan status %q", string(status))
	}
}

type Question struct {
	ID            string   `json:"id" yaml:"id"`
	Text          string   `json:"text" yaml:"text"`
	Options       []string `json:"options" yaml:"options"`
	AllowFreeText bool     `json:"allow_free_text" yaml:"allow_free_text"`
}

type PlanStepResult struct {
	Sprint    SprintID   `json:"sprint" yaml:"sprint"`
	Statement TaskID     `json:"statement" yaml:"statement"`
	Status    PlanStatus `json:"status" yaml:"status"`
	PlanPath  string     `json:"plan_path" yaml:"plan_path"`
	Questions []Question `json:"questions" yaml:"questions"`
	Summary   string     `json:"summary" yaml:"summary"`
	TaskIDs   []TaskID   `json:"task_ids" yaml:"task_ids"`
	OK        bool       `json:"ok" yaml:"ok"`
	Reason    string     `json:"reason,omitempty" yaml:"reason,omitempty"`
}
