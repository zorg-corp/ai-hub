package worker

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

const (
	execResultMarker = "EXEC_STEP_RESULT"
	planResultMarker = "PLAN_STEP_RESULT"
	maxNesting       = 8
)

var (
	ErrMissingResult     = errors.New("worker: EXEC_STEP_RESULT marker not found")
	ErrCorruptResult     = errors.New("worker: corrupt EXEC_STEP_RESULT marker")
	ErrMissingPlanResult = errors.New("worker: PLAN_STEP_RESULT marker not found")
	ErrCorruptPlanResult = errors.New("worker: corrupt PLAN_STEP_RESULT marker")
)

type markerSpec struct {
	marker   string
	missing  error
	corrupt  error
	isObject func(map[string]any) bool
}

var (
	execMarker = markerSpec{
		marker:  execResultMarker,
		missing: ErrMissingResult,
		corrupt: ErrCorruptResult,
		isObject: func(object map[string]any) bool {
			_, hasTask := object["task"].(string)
			_, hasStatus := object["status"].(string)
			return hasTask && hasStatus
		},
	}
	planMarker = markerSpec{
		marker:  planResultMarker,
		missing: ErrMissingPlanResult,
		corrupt: ErrCorruptPlanResult,
		isObject: func(object map[string]any) bool {
			_, hasSprint := object["sprint"].(string)
			_, hasStatement := object["statement"].(string)
			_, hasStatus := object["status"].(string)
			return hasSprint && hasStatement && hasStatus
		},
	}
)

func ParseStepResult(stdout []byte) (model.StepResult, error) {
	payload, err := extractPayload(string(stdout), execMarker, 0)
	if err != nil {
		return model.StepResult{}, err
	}
	resolved, err := resolvePayload(payload, execMarker, 0)
	if err != nil {
		return model.StepResult{}, err
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(resolved), &object); err != nil {
		return model.StepResult{}, fmt.Errorf("%w: %v", ErrCorruptResult, err)
	}
	return stepFromObject(object)
}

func ParsePlanStepResult(stdout []byte) (model.PlanStepResult, error) {
	payload, err := extractPayload(string(stdout), planMarker, 0)
	if err != nil {
		return model.PlanStepResult{}, err
	}
	resolved, err := resolvePayload(payload, planMarker, 0)
	if err != nil {
		return model.PlanStepResult{}, err
	}
	var result model.PlanStepResult
	if err := json.Unmarshal([]byte(resolved), &result); err != nil {
		return model.PlanStepResult{}, fmt.Errorf("%w: %v", ErrCorruptPlanResult, err)
	}
	if err := validatePlanStepResult(result); err != nil {
		return model.PlanStepResult{}, fmt.Errorf("%w: %v", ErrCorruptPlanResult, err)
	}
	return result, nil
}

func ParseSessionID(stdout []byte) string {
	sessionID, _ := sessionFromText(string(stdout), 0)
	return sessionID
}

func extractPayload(text string, spec markerSpec, depth int) (string, error) {
	if depth > maxNesting {
		return "", fmt.Errorf("%w: nesting too deep", spec.corrupt)
	}
	if payload, ok := lastMarkerPayload(text, spec.marker); ok {
		return payload, nil
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", spec.missing
	}
	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err != nil {
		return "", spec.missing
	}
	return extractFromValue(value, spec, depth+1)
}

func extractFromValue(value any, spec markerSpec, depth int) (string, error) {
	if depth > maxNesting {
		return "", fmt.Errorf("%w: nesting too deep", spec.corrupt)
	}
	switch typed := value.(type) {
	case string:
		if payload, ok := lastMarkerPayload(typed, spec.marker); ok {
			return payload, nil
		}
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return "", spec.missing
		}
		var nested any
		if err := json.Unmarshal([]byte(trimmed), &nested); err != nil {
			return "", spec.missing
		}
		return extractFromValue(nested, spec, depth+1)
	case map[string]any:
		if nested, ok := typed["result"]; ok {
			return extractFromValue(nested, spec, depth+1)
		}
		if spec.isObject(typed) {
			encoded, err := json.Marshal(typed)
			if err != nil {
				return "", fmt.Errorf("%w: %v", spec.corrupt, err)
			}
			return string(encoded), nil
		}
		return "", spec.missing
	case []any:
		for index := len(typed) - 1; index >= 0; index-- {
			if payload, err := extractFromValue(typed[index], spec, depth+1); err == nil {
				return payload, nil
			}
		}
		return "", spec.missing
	default:
		return "", spec.missing
	}
}

func resolvePayload(payload string, spec markerSpec, depth int) (string, error) {
	if depth > maxNesting {
		return "", fmt.Errorf("%w: nesting too deep", spec.corrupt)
	}
	trimmed := strings.TrimSpace(payload)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty payload", spec.corrupt)
	}
	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err != nil {
		return "", fmt.Errorf("%w: %v", spec.corrupt, err)
	}
	switch typed := value.(type) {
	case string:
		nested, err := extractPayload(typed, spec, depth+1)
		if err != nil {
			return "", err
		}
		return resolvePayload(nested, spec, depth+1)
	case map[string]any:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return "", fmt.Errorf("%w: %v", spec.corrupt, err)
		}
		return string(encoded), nil
	default:
		return "", fmt.Errorf("%w: payload must be an object or string", spec.corrupt)
	}
}

func validatePlanStepResult(result model.PlanStepResult) error {
	if err := result.Sprint.Validate(); err != nil {
		return err
	}
	if err := result.Statement.Validate(); err != nil {
		return err
	}
	if err := result.Status.Validate(); err != nil {
		return err
	}
	for _, question := range result.Questions {
		if strings.TrimSpace(question.ID) == "" {
			return errors.New("question without id")
		}
	}
	for _, taskID := range result.TaskIDs {
		if err := taskID.Validate(); err != nil {
			return err
		}
	}
	return nil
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

func lastMarkerPayload(text string, marker string) (string, bool) {
	lines := strings.Split(text, "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimSpace(strings.TrimSuffix(lines[index], "\r"))
		if !strings.HasPrefix(line, marker) {
			continue
		}
		rest := line[len(marker):]
		if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
			continue
		}
		return strings.TrimSpace(rest), true
	}
	return "", false
}

func sessionFromText(text string, depth int) (string, bool) {
	if depth > maxNesting {
		return "", false
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", false
	}
	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err != nil {
		return "", false
	}
	return sessionFromValue(value, depth+1)
}

func sessionFromValue(value any, depth int) (string, bool) {
	if depth > maxNesting {
		return "", false
	}
	switch typed := value.(type) {
	case map[string]any:
		if sessionID, ok := typed["session_id"].(string); ok && strings.TrimSpace(sessionID) != "" {
			return sessionID, true
		}
		if nested, ok := typed["result"]; ok {
			return sessionFromValue(nested, depth+1)
		}
		return "", false
	case string:
		return sessionFromText(typed, depth+1)
	case []any:
		for index := len(typed) - 1; index >= 0; index-- {
			if sessionID, ok := sessionFromValue(typed[index], depth+1); ok {
				return sessionID, true
			}
		}
		return "", false
	default:
		return "", false
	}
}
