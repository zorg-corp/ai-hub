package orchestrator_test

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const barePluginRootMarker = "${CLAUDE_PLUGIN_ROOT}"
const cursorPluginRootMarker = "CURSOR_PLUGIN_ROOT"

var pluginHeadingPattern = regexp.MustCompile("^###\\s+(\\d+)\\.\\s+`([^`]+)`")

type pluginManifest struct {
	Description string `json:"description"`
	Version     string `json:"version"`
}

func readPluginManifestDescription(t *testing.T, path string) string {
	t.Helper()
	var manifest pluginManifest
	if err := json.Unmarshal([]byte(readDocFile(t, path)), &manifest); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return manifest.Description
}

func instructionFallbackViolations(content string) []string {
	var violations []string
	for number, line := range strings.Split(content, "\n") {
		if strings.Contains(line, barePluginRootMarker) {
			violations = append(violations, fmt.Sprintf("line %d: %s", number+1, strings.TrimSpace(line)))
		}
	}
	return violations
}

func hooksCursorRootViolations(content string) []string {
	var violations []string
	for number, line := range strings.Split(content, "\n") {
		if strings.Contains(line, cursorPluginRootMarker) {
			violations = append(violations, fmt.Sprintf("line %d: %s", number+1, strings.TrimSpace(line)))
		}
	}
	return violations
}

func collectPluginInstructionFiles(t *testing.T, root string) []string {
	t.Helper()
	pluginsDir := filepath.Join(root, "plugins")
	var files []string
	err := filepath.WalkDir(pluginsDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) < 4 {
			return nil
		}
		switch {
		case parts[2] == "agents" && strings.HasSuffix(path, ".md"):
			files = append(files, path)
		case parts[2] == "skills" && entry.Name() == "SKILL.md":
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", pluginsDir, err)
	}
	return files
}

func marketplaceEntryProblems(name string, entry marketplacePlugin, manifest pluginManifest, cursor bool) []string {
	var problems []string
	if entry.Description != manifest.Description {
		problems = append(problems, fmt.Sprintf("%s description mismatch: marketplace=%q manifest=%q", name, entry.Description, manifest.Description))
	}
	if entry.Version != "" && entry.Version != manifest.Version {
		problems = append(problems, fmt.Sprintf("%s version mismatch: marketplace=%q manifest=%q", name, entry.Version, manifest.Version))
	}
	if cursor && name != "core-workflow" {
		if entry.DefaultEnabled == nil {
			problems = append(problems, fmt.Sprintf("%s cursor entry must declare defaultEnabled: false", name))
		} else if *entry.DefaultEnabled {
			problems = append(problems, fmt.Sprintf("%s cursor entry must set defaultEnabled: false", name))
		}
	}
	return problems
}

func readmePluginSection(readme string) ([]string, []int, bool) {
	lines := strings.Split(readme, "\n")
	start := -1
	for number, line := range lines {
		if strings.TrimSpace(line) == "## Состав плагинов" {
			start = number
			break
		}
	}
	if start < 0 {
		return nil, nil, false
	}
	var names []string
	var numbers []int
	for _, line := range lines[start+1:] {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			break
		}
		matches := pluginHeadingPattern.FindStringSubmatch(trimmed)
		if matches == nil {
			continue
		}
		number, err := strconv.Atoi(matches[1])
		if err != nil {
			continue
		}
		numbers = append(numbers, number)
		names = append(names, matches[2])
	}
	return names, numbers, true
}

