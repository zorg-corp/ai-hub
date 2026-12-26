package orchestrator_test

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type marketplacePlugin struct {
	Name           string `json:"name"`
	Source         string `json:"source"`
	Description    string `json:"description"`
	Version        string `json:"version"`
	DefaultEnabled *bool  `json:"defaultEnabled"`
}

type projectSettings struct {
	EnabledPlugins map[string]bool   `json:"enabledPlugins"`
	SubagentModels map[string]string `json:"subagentModels"`
	Permissions    struct {
		Allow []string `json:"allow"`
	} `json:"permissions"`
}

func readMarketplacePlugins(t *testing.T, path string) map[string]marketplacePlugin {
	t.Helper()
	var manifest struct {
		Plugins []marketplacePlugin `json:"plugins"`
	}
	if err := json.Unmarshal([]byte(readDocFile(t, path)), &manifest); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	plugins := make(map[string]marketplacePlugin, len(manifest.Plugins))
	for _, plugin := range manifest.Plugins {
		plugins[plugin.Name] = plugin
	}
	return plugins
}

func readProjectSettings(t *testing.T, path string) projectSettings {
	t.Helper()
	var settings projectSettings
	if err := json.Unmarshal([]byte(readDocFile(t, path)), &settings); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return settings
}

func TestMarketplacesRegisterAnalyticsPlugins(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	plugins := []string{"memory", "sequential-thinking", "fetch", "analyst"}
	cases := []struct {
		name   string
		path   string
		cursor bool
	}{
		{name: "claude", path: ".claude-plugin/marketplace.json"},
		{name: "cursor", path: ".cursor-plugin/marketplace.json", cursor: true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			manifest := readMarketplacePlugins(t, filepath.Join(root, tc.path))
			for _, name := range plugins {
				plugin, ok := manifest[name]
				if !ok {
					t.Errorf("%s does not register plugin %q", tc.path, name)
					continue
				}
				if want := "./plugins/" + name; plugin.Source != want {
					t.Errorf("%s plugin %q source = %q, want %q", tc.path, name, plugin.Source, want)
				}
				if strings.TrimSpace(plugin.Description) == "" {
					t.Errorf("%s plugin %q has empty description", tc.path, name)
				}
				if tc.cursor && (plugin.DefaultEnabled == nil || *plugin.DefaultEnabled) {
					t.Errorf("%s plugin %q must declare defaultEnabled: false", tc.path, name)
				}
			}
		})
	}
}

func TestContext7VersionMatchesPluginManifests(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	const wantVersion = "1.0.2"

	manifests := []string{
		".claude-plugin/marketplace.json",
		".cursor-plugin/marketplace.json",
	}
	for _, path := range manifests {
		plugin, ok := readMarketplacePlugins(t, filepath.Join(root, path))["context7"]
		if !ok {
			t.Fatalf("%s does not register plugin context7", path)
		}
		if plugin.Version != wantVersion {
			t.Errorf("%s context7 version = %q, want %q", path, plugin.Version, wantVersion)
		}
	}

	pluginManifests := []string{
		"plugins/context7/.claude-plugin/plugin.json",
		"plugins/context7/.cursor-plugin/plugin.json",
	}
	for _, path := range pluginManifests {
		if got := readPluginManifestVersion(t, filepath.Join(root, path)); got != wantVersion {
			t.Errorf("%s version = %q, want %q", path, got, wantVersion)
		}
	}
}

func TestAIHubSettingsEnableAnalyticsPlugins(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	settings := readProjectSettings(t, filepath.Join(root, ".claude", "settings.json"))

	for _, plugin := range []string{"memory@ai-hub", "sequential-thinking@ai-hub", "fetch@ai-hub", "analyst@ai-hub"} {
		if !settings.EnabledPlugins[plugin] {
			t.Errorf(".claude/settings.json does not enable %q", plugin)
		}
	}
	if got := settings.SubagentModels["analyst:analyst"]; got != "opus" {
		t.Errorf("subagentModels[analyst:analyst] = %q, want opus", got)
	}
	for _, rule := range []string{
		"mcp__plugin_memory_memory__*",
		"mcp__plugin_sequential-thinking_sequential-thinking__*",
		"mcp__plugin_fetch_fetch__*",
	} {
		if !slices.Contains(settings.Permissions.Allow, rule) {
			t.Errorf(".claude/settings.json allow rules are missing %q", rule)
		}
	}
}

func TestProjectSkeletonSettingsIncludeAnalystAndMCPAllowRules(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	settings := readProjectSettings(t, filepath.Join(root, "project-skeleton", ".claude", "settings.json"))

	if got := settings.SubagentModels["analyst:analyst"]; got != "opus" {
		t.Errorf("subagentModels[analyst:analyst] = %q, want opus", got)
	}
	for _, rule := range []string{
		"mcp__plugin_memory_memory__*",
		"mcp__plugin_sequential-thinking_sequential-thinking__*",
		"mcp__plugin_fetch_fetch__*",
	} {
		if !slices.Contains(settings.Permissions.Allow, rule) {
			t.Errorf("project-skeleton settings allow rules are missing %q", rule)
		}
	}
}

func TestProjectSkeletonDocsDescribeGraphAnalyticsAndRoleIsolation(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	const mcpRoleLine = "MCP `memory`, `sequential-thinking` и `fetch` не подключаются к `coder`, `tester` и `reviewer`"
	for _, path := range []string{"project-skeleton/AGENTS.md", "project-skeleton/CLAUDE.md"} {
		content := readDocFile(t, filepath.Join(root, path))
		lower := strings.ToLower(content)
		for _, keyword := range []string{"workspace-paths.md", "граф знаний", "/analyst:", "read-only db mcp"} {
			if !strings.Contains(lower, strings.ToLower(keyword)) {
				t.Errorf("%s does not document %q", path, keyword)
			}
		}
		if !strings.Contains(content, mcpRoleLine) {
			t.Errorf("%s does not prohibit MCP for coder, tester and reviewer", path)
		}
	}
}

func TestMarketplaceValidationAndSyncPluginsPass(t *testing.T) {
	root := filepath.Dir(moduleRoot(t))
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skipf("claude CLI is not available, skipping marketplace and sync-plugins validation: %v", err)
	}
	cases := []struct {
		name string
		args []string
	}{
		{name: "claude-plugin-validate", args: []string{"claude", "plugin", "validate", "."}},
		{name: "sync-plugins", args: []string{"./bin/sync-plugins.sh"}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, tc.args[0], tc.args[1:]...)
			cmd.Dir = root
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s failed: %v\n%s", tc.name, err, output)
			}
		})
	}
}
