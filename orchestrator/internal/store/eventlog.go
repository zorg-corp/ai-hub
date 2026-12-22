package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

const (
	CurrentSchemaVersion = 1

	EventStepStarted  = "step.started"
	EventStepFinished = "step.finished"

	PayloadAttempts      = "attempts"
	PayloadMergeAttempts = "merge_attempts"
)

type JSONLFileSink struct {
	root      string
	projectID string
}

type TaskKey struct {
	Sprint model.SprintID
	Task   model.TaskID
}

type TaskProgress struct {
	TaskID          model.TaskID
	Status          model.Status
	Attempts        int
	MergeAttempts   int
	UnfinishedRoles []model.Role
}

type ReplayResult struct {
	Events []model.Event
	Tasks  map[TaskKey]TaskProgress
}

func NewJSONLFileSink(root string, projectID string) (*JSONLFileSink, error) {
	resolved, err := resolveWorkspaceRoot(root)
	if err != nil {
		return nil, err
	}
	return &JSONLFileSink{root: resolved, projectID: projectID}, nil
}

func (sink *JSONLFileSink) Emit(ctx context.Context, event model.Event) error {
	if err := validateContext(ctx); err != nil {
		return err
	}
	prepared, err := sink.prepare(event)
	if err != nil {
		return err
	}
	line, err := json.Marshal(prepared)
	if err != nil {
		return fmt.Errorf("store: encode event: %w", err)
	}
	line = append(line, '\n')
	path := filepath.Join(sink.root, ".ai-workspace", "events.jsonl")
	lockPath := filepath.Join(sink.root, ".ai-workspace", ".locks", "events.lock")
	return withFileLock(ctx, lockPath, func() error {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fmt.Errorf("store: create events directory: %w", err)
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			return fmt.Errorf("store: open events file: %w", err)
		}
		if err := appendEventLine(file, line); err != nil {
			_ = file.Close()
			return err
		}
		if err := file.Close(); err != nil {
			return fmt.Errorf("store: close events file: %w", err)
		}
		return nil
	})
}

func appendEventLine(file *os.File, line []byte) error {
	if err := repairEventsTail(file); err != nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekEnd); err != nil {
		return fmt.Errorf("store: seek events file: %w", err)
	}
	if _, err := file.Write(line); err != nil {
		return fmt.Errorf("store: append event: %w", err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("store: sync events file: %w", err)
	}
	return nil
}

func repairEventsTail(file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("store: stat events file: %w", err)
	}
	size := info.Size()
	if size == 0 {
		return nil
	}
	last := make([]byte, 1)
	if _, err := file.ReadAt(last, size-1); err != nil {
		return fmt.Errorf("store: read events tail: %w", err)
	}
	if last[0] == '\n' {
		return nil
	}
	offset, err := tailOffset(file, size)
	if err != nil {
		return err
	}
	tail := make([]byte, size-offset)
	if _, err := file.ReadAt(tail, offset); err != nil {
		return fmt.Errorf("store: read events tail: %w", err)
	}
	if validEventLine(bytes.TrimSpace(tail)) {
		if _, err := file.WriteAt([]byte{'\n'}, size); err != nil {
			return fmt.Errorf("store: repair events tail: %w", err)
		}
		return nil
	}
	if err := file.Truncate(offset); err != nil {
		return fmt.Errorf("store: truncate events tail: %w", err)
	}
	return nil
}

func tailOffset(file *os.File, size int64) (int64, error) {
	const chunkSize = 4096
	buffer := make([]byte, chunkSize)
	end := size
	for end > 0 {
		start := end - chunkSize
		if start < 0 {
			start = 0
		}
		chunk := buffer[:end-start]
		if _, err := file.ReadAt(chunk, start); err != nil {
			return 0, fmt.Errorf("store: read events chunk: %w", err)
		}
		if index := bytes.LastIndexByte(chunk, '\n'); index >= 0 {
			return start + int64(index) + 1, nil
		}
		end = start
	}
	return 0, nil
}

func validEventLine(line []byte) bool {
	if !json.Valid(line) {
		return false
	}
	var event model.Event
	if err := json.Unmarshal(line, &event); err != nil {
		return false
	}
	return validateEvent(event) == nil
}

func (sink *JSONLFileSink) Replay(ctx context.Context) (ReplayResult, error) {
	if err := validateContext(ctx); err != nil {
		return ReplayResult{}, err
	}
	path := filepath.Join(sink.root, ".ai-workspace", "events.jsonl")
	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return newReplayResult(), nil
		}
		return ReplayResult{}, fmt.Errorf("store: open events file: %w", err)
	}
	defer file.Close()
	return ReplayJSONL(ctx, file)
}

