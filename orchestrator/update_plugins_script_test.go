package orchestrator_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const fakeClaudeBinary = `#!/usr/bin/env bash
set -euo pipefail

if [[ "${1-}" != "plugin" || "${2-}" != "update" ]]; then
  echo "fake claude: unexpected arguments: $*" >&2
  exit 64
fi

plugin_id="${3-}"
printf '%s\n' "$plugin_id" >> "${FAKE_CLAUDE_LOG:?}"
response_dir="${FAKE_CLAUDE_RESPONSES:?}"

code=0
if [[ -f "${response_dir}/${plugin_id}.exit" ]]; then
  code="$(cat "${response_dir}/${plugin_id}.exit")"
fi

if [[ -f "${response_dir}/${plugin_id}.json" ]]; then
  cat "${response_dir}/${plugin_id}.json"
fi

exit "$code"
`

const ptyRunner = `import os
import pty
import subprocess
import sys

script, project = sys.argv[1], sys.argv[2]

master, slave = pty.openpty()
process = subprocess.Popen([script, project], stdin=slave, stdout=slave, stderr=slave)
os.close(slave)

chunks = []
while True:
    try:
        data = os.read(master, 4096)
    except OSError:
        break
    if not data:
        break
    chunks.append(data)

code = process.wait()
os.close(master)
sys.stdout.buffer.write(b"".join(chunks))
sys.exit(code)
`

type updatePluginsHarness struct {
	project   string
	binDir    string
	toolDir   string
	responses string
	log       string
}

