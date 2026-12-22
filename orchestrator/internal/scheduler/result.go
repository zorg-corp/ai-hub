package scheduler

import (
	"errors"
	"fmt"
	"strings"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

var ErrIncomplete = errors.New("scheduler: sprint incomplete")

type Failure struct {
	TaskID model.TaskID
	Err    error
}

type Result struct {
	Sprint      model.SprintID
	Completed   []model.TaskID
	Blocked     []model.TaskID
	Unreachable []model.TaskID
	Failures    []Failure
}

func (result Result) OK() bool {
	return len(result.Blocked) == 0 && len(result.Unreachable) == 0 && len(result.Failures) == 0
}

func (result Result) Err() error {
	if result.OK() {
		return nil
	}
	parts := make([]string, 0, 3)
	if len(result.Blocked) > 0 {
		parts = append(parts, "blocked ["+joinTaskIDs(result.Blocked)+"]")
	}
	if len(result.Unreachable) > 0 {
		parts = append(parts, "unreachable ["+joinTaskIDs(result.Unreachable)+"]")
	}
	if len(result.Failures) > 0 {
		failures := make([]string, 0, len(result.Failures))
		for _, failure := range result.Failures {
			failures = append(failures, fmt.Sprintf("%s: %v", failure.TaskID, failure.Err))
		}
		parts = append(parts, "failures ["+strings.Join(failures, "; ")+"]")
	}
	return fmt.Errorf("%w: %s", ErrIncomplete, strings.Join(parts, ", "))
}

func joinTaskIDs(ids []model.TaskID) string {
	values := make([]string, len(ids))
	for index, id := range ids {
		values[index] = string(id)
	}
	return strings.Join(values, ", ")
}
