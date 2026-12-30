package orchestrator_test

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInitProjectScriptSyntaxAndHelpCoverNewFlags(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	script := filepath.Join(root, "bin", "init-project.sh")

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	syntaxCheck := exec.CommandContext(ctx, "bash", "-n", script)
	syntaxCheck.Dir = root
	if output, err := syntaxCheck.CombinedOutput(); err != nil {
		t.Fatalf("bash -n bin/init-project.sh failed: %v\n%s", err, output)
	}

	output, code := runInitProjectScript(t, root, "--help")
	if code != 0 {
		t.Fatalf("init-project.sh --help exit code = %d, want 0\n%s", code, output)
	}
	for _, flag := range []string{"--devops", "--stack=ai-platform"} {
		if !strings.Contains(output, flag) {
			t.Errorf("init-project.sh --help does not mention %q\n%s", flag, output)
		}
	}
}

func TestInitProjectAiPlatformProfileEnablesStandalonePlugins(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	target := t.TempDir()

	output, code := runInitProjectScript(t, root, target, "--stack=ai-platform", "--local")
	if code != 0 {
		t.Fatalf("init-project.sh --stack=ai-platform --local exit code = %d, want 0\n%s", code, output)
	}

	settings := readProjectSettings(t, filepath.Join(target, ".claude", "settings.json"))
	for _, plugin := range []string{"devops@ai-hub", "ai-platform-stack@ai-hub"} {
		if !settings.EnabledPlugins[plugin] {
			t.Errorf("generated settings do not enable %q", plugin)
		}
	}
	wantModels := map[string]string{
		"devops:devops-engineer":                 "opus",
		"ai-platform-stack:ai-platform-engineer": "opus",
	}
	for agent, want := range wantModels {
		if got := settings.SubagentModels[agent]; got != want {
			t.Errorf("generated subagentModels[%s] = %q, want %q", agent, got, want)
		}
	}
}

func TestInitProjectDevopsFlagIsOrthogonalAndNotDuplicated(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))

	t.Run("go-stack-with-devops", func(t *testing.T) {
		t.Parallel()
		target := t.TempDir()
		output, code := runInitProjectScript(t, root, target, "--stack=go", "--devops", "--local")
		if code != 0 {
			t.Fatalf("init-project.sh --stack=go --devops exit code = %d, want 0\n%s", code, output)
		}
		settings := readProjectSettings(t, filepath.Join(target, ".claude", "settings.json"))
		if !settings.EnabledPlugins["devops@ai-hub"] {
			t.Error("--stack=go --devops does not enable devops@ai-hub")
		}
		if settings.EnabledPlugins["ai-platform-stack@ai-hub"] {
			t.Error("--stack=go --devops enables ai-platform-stack@ai-hub")
		}
	})

	cases := []struct {
		name string
		args []string
	}{
		{name: "repeated-devops-flag", args: []string{"--stack=go", "--devops", "--devops"}},
		{name: "ai-platform-with-devops-flag", args: []string{"--stack=ai-platform", "--devops"}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			target := t.TempDir()
			args := append([]string{target, "--local"}, tc.args...)
			output, code := runInitProjectScript(t, root, args...)
			if code != 0 {
				t.Fatalf("init-project.sh %s exit code = %d, want 0\n%s", strings.Join(tc.args, " "), code, output)
			}
			raw := readDocFile(t, filepath.Join(target, ".claude", "settings.json"))
			if count := strings.Count(raw, `"devops@ai-hub"`); count != 1 {
				t.Errorf("generated settings contain devops@ai-hub %d times, want 1\n%s", count, raw)
			}
		})
	}
}

func runInitProjectScript(t *testing.T, root string, args ...string) (string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	command := exec.CommandContext(ctx, "bash", append([]string{filepath.Join(root, "bin", "init-project.sh")}, args...)...)
	command.Dir = root
	command.Env = []string{
		"PATH=/usr/bin:/bin",
		"TMPDIR=" + t.TempDir(),
	}

	var combined bytes.Buffer
	command.Stdout = &combined
	command.Stderr = &combined
	err := command.Run()
	if err == nil {
		return combined.String(), 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return combined.String(), exitErr.ExitCode()
	}
	t.Fatalf("run init-project.sh: %v\n%s", err, combined.String())
	return "", -1
}
