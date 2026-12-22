package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"gopkg.in/yaml.v3"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

var taskFilePattern = regexp.MustCompile(`^([0-9]{4,})-.+\.md$`)

type FileTaskSource struct {
	root string
}

type Statement struct {
	ID     string
	Sprint model.SprintID
	Path   string
}

type taskHeader struct {
	ID            string   `yaml:"id"`
	Sprint        string   `yaml:"sprint"`
	Title         string   `yaml:"title"`
	Role          string   `yaml:"role"`
	Status        string   `yaml:"status"`
	DependsOn     []string `yaml:"depends_on"`
	StatementPath string   `yaml:"statement_path"`
	ReportPath    string   `yaml:"report_path"`
	TargetApps    []string `yaml:"target_apps"`
	TestCases     []string `yaml:"test_cases"`
}

type statementHeader struct {
	Sprint    string `yaml:"sprint"`
	Statement string `yaml:"statement"`
}

func NewFileTaskSource(root string) (*FileTaskSource, error) {
	resolved, err := resolveWorkspaceRoot(root)
	if err != nil {
		return nil, err
	}
	return &FileTaskSource{root: resolved}, nil
}

func (source *FileTaskSource) Tasks(ctx context.Context, sprint model.SprintID) ([]model.Task, error) {
	if err := validateContext(ctx); err != nil {
		return nil, err
	}
	if err := sprint.Validate(); err != nil {
		return nil, fmt.Errorf("store: invalid sprint: %w", err)
	}
	tasksRoot := filepath.Join(source.root, ".ai-workspace", "tasks", string(sprint))
	entries, err := os.ReadDir(tasksRoot)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []model.Task{}, nil
		}
		return nil, fmt.Errorf("store: read tasks directory: %w", err)
	}
	tasks := make([]model.Task, 0, len(entries))
	seen := make(map[model.TaskID]string)
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("store: read tasks: %w", err)
		}
		if !entry.IsDir() {
			continue
		}
		if _, err := model.ParseRole(entry.Name()); err != nil {
			continue
		}
		roleDir := filepath.Join(tasksRoot, entry.Name())
		files, err := os.ReadDir(roleDir)
		if err != nil {
			return nil, fmt.Errorf("store: read role directory %s: %w", roleDir, err)
		}
		for _, file := range files {
			if file.IsDir() {
				continue
			}
			match := taskFilePattern.FindStringSubmatch(file.Name())
			if match == nil {
				continue
			}
			path := filepath.Join(roleDir, file.Name())
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, fmt.Errorf("store: read task file %s: %w", path, err)
			}
			task, err := parseTaskHeader(data, sprint)
			if err != nil {
				return nil, fmt.Errorf("store: parse task file %s: %w", path, err)
			}
			if match[1] != string(task.ID) {
				return nil, fmt.Errorf("store: task file %s declares id %s", path, task.ID)
			}
			if previous, ok := seen[task.ID]; ok {
				return nil, fmt.Errorf("store: duplicate task %s in %s and %s", task.ID, previous, path)
			}
			seen[task.ID] = path
			tasks = append(tasks, task)
		}
	}
	sort.Slice(tasks, func(left, right int) bool {
		return lessTaskID(tasks[left].ID, tasks[right].ID)
	})
	return tasks, nil
}

func (source *FileTaskSource) Statements(ctx context.Context, sprint model.SprintID) ([]Statement, error) {
	if err := validateContext(ctx); err != nil {
		return nil, err
	}
	if err := sprint.Validate(); err != nil {
		return nil, fmt.Errorf("store: invalid sprint: %w", err)
	}
	statementsRoot := filepath.Join(source.root, ".ai-workspace", "reports", string(sprint), "statements")
	entries, err := os.ReadDir(statementsRoot)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []Statement{}, nil
		}
		return nil, fmt.Errorf("store: read statements directory: %w", err)
	}
	statements := make([]Statement, 0, len(entries))
	seen := make(map[string]string)
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("store: read statements: %w", err)
		}
		if entry.IsDir() {
			continue
		}
		match := taskFilePattern.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		path := filepath.Join(statementsRoot, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("store: read statement file %s: %w", path, err)
		}
		statement, err := parseStatement(data, sprint)
		if err != nil {
			return nil, fmt.Errorf("store: parse statement file %s: %w", path, err)
		}
		if match[1] != statement.ID {
			return nil, fmt.Errorf("store: statement file %s declares id %s", path, statement.ID)
		}
		if previous, ok := seen[statement.ID]; ok {
			return nil, fmt.Errorf("store: duplicate statement %s in %s and %s", statement.ID, previous, path)
		}
		seen[statement.ID] = path
		relative, err := filepath.Rel(source.root, path)
		if err != nil {
			relative = path
		}
		statement.Path = filepath.ToSlash(relative)
		statements = append(statements, statement)
	}
	sort.Slice(statements, func(left, right int) bool {
		return lessTaskID(model.TaskID(statements[left].ID), model.TaskID(statements[right].ID))
	})
	return statements, nil
}

