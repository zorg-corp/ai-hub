package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/config"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

func TestLoadDefaults(t *testing.T) {
	t.Parallel()
	cfg, err := config.Load(filepath.Join(t.TempDir(), "missing.yaml"), nil)
	if err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	if cfg.ProjectID != "" {
		t.Fatalf("project id = %q, want empty", cfg.ProjectID)
	}
	if cfg.BaseBranch != "main" {
		t.Fatalf("base branch = %q, want main", cfg.BaseBranch)
	}
	if cfg.SprintBranch != "sprint/{sprint}" {
		t.Fatalf("sprint branch = %q", cfg.SprintBranch)
	}
	if cfg.MaxWorkers != 3 || cfg.MaxAttempts != 3 || cfg.MaxMergeAttempts != 2 {
		t.Fatalf("unexpected limits: workers=%d attempts=%d merge=%d", cfg.MaxWorkers, cfg.MaxAttempts, cfg.MaxMergeAttempts)
	}
	wantModels := map[model.Role]string{
		model.RoleCoder:            "sonnet",
		model.RoleTester:           "sonnet",
		model.RoleReviewer:         "opus",
		model.RoleSecurityReviewer: "opus",
	}
	for role, want := range wantModels {
		if got := cfg.Models[role]; got != want {
			t.Fatalf("model for %s = %q, want %q", role, got, want)
		}
	}
	if !cfg.Git.AllowLocalCommits {
		t.Fatal("git.allow_local_commits must default to true")
	}
	if cfg.Claude.PermissionMode != "acceptEdits" {
		t.Fatalf("permission mode = %q", cfg.Claude.PermissionMode)
	}
	if len(cfg.Checks) != 0 {
		t.Fatalf("checks = %v, want empty", cfg.Checks)
	}
	if !slices.Equal(cfg.EnvAllowlist, []string{"PATH", "HOME", "ANTHROPIC_API_KEY"}) {
		t.Fatalf("env allowlist = %v", cfg.EnvAllowlist)
	}
}

func TestLoadEmptyFileUsesDefaults(t *testing.T) {
	t.Parallel()
	cfg, err := config.Load(writeConfig(t, ""), nil)
	if err != nil {
		t.Fatalf("load empty config: %v", err)
	}
	if cfg.MaxWorkers != 3 || cfg.BaseBranch != "main" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadAppliesFileOverrides(t *testing.T) {
	t.Parallel()
	content := `project_id: sample
base_branch: develop
sprint_branch: "integration/{sprint}"
max_workers: 5
max_attempts: 4
max_merge_attempts: 6
models:
  coder: haiku
timeouts_min:
  tester: 45
checks:
  - ["go", "vet", "./..."]
  - ["go", "test", "./..."]
git:
  allow_local_commits: false
claude:
  permission_mode: plan
  extra_args: ["--verbose"]
  structured_output: true
env_allowlist: ["PATH", "AI_WORKSPACE_ROOT"]
`
	cfg, err := config.Load(writeConfig(t, content), nil)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.ProjectID != "sample" || cfg.BaseBranch != "develop" || cfg.SprintBranch != "integration/{sprint}" {
		t.Fatalf("unexpected project settings: %+v", cfg)
	}
	if cfg.MaxWorkers != 5 || cfg.MaxAttempts != 4 || cfg.MaxMergeAttempts != 6 {
		t.Fatalf("unexpected limits: %d %d %d", cfg.MaxWorkers, cfg.MaxAttempts, cfg.MaxMergeAttempts)
	}
	if cfg.Models[model.RoleCoder] != "haiku" {
		t.Fatalf("coder model = %q", cfg.Models[model.RoleCoder])
	}
	if cfg.Models[model.RoleTester] != "sonnet" {
		t.Fatalf("tester model must keep default, got %q", cfg.Models[model.RoleTester])
	}
	if cfg.TimeoutsMin[model.RoleTester] != 45 || cfg.TimeoutsMin[model.RoleCoder] != 60 {
		t.Fatalf("unexpected timeouts: %v", cfg.TimeoutsMin)
	}
	if len(cfg.Checks) != 2 || !slices.Equal(cfg.Checks[1], []string{"go", "test", "./..."}) {
		t.Fatalf("unexpected checks: %v", cfg.Checks)
	}
	if cfg.Git.AllowLocalCommits {
		t.Fatal("git.allow_local_commits must be overridden to false")
	}
	if cfg.Claude.PermissionMode != "plan" || !cfg.Claude.StructuredOutput {
		t.Fatalf("unexpected claude config: %+v", cfg.Claude)
	}
	if !slices.Equal(cfg.EnvAllowlist, []string{"PATH", "AI_WORKSPACE_ROOT"}) {
		t.Fatalf("env allowlist = %v", cfg.EnvAllowlist)
	}
}

func TestLoadModelOverridesTakePrecedence(t *testing.T) {
	t.Parallel()
	cfg, err := config.Load(writeConfig(t, "models:\n  coder: sonnet\n"), map[model.Role]string{
		model.RoleCoder:  "opus",
		model.RoleTester: "haiku",
	})
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Models[model.RoleCoder] != "opus" {
		t.Fatalf("coder model = %q, want opus", cfg.Models[model.RoleCoder])
	}
	if cfg.Models[model.RoleTester] != "haiku" {
		t.Fatalf("tester model = %q, want haiku", cfg.Models[model.RoleTester])
	}
	if cfg.Models[model.RoleReviewer] != "opus" {
		t.Fatalf("reviewer model = %q", cfg.Models[model.RoleReviewer])
	}
}

func TestLoadErrors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		content   string
		overrides map[model.Role]string
		want      string
	}{
		{name: "unknown top level key", content: "unknown_key: true\n", want: "unknown_key"},
		{name: "unknown nested key", content: "git:\n  unknown: true\n", want: "unknown"},
		{name: "unknown role in models", content: "models:\n  architect: sonnet\n", want: "invalid role"},
		{name: "unknown model", content: "models:\n  coder: unknown\n", want: "unknown model"},
		{name: "zero max workers", content: "max_workers: 0\n", want: "max_workers"},
		{name: "negative max workers", content: "max_workers: -2\n", want: "max_workers"},
		{name: "zero max attempts", content: "max_attempts: 0\n", want: "max_attempts"},
		{name: "unknown timeout role", content: "timeouts_min:\n  architect: 10\n", want: "invalid role"},
		{name: "invalid env name", content: "env_allowlist: [\"PATH=bad\"]\n", want: "env"},
		{name: "duplicate env name", content: "env_allowlist: [\"PATH\", \"PATH\"]\n", want: "duplicate"},
		{name: "empty check", content: "checks:\n  - []\n", want: "checks"},
		{name: "unknown override role", overrides: map[model.Role]string{model.Role("architect"): "sonnet"}, want: "invalid role"},
		{name: "unknown override model", overrides: map[model.Role]string{model.RoleCoder: "unknown"}, want: "unknown model"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "ai-runner.yaml")
			if tc.content != "" {
				if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
					t.Fatalf("write config: %v", err)
				}
			}
			if _, err := config.Load(path, tc.overrides); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ai-runner.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}