func newUpdatePluginsHarness(t *testing.T) *updatePluginsHarness {
	t.Helper()
	root := t.TempDir()
	harness := &updatePluginsHarness{
		project:   filepath.Join(root, "project"),
		binDir:    filepath.Join(root, "bin"),
		toolDir:   filepath.Join(root, "tools"),
		responses: filepath.Join(root, "responses"),
		log:       filepath.Join(root, "calls.log"),
	}
	for _, dir := range []string{filepath.Join(harness.project, ".claude"), harness.binDir, harness.toolDir, harness.responses} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("create %s: %v", dir, err)
		}
	}
	for _, tool := range []string{"env", "bash", "python3", "cat"} {
		target, err := exec.LookPath(tool)
		if err != nil {
			t.Fatalf("look up %s: %v", tool, err)
		}
		for _, dir := range []string{harness.binDir, harness.toolDir} {
			if err := os.Symlink(target, filepath.Join(dir, tool)); err != nil {
				t.Fatalf("link %s into %s: %v", tool, dir, err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(harness.binDir, "claude"), []byte(fakeClaudeBinary), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}
	return harness
}

func (h *updatePluginsHarness) writeSettings(t *testing.T, name string, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(h.project, ".claude", name), []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func (h *updatePluginsHarness) writeResponse(t *testing.T, pluginID string, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(h.responses, pluginID+".json"), []byte(body), 0o644); err != nil {
		t.Fatalf("write response for %s: %v", pluginID, err)
	}
}

func (h *updatePluginsHarness) writeFailureResponse(t *testing.T, pluginID string, body string, code int) {
	t.Helper()
	h.writeResponse(t, pluginID, body)
	if err := os.WriteFile(filepath.Join(h.responses, pluginID+".exit"), []byte(strconv.Itoa(code)+"\n"), 0o644); err != nil {
		t.Fatalf("write exit code for %s: %v", pluginID, err)
	}
}

func (h *updatePluginsHarness) run(t *testing.T, pathDir string, args ...string) (string, string, int) {
	t.Helper()
	script := filepath.Join(filepath.Dir(moduleRoot(t)), "bin", "update-plugins.sh")
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, script, args...)
	command.Env = []string{
		"PATH=" + pathDir,
		"FAKE_CLAUDE_LOG=" + h.log,
		"FAKE_CLAUDE_RESPONSES=" + h.responses,
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	if err == nil {
		return stdout.String(), stderr.String(), 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return stdout.String(), stderr.String(), exitErr.ExitCode()
	}
	t.Fatalf("run update-plugins.sh: %v\nstderr:\n%s", err, stderr.String())
	return "", "", -1
}

func (h *updatePluginsHarness) runTTY(t *testing.T, pathDir string, project string) (string, int) {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatalf("look up python3: %v", err)
	}
	script := filepath.Join(filepath.Dir(moduleRoot(t)), "bin", "update-plugins.sh")
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, python, "-c", ptyRunner, script, project)
	command.Env = []string{
		"PATH=" + pathDir,
		"FAKE_CLAUDE_LOG=" + h.log,
		"FAKE_CLAUDE_RESPONSES=" + h.responses,
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err = command.Run()
	if err == nil {
		return stdout.String(), 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return stdout.String(), exitErr.ExitCode()
	}
	t.Fatalf("run update-plugins.sh under pty: %v\nstderr:\n%s", err, stderr.String())
	return "", -1
}

func (h *updatePluginsHarness) calls(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(h.log)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		t.Fatalf("read calls log: %v", err)
	}
	trimmed := strings.TrimSuffix(string(data), "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

func requireNoRestartHint(t *testing.T, stdout string) {
	t.Helper()
	lowered := strings.ToLower(stdout)
	if strings.Contains(lowered, "restart") || strings.Contains(lowered, "перезапуст") {
		t.Fatalf("stdout contains a session restart hint:\n%s", stdout)
	}
}

func requireSingleDiagnostic(t *testing.T, stderr string) {
	t.Helper()
	trimmed := strings.TrimSuffix(stderr, "\n")
	lines := strings.Split(trimmed, "\n")
	if len(lines) != 1 {
		t.Fatalf("stderr diagnostics = %d lines, want exactly 1:\n%s", len(lines), stderr)
	}
	if !strings.HasPrefix(lines[0], "Error:") {
		t.Fatalf("stderr diagnostic = %q, want an Error: line", lines[0])
	}
}

func TestUpdatePluginsScriptMergesEnabledPlugins(t *testing.T) {
	t.Parallel()
	harness := newUpdatePluginsHarness(t)
	harness.writeSettings(t, "settings.json", `{"enabledPlugins":{"updated@example":true,"toggled@example":true,"disabled@example":false}}`)
	harness.writeSettings(t, "settings.local.json", `{"enabledPlugins":{"toggled@example":false,"local-only@example":true}}`)
	harness.writeResponse(t, "updated@example", `{"pluginId":"updated@example","updateOutcome":"updated","oldVersion":"1.0.0","newVersion":"1.1.0"}`)
	harness.writeResponse(t, "local-only@example", `{"pluginId":"local-only@example","updateOutcome":"up_to_date","oldVersion":"2.0.0","newVersion":"2.0.0"}`)

	stdout, stderr, code := harness.run(t, harness.binDir, harness.project)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0\nstderr:\n%s", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	want := "[OK] updated@example 1.0.0 -> 1.1.0\n[  ] local-only@example 2.0.0\n"
	if stdout != want {
		t.Fatalf("stdout = %q, want %q", stdout, want)
	}
	if calls := harness.calls(t); !slices.Equal(calls, []string{"updated@example", "local-only@example"}) {
		t.Fatalf("update calls = %v, want [updated@example local-only@example]", calls)
	}
	requireNoRestartHint(t, stdout)
}

func TestUpdatePluginsScriptKeepsUpToDateOutputIdempotent(t *testing.T) {
	t.Parallel()
	harness := newUpdatePluginsHarness(t)
	harness.writeSettings(t, "settings.json", `{"enabledPlugins":{"steady@example":true}}`)
	harness.writeResponse(t, "steady@example", `{"pluginId":"steady@example","updateOutcome":"up_to_date","oldVersion":"2.0.0","newVersion":"2.0.0"}`)

	firstStdout, firstStderr, firstCode := harness.run(t, harness.binDir, harness.project)
	if firstCode != 0 {
		t.Fatalf("first exit code = %d, want 0\nstderr:\n%s", firstCode, firstStderr)
	}
	if firstStderr != "" {
		t.Fatalf("first stderr = %q, want empty", firstStderr)
	}
	want := "[  ] steady@example 2.0.0\n"
	if firstStdout != want {
		t.Fatalf("first stdout = %q, want %q", firstStdout, want)
	}

	secondStdout, secondStderr, secondCode := harness.run(t, harness.binDir, harness.project)
	if secondCode != 0 {
		t.Fatalf("second exit code = %d, want 0\nstderr:\n%s", secondCode, secondStderr)
	}
	if secondStderr != "" {
		t.Fatalf("second stderr = %q, want empty", secondStderr)
	}
	if secondStdout != firstStdout {
		t.Fatalf("second stdout = %q, want a byte-identical repeat of %q", secondStdout, firstStdout)
	}
	if calls := harness.calls(t); !slices.Equal(calls, []string{"steady@example", "steady@example"}) {
		t.Fatalf("update calls = %v, want two calls for steady@example", calls)
	}
	requireNoRestartHint(t, secondStdout)
}

func TestUpdatePluginsScriptReportsPluginErrorAndContinues(t *testing.T) {
	t.Parallel()
	harness := newUpdatePluginsHarness(t)
	harness.writeSettings(t, "settings.json", `{"enabledPlugins":{"broken@example":true,"ok@example":true}}`)
	harness.writeFailureResponse(t, "broken@example", `{"pluginId":"broken@example","outcome":"failed","message":"boom"}`, 1)
	harness.writeResponse(t, "ok@example", `{"pluginId":"ok@example","updateOutcome":"up_to_date","oldVersion":"1.0.0","newVersion":"1.0.0"}`)

	stdout, stderr, code := harness.run(t, harness.binDir, harness.project)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1\nstdout:\n%s", code, stdout)
	}
	if want := "[ERROR] broken@example: boom\n"; stderr != want {
		t.Fatalf("stderr = %q, want %q", stderr, want)
	}
	if want := "[  ] ok@example 1.0.0\n"; stdout != want {
		t.Fatalf("stdout = %q, want %q", stdout, want)
	}
	requireNoRestartHint(t, stdout)
}

func TestUpdatePluginsScriptPaintsStatusTokensUnderTTY(t *testing.T) {
	t.Parallel()
	harness := newUpdatePluginsHarness(t)
	harness.writeSettings(t, "settings.json", `{"enabledPlugins":{"updated@example":true,"steady@example":true,"broken@example":true}}`)
	harness.writeResponse(t, "updated@example", `{"pluginId":"updated@example","updateOutcome":"updated","oldVersion":"1.0.0","newVersion":"1.1.0"}`)
	harness.writeResponse(t, "steady@example", `{"pluginId":"steady@example","updateOutcome":"up_to_date","oldVersion":"2.0.0","newVersion":"2.0.0"}`)
	harness.writeFailureResponse(t, "broken@example", `{"pluginId":"broken@example","outcome":"failed","message":"boom"}`, 1)

	output, code := harness.runTTY(t, harness.binDir, harness.project)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1\noutput:\n%s", code, output)
	}
	if want := "\033[0;32m[OK]\033[0m updated@example 1.0.0 -> 1.1.0"; !strings.Contains(output, want) {
		t.Fatalf("output = %q, want it to contain %q", output, want)
	}
	if want := "\033[0;31m[ERROR]\033[0m broken@example: boom"; !strings.Contains(output, want) {
		t.Fatalf("output = %q, want it to contain %q", output, want)
	}
	if want := "[  ] steady@example 2.0.0"; !strings.Contains(output, want) {
		t.Fatalf("output = %q, want it to contain %q", output, want)
	}
	for _, colored := range []string{"\033[0;32m[  ]", "\033[0;31m[  ]"} {
		if strings.Contains(output, colored) {
			t.Fatalf("output = %q, want [  ] without color, found %q", output, colored)
		}
	}
}

