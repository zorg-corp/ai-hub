package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

const DefaultPath = ".claude/ai-runner.yaml"

var allowedModels = map[string]struct{}{
	"fable":  {},
	"haiku":  {},
	"opus":   {},
	"sonnet": {},
}

type fileConfig struct {
	ProjectID        *string           `yaml:"project_id"`
	BaseBranch       *string           `yaml:"base_branch"`
	SprintBranch     *string           `yaml:"sprint_branch"`
	MaxWorkers       *int              `yaml:"max_workers"`
	MaxAttempts      *int              `yaml:"max_attempts"`
	MaxMergeAttempts *int              `yaml:"max_merge_attempts"`
	Models           map[string]string `yaml:"models"`
	TimeoutsMin      map[string]int    `yaml:"timeouts_min"`
	Checks           [][]string        `yaml:"checks"`
	Git              *gitFileConfig    `yaml:"git"`
	Claude           *claudeFileConfig `yaml:"claude"`
	Plan             *planFileConfig   `yaml:"plan"`
	EnvAllowlist     []string          `yaml:"env_allowlist"`
}

type planFileConfig struct {
	Model         *string `yaml:"model"`
	TimeoutMin    *int    `yaml:"timeout_min"`
	MaxIterations *int    `yaml:"max_iterations"`
}

type gitFileConfig struct {
	AllowLocalCommits *bool `yaml:"allow_local_commits"`
	KeepTaskBranches  *bool `yaml:"keep_task_branches"`
}

type claudeFileConfig struct {
	ExtraArgs        []string `yaml:"extra_args"`
	AllowedTools     []string `yaml:"allowed_tools"`
	PermissionMode   *string  `yaml:"permission_mode"`
	StructuredOutput *bool    `yaml:"structured_output"`
}

func Default() model.Config {
	models := make(map[model.Role]string, len(model.Roles()))
	timeouts := make(map[model.Role]int, len(model.Roles()))
	for _, role := range model.Roles() {
		switch role {
		case model.RoleCoder, model.RoleTester:
			models[role] = "sonnet"
		default:
			models[role] = "opus"
		}
		switch role {
		case model.RoleCoder:
			timeouts[role] = 60
		case model.RoleTester:
			timeouts[role] = 30
		default:
			timeouts[role] = 20
		}
	}
	return model.Config{
		BaseBranch:       "main",
		SprintBranch:     "sprint/{sprint}",
		MaxWorkers:       3,
		MaxAttempts:      3,
		MaxMergeAttempts: 2,
		Models:           models,
		TimeoutsMin:      timeouts,
		Checks:           [][]string{},
		Git: model.GitConfig{
			AllowLocalCommits: true,
			KeepTaskBranches:  true,
		},
		Claude: model.ClaudeConfig{
			PermissionMode: "acceptEdits",
		},
		Plan: model.PlanConfig{
			Model:         "opus",
			TimeoutMin:    30,
			MaxIterations: 10,
		},
		EnvAllowlist: []string{"PATH", "HOME", "ANTHROPIC_API_KEY"},
	}
}

func Load(path string, overrides map[model.Role]string) (model.Config, error) {
	cfg := Default()
	if path == "" {
		path = DefaultPath
	}
	if err := applyFile(&cfg, path); err != nil {
		return model.Config{}, err
	}
	if err := applyModelOverrides(&cfg, overrides); err != nil {
		return model.Config{}, err
	}
	if err := Validate(cfg); err != nil {
		return model.Config{}, err
	}
	return cfg, nil
}

