package plan

import (
	"fmt"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

func Recover(events []model.Event, ref Ref, maxIterations int) (PlanState, error) {
	state, err := New(ref, maxIterations)
	if err != nil {
		return PlanState{}, err
	}
	for _, event := range events {
		converted, ok, err := fromEvent(event, ref)
		if err != nil {
			return PlanState{}, err
		}
		if !ok {
			continue
		}
		state, err = state.Apply(converted)
		if err != nil {
			return PlanState{}, err
		}
	}
	return state, nil
}

func fromEvent(event model.Event, ref Ref) (Event, bool, error) {
	kind := EventKind(event.Event)
	switch kind {
	case EventStatementSubmitted,
		EventPlanReady,
		EventPlanFeedback,
		EventPlanApproved,
		EventTasksSliced:
	default:
		return Event{}, false, nil
	}
	payload := event.Payload
	if payload == nil {
		return Event{}, false, fmt.Errorf("%w: event %s without payload", ErrInvalidEvent, kind)
	}
	sprint, err := eventSprint(event, payload)
	if err != nil {
		return Event{}, false, err
	}
	statement, err := optionalString(payload, "statement")
	if err != nil {
		return Event{}, false, err
	}
	if statement == "" {
		return Event{}, false, fmt.Errorf("%w: event %s without statement", ErrInvalidEvent, kind)
	}
	if sprint != ref.Sprint || model.TaskID(statement) != ref.Statement {
		return Event{}, false, nil
	}
	converted := Event{Kind: kind}
	converted.PlanPath, err = optionalString(payload, "plan_path")
	if err != nil {
		return Event{}, false, err
	}
	converted.SessionID, err = optionalString(payload, "session_id")
	if err != nil {
		return Event{}, false, err
	}
	switch kind {
	case EventPlanReady:
		converted.Questions, err = decodeQuestions(payload["questions"])
		if err != nil {
			return Event{}, false, err
		}
	case EventPlanFeedback:
		converted.FeedbackPath, err = optionalString(payload, "feedback_path")
		if err != nil {
			return Event{}, false, err
		}
		converted.Feedback, err = decodeFeedback(payload, ref)
		if err != nil {
			return Event{}, false, err
		}
	case EventTasksSliced:
		converted.TaskIDs, err = decodeTaskIDs(payload["task_ids"])
		if err != nil {
			return Event{}, false, err
		}
	}
	return converted, true, nil
}

func eventSprint(event model.Event, payload map[string]any) (model.SprintID, error) {
	if event.SprintID != "" {
		if err := event.SprintID.Validate(); err != nil {
			return "", fmt.Errorf("%w: %v", ErrInvalidEvent, err)
		}
		return event.SprintID, nil
	}
	value, err := optionalString(payload, "sprint")
	if err != nil {
		return "", err
	}
	sprint, err := model.ParseSprintID(value)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidEvent, err)
	}
	return sprint, nil
}

func decodeFeedback(payload map[string]any, ref Ref) (*Feedback, error) {
	feedbackID, err := optionalString(payload, "feedback_id")
	if err != nil {
		return nil, err
	}
	prompt, err := optionalString(payload, "prompt")
	if err != nil {
		return nil, err
	}
	answers, err := decodeAnswers(payload["answers"])
	if err != nil {
		return nil, err
	}
	approved := false
	if value, ok := payload["approved"]; ok && value != nil {
		flag, ok := value.(bool)
		if !ok {
			return nil, fmt.Errorf("%w: approved must be a boolean", ErrInvalidEvent)
		}
		approved = flag
	}
	return &Feedback{
		ID:        feedbackID,
		Sprint:    ref.Sprint,
		Statement: ref.Statement,
		Answers:   answers,
		Prompt:    prompt,
		Approved:  approved,
	}, nil
}

func decodeQuestions(value any) ([]model.Question, error) {
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case []model.Question:
		return append([]model.Question(nil), typed...), nil
	case []any:
		questions := make([]model.Question, 0, len(typed))
		for _, item := range typed {
			question, err := decodeQuestion(item)
			if err != nil {
				return nil, err
			}
			questions = append(questions, question)
		}
		return questions, nil
	default:
		return nil, fmt.Errorf("%w: questions must be an array", ErrInvalidEvent)
	}
}

func decodeQuestion(value any) (model.Question, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return model.Question{}, fmt.Errorf("%w: question must be an object", ErrInvalidEvent)
	}
	id, err := optionalString(object, "id")
	if err != nil {
		return model.Question{}, err
	}
	text, err := optionalString(object, "text")
	if err != nil {
		return model.Question{}, err
	}
	options, err := decodeStrings(object["options"])
	if err != nil {
		return model.Question{}, err
	}
	allowFreeText := false
	if value, ok := object["allow_free_text"]; ok && value != nil {
		flag, ok := value.(bool)
		if !ok {
			return model.Question{}, fmt.Errorf("%w: allow_free_text must be a boolean", ErrInvalidEvent)
		}
		allowFreeText = flag
	}
	return model.Question{
		ID:            id,
		Text:          text,
		Options:       options,
		AllowFreeText: allowFreeText,
	}, nil
}

func decodeAnswers(value any) (map[string]string, error) {
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case map[string]string:
		answers := make(map[string]string, len(typed))
		for key, item := range typed {
			answers[key] = item
		}
		return answers, nil
	case map[string]any:
		answers := make(map[string]string, len(typed))
		for key, item := range typed {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("%w: answer %q must be a string", ErrInvalidEvent, key)
			}
			answers[key] = text
		}
		return answers, nil
	default:
		return nil, fmt.Errorf("%w: answers must be an object", ErrInvalidEvent)
	}
}

func decodeTaskIDs(value any) ([]model.TaskID, error) {
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case []model.TaskID:
		return append([]model.TaskID(nil), typed...), nil
	case []any:
		taskIDs := make([]model.TaskID, 0, len(typed))
		for _, item := range typed {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("%w: task id must be a string", ErrInvalidEvent)
			}
			taskIDs = append(taskIDs, model.TaskID(text))
		}
		return taskIDs, nil
	default:
		return nil, fmt.Errorf("%w: task_ids must be an array", ErrInvalidEvent)
	}
}

func decodeStrings(value any) ([]string, error) {
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case []string:
		return append([]string(nil), typed...), nil
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("%w: option must be a string", ErrInvalidEvent)
			}
			items = append(items, text)
		}
		return items, nil
	default:
		return nil, fmt.Errorf("%w: options must be an array", ErrInvalidEvent)
	}
}

func optionalString(payload map[string]any, key string) (string, error) {
	value, ok := payload[key]
	if !ok || value == nil {
		return "", nil
	}
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%w: %s must be a string", ErrInvalidEvent, key)
	}
	return text, nil
}