func ReplayJSONL(ctx context.Context, reader io.Reader) (ReplayResult, error) {
	if err := validateContext(ctx); err != nil {
		return ReplayResult{}, err
	}
	if reader == nil {
		return ReplayResult{}, errors.New("store: nil event reader")
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return ReplayResult{}, fmt.Errorf("store: read events: %w", err)
	}
	complete := data
	if len(data) > 0 && data[len(data)-1] != '\n' {
		index := bytes.LastIndexByte(data, '\n')
		if index < 0 {
			complete = nil
		} else {
			complete = data[:index+1]
		}
	}
	result := newReplayResult()
	lineNumber := 0
	for len(complete) > 0 {
		index := bytes.IndexByte(complete, '\n')
		if index < 0 {
			break
		}
		line := bytes.TrimSpace(complete[:index])
		complete = complete[index+1:]
		lineNumber++
		if err := ctx.Err(); err != nil {
			return ReplayResult{}, fmt.Errorf("store: replay events: %w", err)
		}
		if len(line) == 0 {
			continue
		}
		var event model.Event
		if err := json.Unmarshal(line, &event); err != nil {
			return ReplayResult{}, fmt.Errorf("store: replay line %d: %w", lineNumber, err)
		}
		if err := validateEvent(event); err != nil {
			return ReplayResult{}, fmt.Errorf("store: replay line %d: %w", lineNumber, err)
		}
		result.Events = append(result.Events, event)
		applyEvent(&result, event)
	}
	finalizeReplay(&result)
	return result, nil
}

func (sink *JSONLFileSink) prepare(event model.Event) (model.Event, error) {
	if event.ProjectID == "" {
		event.ProjectID = sink.projectID
	}
	if event.SchemaVersion == 0 {
		event.SchemaVersion = CurrentSchemaVersion
	}
	if event.EventID == "" {
		eventID, err := newEventID()
		if err != nil {
			return model.Event{}, err
		}
		event.EventID = eventID
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}
	if event.Payload == nil {
		event.Payload = map[string]any{}
	}
	if err := validateEvent(event); err != nil {
		return model.Event{}, err
	}
	return event, nil
}

func validateEvent(event model.Event) error {
	if event.SchemaVersion != CurrentSchemaVersion {
		return fmt.Errorf("unsupported schema version %d", event.SchemaVersion)
	}
	if event.EventID == "" {
		return errors.New("missing event_id")
	}
	if event.Event == "" {
		return errors.New("missing event")
	}
	if event.ProjectID == "" {
		return errors.New("missing project_id")
	}
	if err := event.SprintID.Validate(); err != nil {
		return fmt.Errorf("invalid sprint_id: %w", err)
	}
	if event.Payload == nil {
		return errors.New("missing payload")
	}
	if event.Timestamp.IsZero() {
		return errors.New("missing timestamp")
	}
	if model.IsPlanEvent(event.Event) {
		if event.TaskID != "" || event.Role != "" || event.Status != "" {
			return fmt.Errorf("plan event %s must not set task_id, role or status", event.Event)
		}
		return nil
	}
	if err := event.TaskID.Validate(); err != nil {
		return fmt.Errorf("invalid task_id: %w", err)
	}
	if err := event.Role.Validate(); err != nil {
		return fmt.Errorf("invalid role: %w", err)
	}
	if err := event.Status.Validate(); err != nil {
		return fmt.Errorf("invalid status: %w", err)
	}
	return nil
}

func newEventID() (string, error) {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("store: generate event id: %w", err)
	}
	return hex.EncodeToString(buffer), nil
}

func newReplayResult() ReplayResult {
	return ReplayResult{Tasks: make(map[TaskKey]TaskProgress)}
}

func applyEvent(result *ReplayResult, event model.Event) {
	if model.IsPlanEvent(event.Event) {
		return
	}
	key := TaskKey{Sprint: event.SprintID, Task: event.TaskID}
	progress := result.Tasks[key]
	progress.TaskID = event.TaskID
	progress.Status = event.Status
	if attempts, ok := payloadInt(event.Payload, PayloadAttempts); ok {
		progress.Attempts = attempts
	}
	if mergeAttempts, ok := payloadInt(event.Payload, PayloadMergeAttempts); ok {
		progress.MergeAttempts = mergeAttempts
	}
	switch event.Event {
	case EventStepStarted:
		progress.UnfinishedRoles = addRole(progress.UnfinishedRoles, event.Role)
	case EventStepFinished:
		progress.UnfinishedRoles = removeRole(progress.UnfinishedRoles, event.Role)
	}
	result.Tasks[key] = progress
}

func finalizeReplay(result *ReplayResult) {
	for key, progress := range result.Tasks {
		if len(progress.UnfinishedRoles) == 0 {
			progress.UnfinishedRoles = nil
		} else {
			sort.Slice(progress.UnfinishedRoles, func(left, right int) bool {
				return progress.UnfinishedRoles[left] < progress.UnfinishedRoles[right]
			})
		}
		result.Tasks[key] = progress
	}
}

func addRole(roles []model.Role, role model.Role) []model.Role {
	for _, existing := range roles {
		if existing == role {
			return roles
		}
	}
	return append(roles, role)
}

func removeRole(roles []model.Role, role model.Role) []model.Role {
	for index, existing := range roles {
		if existing == role {
			return append(roles[:index], roles[index+1:]...)
		}
	}
	return roles
}

func payloadInt(payload map[string]any, key string) (int, bool) {
	value, ok := payload[key]
	if !ok {
		return 0, false
	}
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case float64:
		if math.Trunc(typed) != typed {
			return 0, false
		}
		return int(typed), true
	case json.Number:
		number, err := typed.Int64()
		if err != nil {
			return 0, false
		}
		return int(number), true
	default:
		return 0, false
	}
}
