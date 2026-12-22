package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

type FileTaskWriter struct {
	root string
}

func NewFileTaskWriter(root string) (*FileTaskWriter, error) {
	resolved, err := resolveWorkspaceRoot(root)
	if err != nil {
		return nil, err
	}
	return &FileTaskWriter{root: resolved}, nil
}

func (writer *FileTaskWriter) UpdateHeader(ctx context.Context, sprint model.SprintID, id model.TaskID, patch HeaderPatch) error {
	if err := validateContext(ctx); err != nil {
		return err
	}
	if err := sprint.Validate(); err != nil {
		return fmt.Errorf("store: invalid sprint: %w", err)
	}
	if err := id.Validate(); err != nil {
		return fmt.Errorf("store: invalid task id: %w", err)
	}
	if err := validatePatch(patch); err != nil {
		return err
	}
	path, err := writer.locate(sprint, id)
	if err != nil {
		return err
	}
	lockPath := filepath.Join(writer.root, ".ai-workspace", ".locks", taskLockName(sprint, id))
	return withFileLock(ctx, lockPath, func() error {
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("store: read task file %s: %w", path, err)
		}
		header, body, err := splitFrontMatter(data)
		if err != nil {
			return fmt.Errorf("store: split task file %s: %w", path, err)
		}
		document, err := parseHeaderNode(header)
		if err != nil {
			return fmt.Errorf("store: parse task file %s: %w", path, err)
		}
		if err := applyPatch(document, patch); err != nil {
			return fmt.Errorf("store: patch task file %s: %w", path, err)
		}
		encoded, err := marshalHeader(document)
		if err != nil {
			return fmt.Errorf("store: encode task file %s: %w", path, err)
		}
		if err := writeFileAtomic(path, renderFrontMatter(encoded, body)); err != nil {
			return fmt.Errorf("store: write task file %s: %w", path, err)
		}
		return nil
	})
}

func taskLockName(sprint model.SprintID, id model.TaskID) string {
	return string(sprint) + "-" + string(id) + ".lock"
}

func (writer *FileTaskWriter) locate(sprint model.SprintID, id model.TaskID) (string, error) {
	tasksRoot := filepath.Join(writer.root, ".ai-workspace", "tasks", string(sprint))
	entries, err := os.ReadDir(tasksRoot)
	if err != nil {
		return "", fmt.Errorf("store: read tasks directory: %w", err)
	}
	matches := make([]string, 0, 1)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if _, err := model.ParseRole(entry.Name()); err != nil {
			continue
		}
		roleDir := filepath.Join(tasksRoot, entry.Name())
		files, err := os.ReadDir(roleDir)
		if err != nil {
			return "", fmt.Errorf("store: read role directory %s: %w", roleDir, err)
		}
		for _, file := range files {
			if file.IsDir() {
				continue
			}
			match := taskFilePattern.FindStringSubmatch(file.Name())
			if match == nil || match[1] != string(id) {
				continue
			}
			matches = append(matches, filepath.Join(roleDir, file.Name()))
		}
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("store: task %s/%s not found", sprint, id)
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("store: task %s/%s is ambiguous: %d files", sprint, id, len(matches))
	}
}
