package orchestrator_test

import (
	"context"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const aiPlatformStackManifestDescription = "Стековой плагин локальной AI-платформы: LangGraph-графы, Langfuse v3 и agent-chat-ui"

func TestAIPlatformStackPluginManifestsMatch(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	for _, dir := range []string{".claude-plugin", ".cursor-plugin"} {
		path := filepath.Join(root, "plugins", "ai-platform-stack", dir, "plugin.json")
		if version := readPluginManifestVersion(t, path); version != "0.1.1" {
			t.Errorf("%s declares version %q, want %q", path, version, "0.1.1")
		}
		if description := readPluginManifestDescription(t, path); description != aiPlatformStackManifestDescription {
			t.Errorf("%s declares description %q, want %q", path, description, aiPlatformStackManifestDescription)
		}
	}
}

func TestAIPlatformStackShipsNoSecurityReviewer(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	agentsDir := filepath.Join(root, "plugins", "ai-platform-stack", "agents")

	err := filepath.WalkDir(agentsDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if strings.Contains(entry.Name(), "security-reviewer") {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			t.Errorf("%s ships a security-reviewer provider", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", agentsDir, err)
	}

	page := docsPluginSection(t, root, "ai-platform-stack")
	for _, fragment := range []string{"security-reviewer", "exec-step", "/devops:infra-security-checklist"} {
		if !strings.Contains(page, fragment) {
			t.Errorf("docs/plugins/ai-platform-stack.md does not document %q", fragment)
		}
	}
}

func TestAIPlatformStackReadmeCard(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	path := filepath.Join(root, "plugins", "ai-platform-stack", "README.md")
	content := readDocFile(t, path)

	for _, problem := range pluginReadmeProblems("ai-platform-stack", content) {
		t.Error(problem)
	}
	if !strings.Contains(content, "(../../docs/plugins/ai-platform-stack.md)") {
		t.Errorf("%s does not link to ../../docs/plugins/ai-platform-stack.md", path)
	}
}

func TestAIPlatformStackRootReadmeHeading13(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	readme := readDocFile(t, filepath.Join(root, "README.md"))

	names, numbers, ok := readmePluginSection(readme)
	if !ok {
		t.Fatal("README.md does not declare the ## Состав плагинов section")
	}
	if len(numbers) == 0 || numbers[len(numbers)-1] != 13 || names[len(names)-1] != "ai-platform-stack" {
		t.Fatalf("README.md plugin section ends with numbers %v and names %v, want heading 13 ai-platform-stack", numbers, names)
	}
	heading := "### 13. `ai-platform-stack` (опционально, `--stack=ai-platform`)"
	if !strings.Contains(readme, heading) {
		t.Errorf("README.md does not declare %q", heading)
	}
}

func TestAIPlatformStackPluginCLIValidationSkipsWithoutCLI(t *testing.T) {
	root := filepath.Dir(moduleRoot(t))
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skipf("claude CLI is not available, skipping ai-platform-stack plugin validation: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "claude", "plugin", "validate", "./plugins/ai-platform-stack")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("claude plugin validate ./plugins/ai-platform-stack failed: %v\n%s", err, output)
	}
}