func readmePluginSectionProblems(readme string, dirs []string) []string {
	names, numbers, ok := readmePluginSection(readme)
	if !ok {
		return []string{"README does not declare the plugin section"}
	}
	var problems []string
	if len(names) == 0 {
		problems = append(problems, "README plugin section has no ### N. `name` headings")
	}
	for index, number := range numbers {
		if number != index+1 {
			problems = append(problems, fmt.Sprintf("README plugin heading numbering breaks at position %d: got %d want %d", index+1, number, index+1))
			break
		}
	}
	if len(names) != len(dirs) {
		problems = append(problems, fmt.Sprintf("README plugin section declares %d plugins, want %d", len(names), len(dirs)))
	}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if seen[name] {
			problems = append(problems, fmt.Sprintf("README plugin section repeats heading for %q", name))
		}
		seen[name] = true
	}
	expected := make(map[string]bool, len(dirs))
	for _, dir := range dirs {
		expected[dir] = true
		if !seen[dir] {
			problems = append(problems, fmt.Sprintf("README plugin section misses %q", dir))
		}
	}
	for _, name := range names {
		if !expected[name] {
			problems = append(problems, fmt.Sprintf("README plugin section lists unknown plugin %q", name))
		}
	}
	return problems
}

func hasProblemContaining(problems []string, fragment string) bool {
	for _, problem := range problems {
		if strings.Contains(problem, fragment) {
			return true
		}
	}
	return false
}

func pluginDirectoryNames(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, "plugins"))
	if err != nil {
		t.Fatalf("read plugins directory: %v", err)
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	return names
}

func TestPluginDriftGuardDeclaresCursorFallback(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))

	t.Run("real tree", func(t *testing.T) {
		t.Parallel()
		files := collectPluginInstructionFiles(t, root)
		if len(files) == 0 {
			t.Fatal("no plugin instruction files found")
		}
		for _, path := range files {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				t.Fatalf("relativize %s: %v", path, err)
			}
			for _, violation := range instructionFallbackViolations(readDocFile(t, path)) {
				t.Errorf("%s declares %s without Cursor fallback at %s", rel, barePluginRootMarker, violation)
			}
		}
		hooks, err := filepath.Glob(filepath.Join(root, "plugins", "*", "hooks", "hooks.json"))
		if err != nil {
			t.Fatalf("glob hooks.json: %v", err)
		}
		if len(hooks) == 0 {
			t.Fatal("no plugin hooks.json files found")
		}
		for _, path := range hooks {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				t.Fatalf("relativize %s: %v", path, err)
			}
			for _, violation := range hooksCursorRootViolations(readDocFile(t, path)) {
				t.Errorf("%s references %s at %s", rel, cursorPluginRootMarker, violation)
			}
		}
	})

	t.Run("instruction without fallback fails", func(t *testing.T) {
		t.Parallel()
		if len(instructionFallbackViolations("run "+barePluginRootMarker+"/skills")) == 0 {
			t.Error("bare plugin root marker was not reported")
		}
	})

	t.Run("hooks with cursor root fails", func(t *testing.T) {
		t.Parallel()
		if len(hooksCursorRootViolations(`{"command": "${`+cursorPluginRootMarker+`}/hook.sh"}`)) == 0 {
			t.Error("cursor plugin root marker in hooks was not reported")
		}
	})

	t.Run("fallback form passes", func(t *testing.T) {
		t.Parallel()
		fallback := "${CLAUDE_PLUGIN_ROOT:-$CURSOR_PLUGIN_ROOT}"
		if violations := instructionFallbackViolations("run " + fallback); len(violations) != 0 {
			t.Errorf("fallback form was reported: %v", violations)
		}
	})
}

