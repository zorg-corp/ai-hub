package engine

import (
	"context"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/fsm"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

type TaskSource interface {
	Tasks(ctx context.Context, sprint model.SprintID) ([]model.Task, error)
}

type TaskState interface {
	Status(ctx context.Context, sprint model.SprintID, task model.TaskID) (model.Status, error)
	SetStatus(ctx context.Context, sprint model.SprintID, task model.TaskID, status model.Status) error
	Verdict(ctx context.Context, sprint model.SprintID, task model.TaskID, role model.Role) (string, error)
	ResetVerdict(ctx context.Context, sprint model.SprintID, task model.TaskID, role model.Role) error
}

type ReplayData struct {
	Events []model.Event
}

type EventLog interface {
	Emit(ctx context.Context, event model.Event) error
	Replay(ctx context.Context) (ReplayData, error)
}

type AgentRequest struct {
	Sprint        model.SprintID
	Task          model.TaskID
	Role          model.Role
	Dir           string
	StatementPath string
	ReportPath    string
}

type AgentResult struct {
	Status   model.Status
	Verdict  string
	ExitCode int
	Stderr   string
}

type Agent interface {
	Run(ctx context.Context, request AgentRequest) (AgentResult, error)
}

type Workspace struct {
	Dir string
}

type Sandbox interface {
	Ensure(ctx context.Context, sprint model.SprintID, task model.TaskID) (Workspace, error)
}

type MergeOutcome string

const (
	MergeMerged  MergeOutcome = "merged"
	MergeRework  MergeOutcome = "rework"
	MergeBlocked MergeOutcome = "blocked"
)

const (
	MergeFailureConflict     = fsm.VerdictMergeConflict
	MergeFailureChecksFailed = fsm.VerdictMergeChecksFailed
)

type MergeResult struct {
	Outcome MergeOutcome
	Failure string
	Reason  string
}

type Merger interface {
	Merge(ctx context.Context, sprint model.SprintID, task model.TaskID) (MergeResult, error)
}