func Validate(cfg model.Config) error {
	if strings.TrimSpace(cfg.BaseBranch) == "" {
		return errors.New("config: base_branch must not be empty")
	}
	if strings.TrimSpace(cfg.SprintBranch) == "" {
		return errors.New("config: sprint_branch must not be empty")
	}
	if cfg.MaxWorkers < 1 {
		return fmt.Errorf("config: max_workers must be at least 1, got %d", cfg.MaxWorkers)
	}
	if cfg.MaxAttempts < 1 {
		return fmt.Errorf("config: max_attempts must be at least 1, got %d", cfg.MaxAttempts)
	}
	if cfg.MaxMergeAttempts < 1 {
		return fmt.Errorf("config: max_merge_attempts must be at least 1, got %d", cfg.MaxMergeAttempts)
	}
	if strings.TrimSpace(cfg.Claude.PermissionMode) == "" {
		return errors.New("config: claude.permission_mode must not be empty")
	}
	if err := validateModel(strings.TrimSpace(cfg.Plan.Model)); err != nil {
		return fmt.Errorf("config: plan.model: %w", err)
	}
	if cfg.Plan.TimeoutMin < 1 {
		return fmt.Errorf("config: plan.timeout_min must be positive, got %d", cfg.Plan.TimeoutMin)
	}
	if cfg.Plan.MaxIterations < 1 {
		return fmt.Errorf("config: plan.max_iterations must be at least 1, got %d", cfg.Plan.MaxIterations)
	}
	for role := range cfg.Models {
		if err := role.Validate(); err != nil {
			return fmt.Errorf("config: models: %w", err)
		}
	}
	for role := range cfg.TimeoutsMin {
		if err := role.Validate(); err != nil {
			return fmt.Errorf("config: timeouts_min: %w", err)
		}
	}
	for _, role := range model.Roles() {
		name, ok := cfg.Models[role]
		if !ok {
			return fmt.Errorf("config: missing model for role %s", role)
		}
		if err := validateModel(name); err != nil {
			return fmt.Errorf("config: model for role %s: %w", role, err)
		}
		timeout, ok := cfg.TimeoutsMin[role]
		if !ok {
			return fmt.Errorf("config: missing timeout for role %s", role)
		}
		if timeout < 1 {
			return fmt.Errorf("config: timeout for role %s must be positive, got %d", role, timeout)
		}
	}
	for index, check := range cfg.Checks {
		if len(check) == 0 {
			return fmt.Errorf("config: checks[%d] must not be empty", index)
		}
		if strings.TrimSpace(check[0]) == "" {
			return fmt.Errorf("config: checks[%d] command must not be empty", index)
		}
		for _, arg := range check {
			if strings.ContainsRune(arg, '\x00') {
				return fmt.Errorf("config: checks[%d] contains a null byte", index)
			}
		}
	}
	seen := make(map[string]struct{}, len(cfg.EnvAllowlist))
	for _, name := range cfg.EnvAllowlist {
		if name == "" {
			return errors.New("config: env_allowlist contains an empty name")
		}
		if strings.ContainsAny(name, "=\x00") {
			return fmt.Errorf("config: invalid env name %q", name)
		}
		if _, ok := seen[name]; ok {
			return fmt.Errorf("config: duplicate env name %q", name)
		}
		seen[name] = struct{}{}
	}
	return nil
}

func applyFile(cfg *model.Config, path string) error {
	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("open config %s: %w", path, err)
	}
	defer file.Close()

	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)

	var raw fileConfig
	if err := decoder.Decode(&raw); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("decode config %s: %w", path, err)
	}
	return raw.apply(cfg)
}

