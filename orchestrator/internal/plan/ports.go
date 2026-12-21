package plan

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

var ErrInvalidCommand = errors.New("plan: invalid command")

type CommandKind string

const (
	CommandStatement CommandKind = "statement"
	CommandFeedback  CommandKind = "feedback"
)

type Command struct {
	Kind      CommandKind
	Sprint    model.SprintID
	Statement model.TaskID
	Feedback  *Feedback
	Path      string
	CommandID string
}

func (command Command) Validate() error {
	switch command.Kind {
	case CommandStatement, CommandFeedback:
	default:
		return fmt.Errorf("%w: unsupported kind %q", ErrInvalidCommand, command.Kind)
	}
	if err := command.Sprint.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidCommand, err)
	}
	if err := command.Statement.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidCommand, err)
	}
	if strings.TrimSpace(command.CommandID) == "" {
		return fmt.Errorf("%w: empty command id", ErrInvalidCommand)
	}
	switch command.Kind {
	case CommandFeedback:
		if command.Feedback == nil {
			return fmt.Errorf("%w: feedback command without feedback", ErrInvalidCommand)
		}
	case CommandStatement:
		if command.Feedback != nil {
			return fmt.Errorf("%w: statement command with feedback", ErrInvalidCommand)
		}
	}
	return nil
}

type TaskSource interface {
	Pending(ctx context.Context, sprint model.SprintID) ([]Command, error)
}

type EventLog interface {
	Emit(ctx context.Context, event model.Event) error
	Replay(ctx context.Context) ([]model.Event, error)
}

type AgentRequest struct {
	Sprint       model.SprintID
	Statement    model.TaskID
	SessionID    string
	Approved     bool
	Feedback     *Feedback
	FeedbackPath string
}

type AgentResult struct {
	Status    model.PlanStatus
	PlanPath  string
	SessionID string
	Questions []model.Question
	TaskIDs   []model.TaskID
	Summary   string
	Reason    string
	ADRPath   string
}

type Agent interface {
	Run(ctx context.Context, request AgentRequest) (AgentResult, error)
}