func TestPluginDriftGuardMarketplacesMatchManifests(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))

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
			plugins := readMarketplacePlugins(t, filepath.Join(root, tc.path))
			if len(plugins) == 0 {
				t.Fatalf("%s declares no plugins", tc.path)
			}
			for name, entry := range plugins {
				manifestPath := filepath.Join(root, "plugins", name, ".claude-plugin", "plugin.json")
				manifest := pluginManifest{
					Description: readPluginManifestDescription(t, manifestPath),
					Version:     readPluginManifestVersion(t, manifestPath),
				}
				for _, problem := range marketplaceEntryProblems(name, entry, manifest, tc.cursor) {
					t.Error(problem)
				}
			}
		})
	}

	t.Run("description mismatch fails", func(t *testing.T) {
		t.Parallel()
		entry := marketplacePlugin{Name: "alpha", Description: "marketplace text"}
		manifest := pluginManifest{Description: "manifest text", Version: "1.0.0"}
		if len(marketplaceEntryProblems("alpha", entry, manifest, false)) == 0 {
			t.Error("description mismatch was not reported")
		}
	})

	t.Run("version mismatch fails", func(t *testing.T) {
		t.Parallel()
		entry := marketplacePlugin{Name: "alpha", Description: "text", Version: "1.0.0"}
		manifest := pluginManifest{Description: "text", Version: "2.0.0"}
		if len(marketplaceEntryProblems("alpha", entry, manifest, false)) == 0 {
			t.Error("version mismatch was not reported")
		}
	})

	t.Run("defaultEnabled not false fails", func(t *testing.T) {
		t.Parallel()
		enabled := true
		entry := marketplacePlugin{Name: "alpha", Description: "text", DefaultEnabled: &enabled}
		manifest := pluginManifest{Description: "text", Version: "1.0.0"}
		if len(marketplaceEntryProblems("alpha", entry, manifest, true)) == 0 {
			t.Error("defaultEnabled true was not reported")
		}
		if len(marketplaceEntryProblems("alpha", marketplacePlugin{Name: "alpha", Description: "text"}, manifest, true)) == 0 {
			t.Error("missing defaultEnabled was not reported")
		}
	})

	t.Run("core-workflow may stay enabled", func(t *testing.T) {
		t.Parallel()
		enabled := true
		entry := marketplacePlugin{Name: "core-workflow", Description: "text", DefaultEnabled: &enabled}
		manifest := pluginManifest{Description: "text", Version: "1.0.0"}
		if problems := marketplaceEntryProblems("core-workflow", entry, manifest, true); len(problems) != 0 {
			t.Errorf("core-workflow defaultEnabled true was reported: %v", problems)
		}
	})
}

func TestPluginDriftGuardReadmePluginSectionMatchesDirectories(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))

	t.Run("real tree", func(t *testing.T) {
		t.Parallel()
		readme := readDocFile(t, filepath.Join(root, "README.md"))
		for _, problem := range readmePluginSectionProblems(readme, pluginDirectoryNames(t, root)) {
			t.Error(problem)
		}
	})

	t.Run("missing heading fails", func(t *testing.T) {
		t.Parallel()
		readme := "## Состав плагинов\n\n### 1. `alpha`\n\n## Next\n"
		problems := readmePluginSectionProblems(readme, []string{"alpha", "beta"})
		if !hasProblemContaining(problems, `misses "beta"`) {
			t.Errorf("missing heading was not reported: %v", problems)
		}
	})

	t.Run("extra heading fails", func(t *testing.T) {
		t.Parallel()
		readme := "## Состав плагинов\n\n### 1. `alpha`\n\n### 2. `beta`\n\n### 3. `gamma`\n\n## Next\n"
		problems := readmePluginSectionProblems(readme, []string{"alpha", "beta"})
		if !hasProblemContaining(problems, `lists unknown plugin "gamma"`) {
			t.Errorf("extra heading was not reported: %v", problems)
		}
	})

	t.Run("numbering gap fails", func(t *testing.T) {
		t.Parallel()
		readme := "## Состав плагинов\n\n### 1. `alpha`\n\n### 3. `beta`\n\n## Next\n"
		problems := readmePluginSectionProblems(readme, []string{"alpha", "beta"})
		if !hasProblemContaining(problems, "numbering breaks") {
			t.Errorf("numbering gap was not reported: %v", problems)
		}
	})

	t.Run("unnumbered subheading is ignored", func(t *testing.T) {
		t.Parallel()
		readme := "## Состав плагинов\n\n### Синтаксис вызова\n\n### 1. `alpha`\n\n### 2. `beta`\n\n## Next\n"
		if problems := readmePluginSectionProblems(readme, []string{"alpha", "beta"}); len(problems) != 0 {
			t.Errorf("unnumbered subheading was reported: %v", problems)
		}
	})
}