func (raw fileConfig) apply(cfg *model.Config) error {
	if raw.ProjectID != nil {
		cfg.ProjectID = *raw.ProjectID
	}
	if raw.BaseBranch != nil {
		cfg.BaseBranch = *raw.BaseBranch
	}
	if raw.SprintBranch != nil {
		cfg.SprintBranch = *raw.SprintBranch
	}
	if raw.MaxWorkers != nil {
		cfg.MaxWorkers = *raw.MaxWorkers
	}
	if raw.MaxAttempts != nil {
		cfg.MaxAttempts = *raw.MaxAttempts
	}
	if raw.MaxMergeAttempts != nil {
		cfg.MaxMergeAttempts = *raw.MaxMergeAttempts
	}
	if raw.Models != nil {
		for name, value := range raw.Models {
			role, err := model.ParseRole(name)
			if err != nil {
				return fmt.Errorf("config: models: %w", err)
			}
			if err := validateModel(value); err != nil {
				return fmt.Errorf("config: models: role %s: %w", role, err)
			}
			cfg.Models[role] = value
		}
	}
	if raw.TimeoutsMin != nil {
		for name, value := range raw.TimeoutsMin {
			role, err := model.ParseRole(name)
			if err != nil {
				return fmt.Errorf("config: timeouts_min: %w", err)
			}
			if value < 1 {
				return fmt.Errorf("config: timeouts_min: role %s must be positive, got %d", role, value)
			}
			cfg.TimeoutsMin[role] = value
		}
	}
	if raw.Checks != nil {
		cfg.Checks = cloneChecks(raw.Checks)
	}
	if raw.Git != nil {
		if raw.Git.AllowLocalCommits != nil {
			cfg.Git.AllowLocalCommits = *raw.Git.AllowLocalCommits
		}
		if raw.Git.KeepTaskBranches != nil {
			cfg.Git.KeepTaskBranches = *raw.Git.KeepTaskBranches
		}
	}
	if raw.Claude != nil {
		if raw.Claude.ExtraArgs != nil {
			cfg.Claude.ExtraArgs = cloneStrings(raw.Claude.ExtraArgs)
		}
		if raw.Claude.AllowedTools != nil {
			cfg.Claude.AllowedTools = cloneStrings(raw.Claude.AllowedTools)
		}
		if raw.Claude.PermissionMode != nil {
			cfg.Claude.PermissionMode = *raw.Claude.PermissionMode
		}
		if raw.Claude.StructuredOutput != nil {
			cfg.Claude.StructuredOutput = *raw.Claude.StructuredOutput
		}
	}
	if raw.Plan != nil {
		if raw.Plan.Model != nil {
			if err := validateModel(*raw.Plan.Model); err != nil {
				return fmt.Errorf("config: plan.model: %w", err)
			}
			cfg.Plan.Model = *raw.Plan.Model
		}
		if raw.Plan.TimeoutMin != nil {
			if *raw.Plan.TimeoutMin < 1 {
				return fmt.Errorf("config: plan.timeout_min must be positive, got %d", *raw.Plan.TimeoutMin)
			}
			cfg.Plan.TimeoutMin = *raw.Plan.TimeoutMin
		}
		if raw.Plan.MaxIterations != nil {
			if *raw.Plan.MaxIterations < 1 {
				return fmt.Errorf("config: plan.max_iterations must be at least 1, got %d", *raw.Plan.MaxIterations)
			}
			cfg.Plan.MaxIterations = *raw.Plan.MaxIterations
		}
	}
	if raw.EnvAllowlist != nil {
		cfg.EnvAllowlist = cloneStrings(raw.EnvAllowlist)
	}
	return nil
}

func applyModelOverrides(cfg *model.Config, overrides map[model.Role]string) error {
	if len(overrides) == 0 {
		return nil
	}
	roles := make([]model.Role, 0, len(overrides))
	for role := range overrides {
		roles = append(roles, role)
	}
	sort.Slice(roles, func(i, j int) bool {
		return roles[i] < roles[j]
	})
	for _, role := range roles {
		if err := role.Validate(); err != nil {
			return fmt.Errorf("config: model override: %w", err)
		}
		value := overrides[role]
		if err := validateModel(value); err != nil {
			return fmt.Errorf("config: model override for role %s: %w", role, err)
		}
		cfg.Models[role] = value
	}
	return nil
}

func validateModel(name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("model must not be empty")
	}
	if _, ok := allowedModels[name]; !ok {
		return fmt.Errorf("unknown model %q", name)
	}
	return nil
}

func cloneStrings(values []string) []string {
	result := make([]string, len(values))
	copy(result, values)
	return result
}

func cloneChecks(checks [][]string) [][]string {
	result := make([][]string, len(checks))
	for index, check := range checks {
		result[index] = cloneStrings(check)
	}
	return result
}