func TestUpdatePluginsScriptPreconditions(t *testing.T) {
	t.Parallel()

	t.Run("missing settings", func(t *testing.T) {
		harness := newUpdatePluginsHarness(t)
		stdout, stderr, code := harness.run(t, harness.binDir, harness.project)
		if code != 1 {
			t.Fatalf("exit code = %d, want 1\nstderr:\n%s", code, stderr)
		}
		if stdout != "" {
			t.Fatalf("stdout = %q, want empty", stdout)
		}
		requireSingleDiagnostic(t, stderr)
	})

	t.Run("missing claude", func(t *testing.T) {
		harness := newUpdatePluginsHarness(t)
		harness.writeSettings(t, "settings.json", `{"enabledPlugins":{"steady@example":true}}`)
		stdout, stderr, code := harness.run(t, harness.toolDir, harness.project)
		if code != 1 {
			t.Fatalf("exit code = %d, want 1\nstderr:\n%s", code, stderr)
		}
		if stdout != "" {
			t.Fatalf("stdout = %q, want empty", stdout)
		}
		requireSingleDiagnostic(t, stderr)
	})

	t.Run("unknown argument", func(t *testing.T) {
		harness := newUpdatePluginsHarness(t)
		harness.writeSettings(t, "settings.json", `{"enabledPlugins":{"steady@example":true}}`)
		stdout, stderr, code := harness.run(t, harness.binDir, "--bogus")
		if code != 2 {
			t.Fatalf("exit code = %d, want 2\nstderr:\n%s", code, stderr)
		}
		if stdout != "" {
			t.Fatalf("stdout = %q, want empty", stdout)
		}
		requireSingleDiagnostic(t, stderr)
	})
}
