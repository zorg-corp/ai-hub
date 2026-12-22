package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/plan"
)

const (
	maxFeedbackBytes  = plan.MaxPromptBytes + 4096
	maxFeedbackNumber = 99999
)

type FilePlanSource struct {
	root string
}

func NewFilePlanSource(root string) (*FilePlanSource, error) {
	resolved, err := resolveWorkspaceRoot(root)
	if err != nil {
		return nil, err
	}
	return &FilePlanSource{root: resolved}, nil
}

func (source *FilePlanSource) Pending(ctx context.Context, sprint model.SprintID) ([]plan.Command, error) {
	if err := validateContext(ctx); err != nil {
		return nil, err
	}
	if err := sprint.Validate(); err != nil {
		return nil, fmt.Errorf("store: invalid sprint: %w", err)
	}
	statements, err := source.statements(ctx, sprint)
	if err != nil {
		return nil, err
	}
	commands := make([]plan.Command, 0, len(statements))
	for _, statement := range statements {
		commands = append(commands, plan.Command{
			Kind:      plan.CommandStatement,
			Sprint:    sprint,
			Statement: model.TaskID(statement.ID),
			Path:      statement.Path,
			CommandID: "statement:" + string(sprint) + "/" + statement.ID,
		})
	}
	feedbacks, err := source.feedbackCommands(ctx, sprint)
	if err != nil {
		return nil, err
	}
	return append(commands, feedbacks...), nil
}

func (source *FilePlanSource) WriteFeedback(ctx context.Context, feedback plan.Feedback) (string, error) {
	if err := validateContext(ctx); err != nil {
		return "", err
	}
	if err := feedback.Sprint.Validate(); err != nil {
		return "", fmt.Errorf("store: invalid feedback sprint: %w", err)
	}
	if err := feedback.Statement.Validate(); err != nil {
		return "", fmt.Errorf("store: invalid feedback statement: %w", err)
	}
	if strings.TrimSpace(feedback.ID) == "" {
		return "", errors.New("store: feedback id must not be empty")
	}
	if len(feedback.Prompt) > plan.MaxPromptBytes {
		return "", fmt.Errorf("store: feedback prompt exceeds %d bytes", plan.MaxPromptBytes)
	}
	if strings.ContainsRune(feedback.Prompt, '\x00') {
		return "", errors.New("store: feedback prompt contains a null byte")
	}
	directory := filepath.Join(source.root, ".ai-workspace", "plan", string(feedback.Sprint), string(feedback.Statement))
	if existing, ok, err := existingFeedback(directory, feedback.ID); err != nil {
		return "", err
	} else if ok {
		return source.relative(existing), nil
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return "", fmt.Errorf("store: create feedback directory: %w", err)
	}
	data, err := json.MarshalIndent(feedback, "", "  ")
	if err != nil {
		return "", fmt.Errorf("store: encode feedback: %w", err)
	}
	data = append(data, '\n')
	for number := 1; number <= maxFeedbackNumber; number++ {
		path := filepath.Join(directory, fmt.Sprintf("feedback-%04d.json", number))
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("store: create feedback file: %w", err)
		}
		if _, err := file.Write(data); err != nil {
			_ = file.Close()
			return "", fmt.Errorf("store: write feedback file: %w", err)
		}
		if err := file.Sync(); err != nil {
			_ = file.Close()
			return "", fmt.Errorf("store: sync feedback file: %w", err)
		}
		if err := file.Close(); err != nil {
			return "", fmt.Errorf("store: close feedback file: %w", err)
		}
		return source.relative(path), nil
	}
	return "", fmt.Errorf("store: no free feedback file number in %s", directory)
}

func (source *FilePlanSource) statements(ctx context.Context, sprint model.SprintID) ([]Statement, error) {
	tasks, err := NewFileTaskSource(source.root)
	if err != nil {
		return nil, err
	}
	return tasks.Statements(ctx, sprint)
}

