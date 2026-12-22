package plan

import (
	"errors"
	"fmt"
	"strings"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

const MaxPromptBytes = 64 * 1024

var ErrInvalidFeedback = errors.New("plan: invalid feedback")

type Feedback struct {
	ID        string            `json:"feedback_id" yaml:"feedback_id"`
	Sprint    model.SprintID    `json:"sprint" yaml:"sprint"`
	Statement model.TaskID      `json:"statement" yaml:"statement"`
	Answers   map[string]string `json:"answers" yaml:"answers"`
	Prompt    string            `json:"prompt" yaml:"prompt"`
	Approved  bool              `json:"approved" yaml:"approved"`
}

func (feedback Feedback) Validate(ref Ref, questions []model.Question) error {
	if strings.TrimSpace(feedback.ID) == "" {
		return fmt.Errorf("%w: empty feedback id", ErrInvalidFeedback)
	}
	if feedback.Sprint != "" && feedback.Sprint != ref.Sprint {
		return fmt.Errorf("%w: sprint %s does not match %s", ErrInvalidFeedback, feedback.Sprint, ref.Sprint)
	}
	if feedback.Statement != "" && feedback.Statement != ref.Statement {
		return fmt.Errorf("%w: statement %s does not match %s", ErrInvalidFeedback, feedback.Statement, ref.Statement)
	}
	if len(feedback.Prompt) > MaxPromptBytes {
		return fmt.Errorf("%w: prompt exceeds %d bytes", ErrInvalidFeedback, MaxPromptBytes)
	}
	if strings.ContainsRune(feedback.Prompt, '\x00') {
		return fmt.Errorf("%w: prompt contains null byte", ErrInvalidFeedback)
	}
	known := make(map[string]model.Question, len(questions))
	for _, question := range questions {
		known[question.ID] = question
	}
	answered := make(map[string]struct{}, len(feedback.Answers))
	for id, value := range feedback.Answers {
		question, ok := known[id]
		if !ok {
			return fmt.Errorf("%w: unknown question %q", ErrInvalidFeedback, id)
		}
		if !validAnswer(question, value) {
			return fmt.Errorf("%w: invalid answer for question %q", ErrInvalidFeedback, id)
		}
		answered[id] = struct{}{}
	}
	if feedback.Approved || strings.TrimSpace(feedback.Prompt) != "" {
		return nil
	}
	for _, question := range questions {
		if _, ok := answered[question.ID]; !ok {
			return fmt.Errorf("%w: missing answer for question %q", ErrInvalidFeedback, question.ID)
		}
	}
	return nil
}

func validAnswer(question model.Question, value string) bool {
	for _, option := range question.Options {
		if value == option {
			return true
		}
	}
	if question.AllowFreeText {
		return strings.TrimSpace(value) != ""
	}
	return false
}
