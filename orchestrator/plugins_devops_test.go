package orchestrator_test

import (
	"context"
	"encoding/json"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const devopsManifestDescription = "Горизонтальный плагин инфраструктуры: Docker Compose, гибридный WSL-рантайм, healthcheck, секреты и чек-лист безопасности"

func readDevopsManifest(t *testing.T, path string) pluginManifest {
	t.Helper()
	var manifest pluginManifest
	if err := json.Unmarshal([]byte(readDocFile(t, path)), &manifest); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return manifest
}

func TestDevopsPluginManifestsMatch(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	paths := []string{
		filepath.Join(root, "plugins", "devops", ".claude-plugin", "plugin.json"),
		filepath.Join(root, "plugins", "devops", ".cursor-plugin", "plugin.json"),
	}
	for _, path := range paths {
		manifest := readDevopsManifest(t, path)
		if manifest.Version != "0.1.1" {
			t.Errorf("%s declares version %q, want %q", path, manifest.Version, "0.1.1")
		}
		if manifest.Description != devopsManifestDescription {
			t.Errorf("%s declares description %q, want %q", path, manifest.Description, devopsManifestDescription)
		}
	}
}

func TestDevopsReadmeCard(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	path := filepath.Join(root, "plugins", "devops", "README.md")
	content := readDocFile(t, path)

	for _, problem := range pluginReadmeProblems("devops", content) {
		t.Error(problem)
	}
	if !strings.Contains(content, "(../../docs/plugins/devops.md)") {
		t.Errorf("%s does not link to ../../docs/plugins/devops.md", path)
	}
}

func TestDevopsPluginCLIValidationSkipsWithoutCLI(t *testing.T) {
	root := filepath.Dir(moduleRoot(t))
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skipf("claude CLI is not available, skipping devops plugin validation: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "claude", "plugin", "validate", "./plugins/devops")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("claude plugin validate ./plugins/devops failed: %v\n%s", err, output)
	}
}

func TestDevopsPluginShipsKnowledgeOnly(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	pluginRoot := filepath.Join(root, "plugins", "devops")
	var instructionFiles []string

	err := filepath.WalkDir(pluginRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case "volumes", "logs", "data":
				t.Errorf("%s contains runtime artifacts directory %q", rel, entry.Name())
			}
			return nil
		}
		name := strings.ToLower(entry.Name())
		if !strings.HasSuffix(name, ".md") && !strings.HasSuffix(name, ".json") {
			t.Errorf("%s contains runtime artifact %q", rel, entry.Name())
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) >= 4 && (parts[2] == "agents" || parts[2] == "skills") && strings.HasSuffix(name, ".md") {
			instructionFiles = append(instructionFiles, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk plugins/devops: %v", err)
	}
	if len(instructionFiles) == 0 {
		t.Fatal("plugins/devops declares no agent or skill instruction files")
	}
	for _, path := range instructionFiles {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatalf("relativize %s: %v", path, err)
		}
		for _, violation := range instructionFallbackViolations(readDocFile(t, path)) {
			t.Errorf("%s uses a relative plugin path without Cursor fallback at %s", rel, violation)
		}
	}
}
