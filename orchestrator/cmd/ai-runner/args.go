package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

var errHelpRequested = errors.New("help requested")

type modelFlags map[model.Role]string

func (flags *modelFlags) String() string {
	if flags == nil || len(*flags) == 0 {
		return ""
	}
	values := make([]string, 0, len(*flags))
	for _, role := range model.Roles() {
		name, ok := (*flags)[role]
		if !ok {
			continue
		}
		values = append(values, string(role)+"="+name)
	}
	return strings.Join(values, ",")
}

func (flags *modelFlags) Set(value string) error {
	name, modelName, ok := strings.Cut(value, "=")
	if !ok {
		return fmt.Errorf("expected <role>=<name>, got %q", value)
	}
	role, err := model.ParseRole(strings.TrimSpace(name))
	if err != nil {
		return err
	}
	modelName = strings.TrimSpace(modelName)
	if modelName == "" {
		return fmt.Errorf("model for role %s must not be empty", role)
	}
	if *flags == nil {
		*flags = modelFlags{}
	}
	(*flags)[role] = modelName
	return nil
}

type runOptions struct {
	Sprint        model.SprintID
	MaxWorkers    int
	MaxWorkersSet bool
	ConfigPath    string
	Workspace     string
	Models        map[model.Role]string
	DryRun        bool
}

type daemonOptions struct {
	Sprint        model.SprintID
	Interval      time.Duration
	MaxWorkers    int
	MaxWorkersSet bool
	ConfigPath    string
	Workspace     string
}

type planOptions struct {
	Sprint       model.SprintID
	Statement    model.TaskID
	FeedbackPath string
	Prompt       string
	PromptSet    bool
	Approve      bool
	ConfigPath   string
	Workspace    string
}

func parseRunArgs(args []string) (runOptions, error) {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var sprint string
	var maxWorkers int
	var configPath string
	var workspace string
	var dryRun bool
	models := modelFlags{}
	flags.StringVar(&sprint, "sprint", "", "")
	flags.IntVar(&maxWorkers, "max-workers", 0, "")
	flags.StringVar(&configPath, "config", "", "")
	flags.StringVar(&workspace, "workspace", "", "")
	flags.Var(&models, "model", "")
	flags.BoolVar(&dryRun, "dry-run", false, "")
	if err := flags.Parse(args); err != nil {
		return runOptions{}, argumentError(err)
	}
	if flags.NArg() > 0 {
		return runOptions{}, fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	sprintID, err := parseSprint(sprint)
	if err != nil {
		return runOptions{}, err
	}
	maxWorkersSet := flagChanged(flags, "max-workers")
	if maxWorkersSet && maxWorkers < 1 {
		return runOptions{}, fmt.Errorf("--max-workers must be at least 1, got %d", maxWorkers)
	}
	return runOptions{
		Sprint:        sprintID,
		MaxWorkers:    maxWorkers,
		MaxWorkersSet: maxWorkersSet,
		ConfigPath:    strings.TrimSpace(configPath),
		Workspace:     strings.TrimSpace(workspace),
		Models:        copyModels(models),
		DryRun:        dryRun,
	}, nil
}

func parseDaemonArgs(args []string) (daemonOptions, error) {
	flags := flag.NewFlagSet("daemon", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var sprint string
	maxWorkers := 0
	interval := 30 * time.Second
	var configPath string
	var workspace string
	flags.StringVar(&sprint, "sprint", "", "")
	flags.DurationVar(&interval, "interval", 30*time.Second, "")
	flags.IntVar(&maxWorkers, "max-workers", 0, "")
	flags.StringVar(&configPath, "config", "", "")
	flags.StringVar(&workspace, "workspace", "", "")
	if err := flags.Parse(args); err != nil {
		return daemonOptions{}, argumentError(err)
	}
	if flags.NArg() > 0 {
		return daemonOptions{}, fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	sprintID, err := parseSprint(sprint)
	if err != nil {
		return daemonOptions{}, err
	}
	maxWorkersSet := flagChanged(flags, "max-workers")
	if maxWorkersSet && maxWorkers < 1 {
		return daemonOptions{}, fmt.Errorf("--max-workers must be at least 1, got %d", maxWorkers)
	}
	if interval <= 0 {
		return daemonOptions{}, fmt.Errorf("--interval must be positive, got %s", interval)
	}
	return daemonOptions{
		Sprint:        sprintID,
		Interval:      interval,
		MaxWorkers:    maxWorkers,
		MaxWorkersSet: maxWorkersSet,
		ConfigPath:    strings.TrimSpace(configPath),
		Workspace:     strings.TrimSpace(workspace),
	}, nil
}

func parsePlanArgs(args []string) (planOptions, error) {
	flags := flag.NewFlagSet("plan", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var sprint string
	var statement string
	var feedbackPath string
	var prompt string
	var approve bool
	var configPath string
	var workspace string
	flags.StringVar(&sprint, "sprint", "", "")
	flags.StringVar(&statement, "statement", "", "")
	flags.StringVar(&feedbackPath, "feedback", "", "")
	flags.StringVar(&prompt, "prompt", "", "")
	flags.BoolVar(&approve, "approve", false, "")
	flags.StringVar(&configPath, "config", "", "")
	flags.StringVar(&workspace, "workspace", "", "")
	if err := flags.Parse(args); err != nil {
		return planOptions{}, argumentError(err)
	}
	if flags.NArg() > 0 {
		return planOptions{}, fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	sprintID, err := parseSprint(sprint)
	if err != nil {
		return planOptions{}, err
	}
	statementValue := strings.TrimSpace(statement)
	if statementValue == "" {
		return planOptions{}, errors.New("--statement is required")
	}
	statementID, err := model.ParseTaskID(statementValue)
	if err != nil {
		return planOptions{}, fmt.Errorf("--statement: %w", err)
	}
	feedback := strings.TrimSpace(feedbackPath)
	if flagChanged(flags, "feedback") && feedback == "" {
		return planOptions{}, errors.New("--feedback must not be empty")
	}
	promptSet := flagChanged(flags, "prompt")
	if promptSet && strings.TrimSpace(prompt) == "" {
		return planOptions{}, errors.New("--prompt must not be empty")
	}
	if feedback != "" && (promptSet || approve) {
		return planOptions{}, errors.New("--feedback cannot be combined with --prompt or --approve")
	}
	return planOptions{
		Sprint:       sprintID,
		Statement:    statementID,
		FeedbackPath: feedback,
		Prompt:       prompt,
		PromptSet:    promptSet,
		Approve:      approve,
		ConfigPath:   strings.TrimSpace(configPath),
		Workspace:    strings.TrimSpace(workspace),
	}, nil
}

func parseSprint(value string) (model.SprintID, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errors.New("--sprint is required")
	}
	sprint, err := model.ParseSprintID(value)
	if err != nil {
		return "", fmt.Errorf("--sprint: %w", err)
	}
	return sprint, nil
}

func argumentError(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		return errHelpRequested
	}
	return err
}

func flagChanged(flags *flag.FlagSet, name string) bool {
	changed := false
	flags.Visit(func(visited *flag.Flag) {
		if visited.Name == name {
			changed = true
		}
	})
	return changed
}

func copyModels(models modelFlags) map[model.Role]string {
	if len(models) == 0 {
		return nil
	}
	result := make(map[model.Role]string, len(models))
	for role, name := range models {
		result[role] = name
	}
	return result
}