func parseTaskHeader(data []byte, sprint model.SprintID) (model.Task, error) {
	header, _, err := splitFrontMatter(data)
	if err != nil {
		return model.Task{}, err
	}
	var raw taskHeader
	if err := yaml.Unmarshal(header, &raw); err != nil {
		return model.Task{}, fmt.Errorf("parse task header: %w", err)
	}
	id, err := model.ParseTaskID(raw.ID)
	if err != nil {
		return model.Task{}, fmt.Errorf("parse task id: %w", err)
	}
	taskSprint, err := model.ParseSprintID(raw.Sprint)
	if err != nil {
		return model.Task{}, fmt.Errorf("parse task sprint: %w", err)
	}
	if taskSprint != sprint {
		return model.Task{}, fmt.Errorf("task %s belongs to sprint %s", id, taskSprint)
	}
	role, err := model.ParseRole(raw.Role)
	if err != nil {
		return model.Task{}, fmt.Errorf("parse task role: %w", err)
	}
	status, err := model.ParseStatus(raw.Status)
	if err != nil {
		return model.Task{}, fmt.Errorf("parse task status: %w", err)
	}
	dependencies := make([]model.TaskID, 0, len(raw.DependsOn))
	for _, dependency := range raw.DependsOn {
		parsed, err := model.ParseTaskID(dependency)
		if err != nil {
			return model.Task{}, fmt.Errorf("parse task dependency: %w", err)
		}
		dependencies = append(dependencies, parsed)
	}
	task := model.Task{
		ID:            id,
		Sprint:        taskSprint,
		Title:         raw.Title,
		Role:          role,
		Status:        status,
		DependsOn:     dependencies,
		StatementPath: raw.StatementPath,
		ReportPath:    raw.ReportPath,
		TargetApps:    raw.TargetApps,
		TestCases:     raw.TestCases,
	}
	if err := task.Validate(); err != nil {
		return model.Task{}, fmt.Errorf("validate task: %w", err)
	}
	return task, nil
}

func parseStatement(data []byte, sprint model.SprintID) (Statement, error) {
	header, _, err := splitFrontMatter(data)
	if err != nil {
		return Statement{}, err
	}
	var raw statementHeader
	if err := yaml.Unmarshal(header, &raw); err != nil {
		return Statement{}, fmt.Errorf("parse statement header: %w", err)
	}
	statementSprint, err := model.ParseSprintID(raw.Sprint)
	if err != nil {
		return Statement{}, fmt.Errorf("parse statement sprint: %w", err)
	}
	if statementSprint != sprint {
		return Statement{}, fmt.Errorf("statement %s belongs to sprint %s", raw.Statement, statementSprint)
	}
	if err := model.TaskID(raw.Statement).Validate(); err != nil {
		return Statement{}, fmt.Errorf("parse statement id: %w", err)
	}
	return Statement{ID: raw.Statement, Sprint: statementSprint}, nil
}

func resolveWorkspaceRoot(root string) (string, error) {
	if root == "" {
		current, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("store: resolve workspace root: %w", err)
		}
		root = current
	}
	resolved, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("store: resolve workspace root: %w", err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("store: stat workspace root: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("store: workspace root %s is not a directory", resolved)
	}
	return resolved, nil
}

func validateContext(ctx context.Context) error {
	if ctx == nil {
		return errors.New("store: nil context")
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("store: canceled: %w", err)
	}
	return nil
}

func lessTaskID(left model.TaskID, right model.TaskID) bool {
	leftValue := string(left)
	rightValue := string(right)
	if len(leftValue) != len(rightValue) {
		return len(leftValue) < len(rightValue)
	}
	return leftValue < rightValue
}
