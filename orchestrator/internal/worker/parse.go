package worker

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

const (
	resultMarker = "EXEC_STEP_RESULT"
	maxNesting   = 8
)

var (
	ErrMissingResult = errors.New("worker: EXEC_STEP_RESULT marker not found")
	ErrCorruptResult = errors.New("worker: corrupt EXEC_STEP_RESULT marker")
)

func ParseStepResult(stdout []byte) (model.StepResult, error) {
	payload, err := extractPayload(string(stdout), 0)
	if err != nil {
		return model.StepResult{}, err
	}
	return decodePayload(payload, 0)
}

func extractPayload(text string, depth int) (string, error) {
	if depth > maxNesting {
		return "", fmt.Errorf("%w: nesting too deep", ErrCorruptResult)
	}
	if payload, ok := lastMarkerPayload(text); ok {
		return payload, nil
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", ErrMissingResult
	}
	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err != nil {
		return "", ErrMissingResult
	}
	return extractFromValue(value, depth+1)
}

func extractFromValue(value any, depth int) (string, error) {
	if depth > maxNesting {
		return "", fmt.Errorf("%w: nesting too deep", ErrCorruptResult)
	}
	switch typed := value.(type) {
	case string:
		if payload, ok := lastMarkerPayload(typed); ok {
			return payload, nil
		}
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return "", ErrMissingResult
		}
		var nested any
		if err := json.Unmarshal([]byte(trimmed), &nested); err != nil {
			return "", ErrMissingResult
		}
		return extractFromValue(nested, depth+1)
	case map[string]any:
		if nested, ok := typed["result"]; ok {
			return extractFromValue(nested, depth+1)
		}
		if isMarkerObject(typed) {
			encoded, err := json.Marshal(typed)
			if err != nil {
				return "", fmt.Errorf("%w: %v", ErrCorruptResult, err)
			}
			return string(encoded), nil
		}
		return "", ErrMissingResult
	case []any:
		for index := len(typed) - 1; index >= 0; index-- {
			if payload, err := extractFromValue(typed[index], depth+1); err == nil {
				return payload, nil
			}
		}
		return "", ErrMissingResult
	default:
		return "", ErrMissingResult
	}
}

func decodePayload(payload string, depth int) (model.StepResult, error) {
	if depth > maxNesting {
		return model.StepResult{}, fmt.Errorf("%w: nesting too deep", ErrCorruptResult)
	}
	trimmed := strings.TrimSpace(payload)
	if trimmed == "" {
		return model.StepResult{}, fmt.Errorf("%w: empty payload", ErrCorruptResult)
	}
	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err != nil {
		return model.StepResult{}, fmt.Errorf("%w: %v", ErrCorruptResult, err)
	}
	switch typed := value.(type) {
	case string:
		nested, err := extractPayload(typed, depth+1)
		if err != nil {
			return model.StepResult{}, err
		}
		return decodePayload(nested, depth+1)
	case map[string]any:
		return stepFromObject(typed)
	default:
		return model.StepResult{}, fmt.Errorf("%w: payload must be an object or string", ErrCorruptResult)
	}
}

func stepFromObject(object map[string]any) (model.StepResult, error) {
	task, ok := object["task"].(string)
	if !ok || strings.TrimSpace(task) == "" {
		return model.StepResult{}, fmt.Errorf("%w: missing task", ErrCorruptResult)
	}
	status, ok := object["status"].(string)
	if !ok || strings.TrimSpace(status) == "" {
		return model.StepResult{}, fmt.Errorf("%w: missing status", ErrCorruptResult)
	}
	step := model.StepResult{
		TaskID: model.TaskID(task),
		Status: model.Status(status),
	}
	if err := step.TaskID.Validate(); err != nil {
		return model.StepResult{}, fmt.Errorf("%w: %v", ErrCorruptResult, err)
	}
	if role, ok := object["role"].(string); ok {
		step.Role = model.Role(role)
	}
	if verdict, ok := object["verdict"].(string); ok {
		step.Verdict = verdict
	}
	payload := make(map[string]any, len(object))
	for key, value := range object {
		switch key {
		case "task", "role", "status", "verdict":
			continue
		}
		payload[key] = value
	}
	if len(payload) > 0 {
		step.Payload = payload
	}
	return step, nil
}

func lastMarkerPayload(text string) (string, bool) {
	lines := strings.Split(text, "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimSpace(strings.TrimSuffix(lines[index], "\r"))
		if !strings.HasPrefix(line, resultMarker) {
			continue
		}
		rest := line[len(resultMarker):]
		if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
			continue
		}
		return strings.TrimSpace(rest), true
	}
	return "", false
}

func isMarkerObject(object map[string]any) bool {
	_, hasTask := object["task"].(string)
	_, hasStatus := object["status"].(string)
	return hasTask && hasStatus
}
