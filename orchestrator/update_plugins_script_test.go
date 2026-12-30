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

const fakeClaudeRegistryBinary = `#!/usr/bin/env bash
set -euo pipefail

if [[ "${1-}" != "plugin" ]]; then
  echo "fake claude: unexpected arguments: $*" >&2
  exit 64
fi

command_name="${2-}"
plugin_id="${3-}"
response_dir="${FAKE_CLAUDE_RESPONSES:?}"
flow_log="${FAKE_CLAUDE_FLOW_LOG:?}"

emit() {
  local key="$1"
  local code=0
  if [[ -f "${response_dir}/${key}.exit" ]]; then
    code="$(cat "${response_dir}/${key}.exit")"
  fi
  if [[ -f "${response_dir}/${key}.json" ]]; then
    cat "${response_dir}/${key}.json"
  fi
  exit "$code"
}

case "$command_name" in
  list)
    printf 'list\n' >> "$flow_log"
    emit "list"
    ;;
  update)
    printf 'update %s\n' "$plugin_id" >> "$flow_log"
    printf '%s\n' "$plugin_id" >> "${FAKE_CLAUDE_LOG:?}"
    count_file="${response_dir}/${plugin_id}.update.count"
    count=0
    if [[ -f "$count_file" ]]; then
      count="$(cat "$count_file")"
    fi
    count=$((count + 1))
    printf '%s\n' "$count" > "$count_file"
    key="$plugin_id"
    if [[ -f "${response_dir}/${plugin_id}.update.${count}.json" || -f "${response_dir}/${plugin_id}.update.${count}.exit" ]]; then
      key="${plugin_id}.update.${count}"
    fi
    emit "$key"
    ;;
  install)
    printf 'install %s\n' "$plugin_id" >> "$flow_log"
    if [[ -f "${response_dir}/${plugin_id}.install.settings" ]]; then
      cat "${response_dir}/${plugin_id}.install.settings" > "${FAKE_CLAUDE_PROJECT:?}/.claude/settings.json"
    fi
    emit "${plugin_id}.install"
    ;;
  *)
    echo "fake claude: unexpected command: $*" >&2
    exit 64
    ;;
esac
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
	flow      string
}

func newUpdatePluginsHarness(t *testing.T) *updatePluginsHarness {
	t.Helper()
	return newUpdatePluginsHarnessWithFake(t, fakeClaudeBinary)
}

func newUpdatePluginsHarnessWithFake(t *testing.T, fakeBinary string) *updatePluginsHarness {
	t.Helper()
	root := t.TempDir()
	harness := &updatePluginsHarness{
		project:   filepath.Join(root, "project"),
		binDir:    filepath.Join(root, "bin"),
		toolDir:   filepath.Join(root, "tools"),
		responses: filepath.Join(root, "responses"),
		log:       filepath.Join(root, "calls.log"),
		flow:      filepath.Join(root, "flow.log"),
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
	if err := os.WriteFile(filepath.Join(harness.binDir, "claude"), []byte(fakeBinary), 0o755); err != nil {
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

func (h *updatePluginsHarness) writeListResponse(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(h.responses, "list.json"), []byte(body), 0o644); err != nil {
		t.Fatalf("write list response: %v", err)
	}
}

func (h *updatePluginsHarness) writeListFailure(t *testing.T, body string, code int) {
	t.Helper()
	h.writeListResponse(t, body)
	if err := os.WriteFile(filepath.Join(h.responses, "list.exit"), []byte(strconv.Itoa(code)+"\n"), 0o644); err != nil {
		t.Fatalf("write list exit code: %v", err)
	}
}

func (h *updatePluginsHarness) writeInstallResponse(t *testing.T, pluginID string, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(h.responses, pluginID+".install.json"), []byte(body), 0o644); err != nil {
		t.Fatalf("write install response for %s: %v", pluginID, err)
	}
}

func (h *updatePluginsHarness) writeInstallFailure(t *testing.T, pluginID string, body string, code int) {
	t.Helper()
	h.writeInstallResponse(t, pluginID, body)
	if err := os.WriteFile(filepath.Join(h.responses, pluginID+".install.exit"), []byte(strconv.Itoa(code)+"\n"), 0o644); err != nil {
		t.Fatalf("write install exit code for %s: %v", pluginID, err)
	}
}

func (h *updatePluginsHarness) writeInstallSettings(t *testing.T, pluginID string, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(h.responses, pluginID+".install.settings"), []byte(body), 0o644); err != nil {
		t.Fatalf("write install settings for %s: %v", pluginID, err)
	}
}

func (h *updatePluginsHarness) writeUpdateResponseAt(t *testing.T, pluginID string, call int, body string, code int) {
	t.Helper()
	prefix := filepath.Join(h.responses, pluginID+".update."+strconv.Itoa(call))
	if err := os.WriteFile(prefix+".json", []byte(body), 0o644); err != nil {
		t.Fatalf("write update response #%d for %s: %v", call, pluginID, err)
	}
	if err := os.WriteFile(prefix+".exit", []byte(strconv.Itoa(code)+"\n"), 0o644); err != nil {
		t.Fatalf("write update exit code #%d for %s: %v", call, pluginID, err)
	}
}

func (h *updatePluginsHarness) readSettings(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(h.project, ".claude", "settings.json"))
	if err != nil {
		t.Fatalf("read settings.json: %v", err)
	}
	return string(data)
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
		"FAKE_CLAUDE_FLOW_LOG=" + h.flow,
		"FAKE_CLAUDE_PROJECT=" + h.project,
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
		"FAKE_CLAUDE_FLOW_LOG=" + h.flow,
		"FAKE_CLAUDE_PROJECT=" + h.project,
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

func (h *updatePluginsHarness) flowCalls(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(h.flow)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		t.Fatalf("read flow log: %v", err)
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

func TestUpdatePluginsScriptInstallsMissingProjectRecord(t *testing.T) {
	t.Parallel()
	harness := newUpdatePluginsHarnessWithFake(t, fakeClaudeRegistryBinary)
	harness.writeSettings(t, "settings.json", `{"enabledPlugins":{"fresh@example":true}}`)
	harness.writeListResponse(t, `[{"id":"fresh@example","scope":"user","version":"3.0.0"}]`)
	harness.writeInstallResponse(t, "fresh@example", `{"command":"install","outcome":"ok","plugin":"fresh@example","pluginId":"fresh@example","scope":"project"}`)
	harness.writeResponse(t, "fresh@example", `{"pluginId":"fresh@example","outcome":"ok","updateOutcome":"up_to_date","oldVersion":"3.0.0","newVersion":"3.0.0"}`)
	original := harness.readSettings(t)

	stdout, stderr, code := harness.run(t, harness.binDir, harness.project)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0\nstderr:\n%s", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	if want := "[NEW] fresh@example 3.0.0\n"; stdout != want {
		t.Fatalf("stdout = %q, want %q", stdout, want)
	}
	want := []string{"list", "install fresh@example", "update fresh@example"}
	if flow := harness.flowCalls(t); !slices.Equal(flow, want) {
		t.Fatalf("call flow = %v, want %v", flow, want)
	}
	if calls := harness.calls(t); !slices.Equal(calls, []string{"fresh@example"}) {
		t.Fatalf("update calls = %v, want [fresh@example]", calls)
	}
	if current := harness.readSettings(t); current != original {
		t.Fatalf("settings.json = %q, want it restored to %q", current, original)
	}
	requireNoRestartHint(t, stdout)
}

func TestUpdatePluginsScriptReportsInstallErrorAndContinues(t *testing.T) {
	t.Parallel()
	harness := newUpdatePluginsHarnessWithFake(t, fakeClaudeRegistryBinary)
	harness.writeSettings(t, "settings.json", `{"enabledPlugins":{"broken@example":true,"ok@example":true}}`)
	harness.writeListResponse(t, "[]")
	harness.writeInstallFailure(t, "broken@example", `{"command":"install","outcome":"failed","plugin":"broken@example","message":"boom"}`, 1)
	harness.writeInstallResponse(t, "ok@example", `{"command":"install","outcome":"ok","plugin":"ok@example","pluginId":"ok@example","scope":"project"}`)
	harness.writeResponse(t, "ok@example", `{"pluginId":"ok@example","updateOutcome":"up_to_date","oldVersion":"1.0.0","newVersion":"1.0.0"}`)

	stdout, stderr, code := harness.run(t, harness.binDir, harness.project)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1\nstdout:\n%s", code, stdout)
	}
	if want := "[ERROR] broken@example: boom\n"; stderr != want {
		t.Fatalf("stderr = %q, want %q", stderr, want)
	}
	if want := "[NEW] ok@example 1.0.0\n"; stdout != want {
		t.Fatalf("stdout = %q, want %q", stdout, want)
	}
	want := []string{"list", "install broken@example", "install ok@example", "update ok@example"}
	if flow := harness.flowCalls(t); !slices.Equal(flow, want) {
		t.Fatalf("call flow = %v, want %v", flow, want)
	}
	requireNoRestartHint(t, stdout)
}

func TestUpdatePluginsScriptReportsInstallExitWithoutJSON(t *testing.T) {
	t.Parallel()
	harness := newUpdatePluginsHarnessWithFake(t, fakeClaudeRegistryBinary)
	harness.writeSettings(t, "settings.json", `{"enabledPlugins":{"broken@example":true}}`)
	harness.writeListResponse(t, "[]")
	harness.writeInstallFailure(t, "broken@example", "", 2)

	stdout, stderr, code := harness.run(t, harness.binDir, harness.project)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1\nstdout:\n%s", code, stdout)
	}
	if want := "[ERROR] broken@example: install command failed with exit code 2\n"; stderr != want {
		t.Fatalf("stderr = %q, want %q", stderr, want)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	want := []string{"list", "install broken@example"}
	if flow := harness.flowCalls(t); !slices.Equal(flow, want) {
		t.Fatalf("call flow = %v, want %v", flow, want)
	}
}

func TestUpdatePluginsScriptFallsBackWhenListUnavailable(t *testing.T) {
	t.Parallel()
	harness := newUpdatePluginsHarnessWithFake(t, fakeClaudeRegistryBinary)
	harness.writeSettings(t, "settings.json", `{"enabledPlugins":{"recovered@example":true}}`)
	harness.writeListFailure(t, `{"error":"list unavailable"}`, 1)
	harness.writeUpdateResponseAt(t, "recovered@example", 1, `{"pluginId":"recovered@example","outcome":"failed","failureCode":"not_installed","message":"Plugin \"recovered\" is not installed"}`, 1)
	harness.writeInstallResponse(t, "recovered@example", `{"command":"install","outcome":"ok","plugin":"recovered@example","pluginId":"recovered@example","scope":"project"}`)
	harness.writeResponse(t, "recovered@example", `{"pluginId":"recovered@example","updateOutcome":"up_to_date","oldVersion":"2.0.0","newVersion":"2.0.0"}`)

	stdout, stderr, code := harness.run(t, harness.binDir, harness.project)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0\nstderr:\n%s", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	if want := "[NEW] recovered@example 2.0.0\n"; stdout != want {
		t.Fatalf("stdout = %q, want %q", stdout, want)
	}
	want := []string{"list", "update recovered@example", "install recovered@example", "update recovered@example"}
	if flow := harness.flowCalls(t); !slices.Equal(flow, want) {
		t.Fatalf("call flow = %v, want %v", flow, want)
	}
	requireNoRestartHint(t, stdout)
}

func TestUpdatePluginsScriptRestoresSettingsAfterInstall(t *testing.T) {
	t.Parallel()

	t.Run("reformatted settings restored byte for byte", func(t *testing.T) {
		t.Parallel()
		harness := newUpdatePluginsHarnessWithFake(t, fakeClaudeRegistryBinary)
		original := `{"enabledPlugins":{"fresh@example":true},"permissions":{"allow":["Bash(ls:*)"]}}` + "\n"
		harness.writeSettings(t, "settings.json", original)
		harness.writeListResponse(t, "[]")
		harness.writeInstallSettings(t, "fresh@example", "{\n  \"permissions\": {\n    \"allow\": [\n      \"Bash(ls:*)\"\n    ]\n  },\n  \"enabledPlugins\": {\n    \"fresh@example\": true\n  }\n}\n")
		harness.writeInstallResponse(t, "fresh@example", `{"command":"install","outcome":"ok","plugin":"fresh@example","pluginId":"fresh@example","scope":"project"}`)
		harness.writeResponse(t, "fresh@example", `{"pluginId":"fresh@example","updateOutcome":"up_to_date","oldVersion":"1.0.0","newVersion":"1.0.0"}`)

		stdout, stderr, code := harness.run(t, harness.binDir, harness.project)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0\nstderr:\n%s", code, stderr)
		}
		if want := "[NEW] fresh@example 1.0.0\n"; stdout != want {
			t.Fatalf("stdout = %q, want %q", stdout, want)
		}
		if current := harness.readSettings(t); current != original {
			t.Fatalf("settings.json = %q, want %q", current, original)
		}
	})

	t.Run("semantically changed settings kept", func(t *testing.T) {
		t.Parallel()
		harness := newUpdatePluginsHarnessWithFake(t, fakeClaudeRegistryBinary)
		harness.writeSettings(t, "settings.json", `{"enabledPlugins":{"fresh@example":true}}`+"\n")
		harness.writeListResponse(t, "[]")
		changed := "{\n  \"enabledPlugins\": {\n    \"fresh@example\": true,\n    \"extra@example\": true\n  }\n}\n"
		harness.writeInstallSettings(t, "fresh@example", changed)
		harness.writeInstallResponse(t, "fresh@example", `{"command":"install","outcome":"ok","plugin":"fresh@example","pluginId":"fresh@example","scope":"project"}`)
		harness.writeResponse(t, "fresh@example", `{"pluginId":"fresh@example","updateOutcome":"up_to_date","oldVersion":"1.0.0","newVersion":"1.0.0"}`)

		_, stderr, code := harness.run(t, harness.binDir, harness.project)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0\nstderr:\n%s", code, stderr)
		}
		if current := harness.readSettings(t); current != changed {
			t.Fatalf("settings.json = %q, want the CLI version %q", current, changed)
		}
	})
}

func TestUpdatePluginsScriptSkipsInstallForRegisteredPlugins(t *testing.T) {
	t.Parallel()
	harness := newUpdatePluginsHarnessWithFake(t, fakeClaudeRegistryBinary)
	harness.writeSettings(t, "settings.json", `{"enabledPlugins":{"steady@example":true}}`)
	harness.writeListResponse(t, `[{"id":"steady@example","scope":"project","projectPath":"/elsewhere","version":"2.0.0"}]`)
	harness.writeResponse(t, "steady@example", `{"pluginId":"steady@example","updateOutcome":"up_to_date","oldVersion":"2.0.0","newVersion":"2.0.0"}`)
	original := harness.readSettings(t)

	firstStdout, firstStderr, firstCode := harness.run(t, harness.binDir, harness.project)
	if firstCode != 0 {
		t.Fatalf("first exit code = %d, want 0\nstderr:\n%s", firstCode, firstStderr)
	}
	if want := "[  ] steady@example 2.0.0\n"; firstStdout != want {
		t.Fatalf("first stdout = %q, want %q", firstStdout, want)
	}

	secondStdout, secondStderr, secondCode := harness.run(t, harness.binDir, harness.project)
	if secondCode != 0 {
		t.Fatalf("second exit code = %d, want 0\nstderr:\n%s", secondCode, secondStderr)
	}
	if secondStdout != firstStdout {
		t.Fatalf("second stdout = %q, want a byte-identical repeat of %q", secondStdout, firstStdout)
	}
	want := []string{"list", "update steady@example", "list", "update steady@example"}
	if flow := harness.flowCalls(t); !slices.Equal(flow, want) {
		t.Fatalf("call flow = %v, want %v", flow, want)
	}
	if current := harness.readSettings(t); current != original {
		t.Fatalf("settings.json = %q, want it untouched %q", current, original)
	}
	requireNoRestartHint(t, secondStdout)
}
