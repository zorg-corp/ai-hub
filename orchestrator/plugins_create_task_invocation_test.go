package orchestrator_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestCreateTaskSkillFrontmatterIsModelInvocable(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "core-workflow", "skills", "create-task", "SKILL.md")
	header, _ := splitAnalystFrontmatter(t, path)
	var metadata map[string]any
	if err := yaml.Unmarshal([]byte(header), &metadata); err != nil {
		t.Fatalf("parse %s front matter: %v", path, err)
	}
	if got := fmt.Sprint(metadata["name"]); got != "create-task" {
		t.Errorf("%s declares name %q, want %q", path, got, "create-task")
	}
	if strings.TrimSpace(fmt.Sprint(metadata["description"])) == "" {
		t.Errorf("%s declares empty description", path)
	}
	if got := fmt.Sprint(metadata["allowed-tools"]); got != "Agent" {
		t.Errorf("%s allowed-tools = %q, want %q", path, got, "Agent")
	}
	if value, ok := metadata["disable-model-invocation"]; ok {
		t.Errorf("%s must stay model-invocable, but declares disable-model-invocation: %v", path, value)
	}
}

func TestPluginAuthoringRulesDescribeModelInvocableInteractiveSkills(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), ".claude", "rules", "plugin-authoring.md")
	rule := strings.ToLower(readDocFile(t, path))
	for _, token := range []string{
		"`discuss`",
		"`create-task`",
		"модельно-инвокабельны",
		"`disable-model-invocation`",
		"write-gate",
		"подтверждается человеком",
		"`analyst:to-task`",
	} {
		if !strings.Contains(rule, token) {
			t.Errorf("%s does not describe model-invocable interactive skills: missing %q", path, token)
		}
	}
}