func (source *FilePlanSource) feedbackCommands(ctx context.Context, sprint model.SprintID) ([]plan.Command, error) {
	root := filepath.Join(source.root, ".ai-workspace", "plan", string(sprint))
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("store: read plan directory: %w", err)
	}
	commands := make([]plan.Command, 0)
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("store: read plan commands: %w", err)
		}
		if !entry.IsDir() {
			continue
		}
		statement, err := model.ParseTaskID(entry.Name())
		if err != nil {
			continue
		}
		directory := filepath.Join(root, entry.Name())
		files, err := os.ReadDir(directory)
		if err != nil {
			return nil, fmt.Errorf("store: read plan statement directory %s: %w", directory, err)
		}
		for _, file := range files {
			if file.IsDir() {
				continue
			}
			if _, ok := feedbackNumber(file.Name()); !ok {
				continue
			}
			path := filepath.Join(directory, file.Name())
			feedback, err := readFeedback(path, sprint, statement)
			if err != nil {
				return nil, err
			}
			commands = append(commands, plan.Command{
				Kind:      plan.CommandFeedback,
				Sprint:    sprint,
				Statement: statement,
				Feedback:  &feedback,
				Path:      source.relative(path),
				CommandID: "feedback:" + string(sprint) + "/" + string(statement) + "/" + feedback.ID,
			})
		}
	}
	return commands, nil
}

func readFeedback(path string, sprint model.SprintID, statement model.TaskID) (plan.Feedback, error) {
	info, err := os.Stat(path)
	if err != nil {
		return plan.Feedback{}, fmt.Errorf("store: stat feedback file %s: %w", path, err)
	}
	if info.Size() > maxFeedbackBytes {
		return plan.Feedback{}, fmt.Errorf("store: feedback file %s exceeds %d bytes", path, maxFeedbackBytes)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return plan.Feedback{}, fmt.Errorf("store: read feedback file %s: %w", path, err)
	}
	if bytes.ContainsRune(data, '\x00') {
		return plan.Feedback{}, fmt.Errorf("store: feedback file %s contains a null byte", path)
	}
	var feedback plan.Feedback
	if err := json.Unmarshal(data, &feedback); err != nil {
		return plan.Feedback{}, fmt.Errorf("store: parse feedback file %s: %w", path, err)
	}
	if strings.TrimSpace(feedback.ID) == "" {
		return plan.Feedback{}, fmt.Errorf("store: feedback file %s has no feedback id", path)
	}
	if feedback.Sprint != "" && feedback.Sprint != sprint {
		return plan.Feedback{}, fmt.Errorf("store: feedback file %s belongs to sprint %s", path, feedback.Sprint)
	}
	if feedback.Statement != "" && feedback.Statement != statement {
		return plan.Feedback{}, fmt.Errorf("store: feedback file %s belongs to statement %s", path, feedback.Statement)
	}
	if len(feedback.Prompt) > plan.MaxPromptBytes {
		return plan.Feedback{}, fmt.Errorf("store: feedback file %s prompt exceeds %d bytes", path, plan.MaxPromptBytes)
	}
	return feedback, nil
}

func existingFeedback(directory string, id string) (string, bool, error) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("store: read feedback directory: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if _, ok := feedbackNumber(entry.Name()); !ok {
			continue
		}
		path := filepath.Join(directory, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var feedback plan.Feedback
		if err := json.Unmarshal(data, &feedback); err != nil {
			continue
		}
		if feedback.ID == id {
			return path, true, nil
		}
	}
	return "", false, nil
}

func feedbackNumber(name string) (int, bool) {
	if !strings.HasPrefix(name, "feedback-") || !strings.HasSuffix(name, ".json") {
		return 0, false
	}
	digits := strings.TrimSuffix(strings.TrimPrefix(name, "feedback-"), ".json")
	if len(digits) < 4 {
		return 0, false
	}
	number := 0
	for _, digit := range digits {
		if digit < '0' || digit > '9' {
			return 0, false
		}
		number = number*10 + int(digit-'0')
	}
	return number, true
}

func (source *FilePlanSource) relative(path string) string {
	relative, err := filepath.Rel(source.root, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(relative)
}
