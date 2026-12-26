package orchestrator_test

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func compareManifestVersions(plugin, claudeVersion, cursorVersion string) error {
	if claudeVersion == "" || cursorVersion == "" {
		return fmt.Errorf("%s manifests declare empty versions: claude=%q cursor=%q", plugin, claudeVersion, cursorVersion)
	}
	if claudeVersion != cursorVersion {
		return fmt.Errorf("%s manifest versions differ: claude=%q cursor=%q", plugin, claudeVersion, cursorVersion)
	}
	return nil
}

func validateMCPConfig(data []byte) error {
	var config struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	if config.MCPServers == nil {
		return fmt.Errorf("missing top-level mcpServers object")
	}
	return nil
}

func hookScriptHasExecPermission(mode fs.FileMode) bool {
	return mode.Perm()&0o111 != 0
}

func pluginDirectories(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, "plugins"))
	if err != nil {
		t.Fatalf("read plugins dir: %v", err)
	}
	plugins := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			plugins = append(plugins, entry.Name())
		}
	}
	if len(plugins) == 0 {
		t.Fatal("no plugin directories were found")
	}
	return plugins
}

func TestPluginManifestVersionPairsMatch(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	for _, plugin := range pluginDirectories(t, root) {
		plugin := plugin
		t.Run(plugin, func(t *testing.T) {
			t.Parallel()
			claudeVersion := readPluginManifestVersion(t, filepath.Join(root, "plugins", plugin, ".claude-plugin", "plugin.json"))
			cursorVersion := readPluginManifestVersion(t, filepath.Join(root, "plugins", plugin, ".cursor-plugin", "plugin.json"))
			if err := compareManifestVersions(plugin, claudeVersion, cursorVersion); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestCompareManifestVersionsRejectsSyntheticMismatch(t *testing.T) {
	t.Parallel()
	if err := compareManifestVersions("synthetic", "1.0.0", "1.0.1"); err == nil {
		t.Fatal("compareManifestVersions accepted differing versions")
	}
	if err := compareManifestVersions("synthetic", "", "1.0.0"); err == nil {
		t.Fatal("compareManifestVersions accepted an empty version")
	}
	if err := compareManifestVersions("synthetic", "1.0.0", "1.0.0"); err != nil {
		t.Fatalf("compareManifestVersions rejected equal versions: %v", err)
	}
}

func TestPluginMCPConfigsAreValid(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	checked := 0
	for _, plugin := range pluginDirectories(t, root) {
		path := filepath.Join(root, "plugins", plugin, ".mcp.json")
		if _, err := os.Stat(path); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			t.Fatalf("stat %s: %v", path, err)
		}
		checked++
		t.Run(plugin, func(t *testing.T) {
			t.Parallel()
			if err := validateMCPConfig([]byte(readDocFile(t, path))); err != nil {
				t.Errorf("%s: %v", path, err)
			}
		})
	}
	if checked == 0 {
		t.Fatal("no plugin .mcp.json files were found")
	}
}

func TestValidateMCPConfigRejectsSyntheticInvalidInput(t *testing.T) {
	t.Parallel()
	if err := validateMCPConfig([]byte(`{"mcpServers": {`)); err == nil {
		t.Fatal("validateMCPConfig accepted corrupt JSON")
	}
	if err := validateMCPConfig([]byte(`{"servers": {}}`)); err == nil {
		t.Fatal("validateMCPConfig accepted a config without top-level mcpServers")
	}
	if err := validateMCPConfig([]byte(`{"mcpServers": {}}`)); err != nil {
		t.Fatalf("validateMCPConfig rejected a valid config: %v", err)
	}
}

func TestPluginHookScriptsAreExecutable(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	var scripts []string
	for _, pattern := range []string{"*.sh", "*.py"} {
		found, err := filepath.Glob(filepath.Join(root, "plugins", "*", "hooks", pattern))
		if err != nil {
			t.Fatalf("glob %s: %v", pattern, err)
		}
		scripts = append(scripts, found...)
	}
	if len(scripts) == 0 {
		t.Fatal("no plugin hook scripts were found")
	}
	for _, script := range scripts {
		script := script
		t.Run(filepath.Base(script), func(t *testing.T) {
			t.Parallel()
			info, err := os.Stat(script)
			if err != nil {
				t.Fatalf("stat %s: %v", script, err)
			}
			if !hookScriptHasExecPermission(info.Mode()) {
				t.Errorf("%s is missing +x permission", script)
			}
		})
	}
}

func TestHookScriptExecPermissionRejectsSyntheticNonExecutable(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	script := filepath.Join(dir, "hook.sh")
	if err := os.WriteFile(script, []byte("#!/usr/bin/env bash\n"), 0o644); err != nil {
		t.Fatalf("write %s: %v", script, err)
	}
	info, err := os.Stat(script)
	if err != nil {
		t.Fatalf("stat %s: %v", script, err)
	}
	if hookScriptHasExecPermission(info.Mode()) {
		t.Fatal("hookScriptHasExecPermission accepted a non-executable hook")
	}
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatalf("chmod %s: %v", script, err)
	}
	info, err = os.Stat(script)
	if err != nil {
		t.Fatalf("stat %s: %v", script, err)
	}
	if !hookScriptHasExecPermission(info.Mode()) {
		t.Fatal("hookScriptHasExecPermission rejected an executable hook")
	}
}
