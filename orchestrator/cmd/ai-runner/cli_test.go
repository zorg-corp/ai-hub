package main

import (
	"bytes"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

func TestParseRunArgs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		args      []string
		want      runOptions
		wantError string
	}{
		{
			name: "minimal",
			args: []string{"--sprint=sprint-01"},
			want: runOptions{Sprint: "sprint-01"},
		},
		{
			name: "all flags",
			args: []string{
				"--sprint", "sprint-02",
				"--max-workers=5",
				"--config=/tmp/ai-runner.yaml",
				"--workspace=/tmp/workspace",
				"--model", "coder=opus",
				"--model=tester=haiku",
				"--dry-run",
			},
			want: runOptions{
				Sprint:        "sprint-02",
				MaxWorkers:    5,
				MaxWorkersSet: true,
				ConfigPath:    "/tmp/ai-runner.yaml",
				Workspace:     "/tmp/workspace",
				Models: map[model.Role]string{
					model.RoleCoder:  "opus",
					model.RoleTester: "haiku",
				},
				DryRun: true,
			},
		},
		{
			name: "model override wins for repeated role",
			args: []string{"--sprint=sprint-01", "--model", "reviewer=sonnet", "--model", "reviewer=opus"},
			want: runOptions{
				Sprint: "sprint-01",
				Models: map[model.Role]string{model.RoleReviewer: "opus"},
			},
		},
		{
			name:      "missing sprint",
			args:      []string{},
			wantError: "--sprint is required",
		},
		{
			name:      "invalid sprint",
			args:      []string{"--sprint=sprint-1"},
			wantError: "invalid sprint id",
		},
		{
			name:      "unknown flag",
			args:      []string{"--sprint=sprint-01", "--unknown=1"},
			wantError: "flag provided but not defined",
		},
		{
			name:      "unexpected positional argument",
			args:      []string{"--sprint=sprint-01", "extra"},
			wantError: "unexpected arguments",
		},
		{
			name:      "zero max workers",
			args:      []string{"--sprint=sprint-01", "--max-workers=0"},
			wantError: "--max-workers must be at least 1",
		},
		{
			name:      "non numeric max workers",
			args:      []string{"--sprint=sprint-01", "--max-workers=many"},
			wantError: "invalid value",
		},
		{
			name:      "model without value",
			args:      []string{"--sprint=sprint-01", "--model", "coder"},
			wantError: "expected <role>=<name>",
		},
		{
			name:      "model with unknown role",
			args:      []string{"--sprint=sprint-01", "--model", "architect=opus"},
			wantError: "invalid role",
		},
		{
			name:      "model with empty name",
			args:      []string{"--sprint=sprint-01", "--model", "coder="},
			wantError: "must not be empty",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseRunArgs(tc.args)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("error = %v, want substring %q", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("options = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestParseDaemonArgs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		args      []string
		want      daemonOptions
		wantError string
	}{
		{
			name: "minimal",
			args: []string{"--sprint=sprint-01"},
			want: daemonOptions{Sprint: "sprint-01", Interval: 30 * time.Second},
		},
		{
			name: "all flags",
			args: []string{
				"--sprint=sprint-02",
				"--interval=250ms",
				"--max-workers=2",
				"--config=  /tmp/ai-runner.yaml  ",
				"--workspace=  /tmp/workspace  ",
			},
			want: daemonOptions{
				Sprint:        "sprint-02",
				Interval:      250 * time.Millisecond,
				MaxWorkers:    2,
				MaxWorkersSet: true,
				ConfigPath:    "/tmp/ai-runner.yaml",
				Workspace:     "/tmp/workspace",
			},
		},
		{
			name:      "missing sprint",
			args:      []string{"--interval=1s"},
			wantError: "--sprint is required",
		},
		{
			name:      "invalid sprint",
			args:      []string{"--sprint=demo"},
			wantError: "invalid sprint id",
		},
		{
			name:      "invalid interval",
			args:      []string{"--sprint=sprint-01", "--interval=soon"},
			wantError: "invalid value",
		},
		{
			name:      "zero interval",
			args:      []string{"--sprint=sprint-01", "--interval=0s"},
			wantError: "--interval must be positive",
		},
		{
			name:      "unknown flag",
			args:      []string{"--sprint=sprint-01", "--model=coder=opus"},
			wantError: "flag provided but not defined",
		},
		{
			name:      "zero max workers",
			args:      []string{"--sprint=sprint-01", "--max-workers=0"},
			wantError: "--max-workers must be at least 1",
		},
		{
			name:      "unexpected positional argument",
			args:      []string{"--sprint=sprint-01", "extra"},
			wantError: "unexpected arguments",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseDaemonArgs(tc.args)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("error = %v, want substring %q", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("options = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestPrintDaemonUsageListsConfigAndWorkspace(t *testing.T) {
	t.Parallel()
	var buffer bytes.Buffer
	printDaemonUsage(&buffer)
	output := buffer.String()
	for _, name := range []string{"--config=", "--workspace="} {
		if !strings.Contains(output, name) {
			t.Fatalf("daemon usage does not list %s:\n%s", name, output)
		}
	}
}

func TestRunExitCodes(t *testing.T) {
	t.Setenv("AI_WORKSPACE_ROOT", "")
	missingWorkspace := filepath.Join(t.TempDir(), "missing")
	dryRunWorkspace := t.TempDir()
	cases := []struct {
		name string
		args []string
		want int
	}{
		{name: "no command", args: nil, want: exitUsage},
		{name: "unknown command", args: []string{"bogus"}, want: exitUsage},
		{name: "version", args: []string{"version"}, want: exitOK},
		{name: "version extra arguments", args: []string{"version", "extra"}, want: exitUsage},
		{name: "help", args: []string{"help"}, want: exitOK},
		{name: "run help", args: []string{"run", "--help"}, want: exitOK},
		{name: "daemon help", args: []string{"daemon", "-h"}, want: exitOK},
		{name: "run missing sprint", args: []string{"run"}, want: exitUsage},
		{name: "run unknown flag", args: []string{"run", "--sprint=sprint-01", "--unknown"}, want: exitUsage},
		{name: "run invalid sprint", args: []string{"run", "--sprint=demo"}, want: exitUsage},
		{name: "run invalid model", args: []string{"run", "--sprint=sprint-01", "--model", "coder=unknown"}, want: exitUsage},
		{name: "run missing workspace", args: []string{"run", "--sprint=sprint-01", "--workspace=" + missingWorkspace}, want: exitUsage},
		{name: "run dry run", args: []string{"run", "--sprint=sprint-01", "--workspace=" + dryRunWorkspace, "--dry-run"}, want: exitOK},
		{name: "daemon missing sprint", args: []string{"daemon"}, want: exitUsage},
		{name: "daemon invalid interval", args: []string{"daemon", "--sprint=sprint-01", "--interval=soon"}, want: exitUsage},
		{name: "daemon unknown flag", args: []string{"daemon", "--sprint=sprint-01", "--bogus"}, want: exitUsage},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if got := run(t.Context(), tc.args, io.Discard, io.Discard); got != tc.want {
				t.Fatalf("exit code = %d, want %d", got, tc.want)
			}
		})
	}
}
