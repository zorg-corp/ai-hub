package orchestrator_test

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

const analystSessionStatuses = "active | summarized | handed_off | archived"

const analystHypothesisStatuses = "draft | validating | accepted | rejected | in_sprint | archived"

func splitAnalystFrontmatter(t *testing.T, path string) (string, string) {
	t.Helper()
	content := readDocFile(t, path)
	if !strings.HasPrefix(content, "---\n") {
		t.Fatalf("%s does not start with front matter", path)
	}
	rest := content[len("---\n"):]
	index := strings.Index(rest, "\n---\n")
	if index < 0 {
		t.Fatalf("%s has unterminated front matter", path)
	}
	return rest[:index], rest[index+len("\n---\n"):]
}

func TestAnalystAgentFrontmatterRestrictsToolsAndModelFields(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "analyst", "agents", "analyst.md")
	header, _ := splitAnalystFrontmatter(t, path)

	var metadata map[string]any
	if err := yaml.Unmarshal([]byte(header), &metadata); err != nil {
		t.Fatalf("parse %s front matter: %v", path, err)
	}

	for _, key := range []string{"name", "description", "tools"} {
		if _, ok := metadata[key]; !ok {
			t.Errorf("%s front matter is missing %q", path, key)
		}
	}
	for _, key := range []string{"model", "hooks", "mcpServers", "permissionMode"} {
		if _, ok := metadata[key]; ok {
			t.Errorf("%s front matter must not declare %q", path, key)
		}
	}

	rawTools, ok := metadata["tools"].([]any)
	if !ok {
		t.Fatalf("%s declares tools that are not a list: %v", path, metadata["tools"])
	}
	tools := make([]string, 0, len(rawTools))
	for _, tool := range rawTools {
		tools = append(tools, fmt.Sprint(tool))
	}
	for _, forbidden := range []string{"Bash", "Agent"} {
		if slices.Contains(tools, forbidden) {
			t.Errorf("%s allows forbidden tool %q", path, forbidden)
		}
	}
	for _, required := range []string{"Read", "Write", "Edit", "Glob", "Grep"} {
		if !slices.Contains(tools, required) {
			t.Errorf("%s does not allow required tool %q", path, required)
		}
	}
}

func TestAnalystAgentBodyRestrictsWriteBarrier(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "analyst", "agents", "analyst.md")
	_, body := splitAnalystFrontmatter(t, path)
	lower := strings.ToLower(body)

	for _, allowed := range []string{"каталог аналитических артефактов", "каталог графа знаний", "docs/**", "core-workflow:workspace-paths"} {
		if !strings.Contains(lower, allowed) {
			t.Errorf("%s does not declare allowed write path %q", path, allowed)
		}
	}
	for _, prohibited := range []string{".claude/**", "plugins/**", "bin/**", "orchestrator/**"} {
		if !strings.Contains(lower, prohibited) {
			t.Errorf("%s does not declare prohibited write path %q", path, prohibited)
		}
	}
	for _, rule := range []string{"запрещено изменять", "исходный код", "конфигурационные файлы"} {
		if !strings.Contains(lower, rule) {
			t.Errorf("%s does not prohibit changing source code or configs (%q)", path, rule)
		}
	}
}

func TestAnalystAgentBodyReturnsSessionSummaryToMainContext(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "analyst", "agents", "analyst.md")
	_, body := splitAnalystFrontmatter(t, path)
	section := strings.ToLower(extractDocumentSection(t, body, "## Владение итоговым отчётом сессии", "## Указатель текущей сессии"))

	for _, token := range []string{
		"`summary.md`",
		"не создаёт",
		"не изменяет",
		"не удаляет",
		"главному контексту",
		"полным текстом",
		"материализацию",
	} {
		if !strings.Contains(section, token) {
			t.Errorf("%s summary ownership section does not declare %q", path, token)
		}
	}
	if strings.Contains(section, "субагент пишет `summary.md`") {
		t.Errorf("%s still lets the subagent write summary.md", path)
	}
}

func TestAnalystAgentBodyDeclaresSessionPointerUpdates(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "analyst", "agents", "analyst.md")
	_, body := splitAnalystFrontmatter(t, path)
	section := strings.ToLower(extractDocumentSection(t, body, "## Указатель текущей сессии", "## Инструменты"))

	for _, token := range []string{
		"обновляй указатель текущей сессии",
		"core-workflow:workspace-paths",
		"`discuss`",
		"`finish`",
		"`resume`",
		"`impact-analysis`",
		"`to-task`",
		"`status` указатель только читает и не изменяет",
	} {
		if !strings.Contains(section, token) {
			t.Errorf("%s session pointer section does not declare %q", path, token)
		}
	}
	for _, duplicated := range []string{".ai-workspace/", "`current_session`", "`updated_at`"} {
		if strings.Contains(section, duplicated) {
			t.Errorf("%s session pointer section duplicates %q outside core-workflow:workspace-paths", path, duplicated)
		}
	}
}

func TestAnalystTemplatesDeclareRequiredFrontmatter(t *testing.T) {
	t.Parallel()
	templatesDir := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "analyst", "templates")
	cases := []struct {
		template string
		fields   []string
		statuses string
	}{
		{template: "session-notes.md", fields: []string{"status", "target_sprint", "statement_ref", "open_questions"}, statuses: analystSessionStatuses},
		{template: "session-summary.md", fields: []string{"status", "target_sprint", "statement_ref"}, statuses: analystSessionStatuses},
		{template: "hypothesis.md", fields: []string{"id", "status", "ice_score", "rice_score", "target_sprint", "statement_ref"}, statuses: analystHypothesisStatuses},
		{template: "draft.md", fields: []string{"status", "target_sprint", "statement_ref"}, statuses: analystSessionStatuses},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.template, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(templatesDir, tc.template)
			header, _ := splitAnalystFrontmatter(t, path)
			var metadata map[string]any
			if err := yaml.Unmarshal([]byte(header), &metadata); err != nil {
				t.Fatalf("parse %s front matter: %v", path, err)
			}
			for _, field := range tc.fields {
				if _, ok := metadata[field]; !ok {
					t.Errorf("%s front matter is missing %q", path, field)
				}
			}
			status := strings.Trim(fmt.Sprint(metadata["status"]), "<>")
			if status != tc.statuses {
				t.Errorf("%s declares status %q, want %q", path, status, tc.statuses)
			}
		})
	}
}

func TestAnalystPluginManifestsValidateAndMatchVersions(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))

	claudeVersion := readPluginManifestVersion(t, filepath.Join(root, "plugins", "analyst", ".claude-plugin", "plugin.json"))
	cursorVersion := readPluginManifestVersion(t, filepath.Join(root, "plugins", "analyst", ".cursor-plugin", "plugin.json"))
	if claudeVersion == "" || cursorVersion == "" {
		t.Fatalf("analyst manifests declare empty versions: claude=%q cursor=%q", claudeVersion, cursorVersion)
	}
	if claudeVersion != cursorVersion {
		t.Errorf("analyst plugin versions differ: claude=%q cursor=%q", claudeVersion, cursorVersion)
	}

	if _, err := exec.LookPath("claude"); err != nil {
		t.Skipf("claude CLI is not available, skipping plugin validate for analyst: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "claude", "plugin", "validate", "./plugins/analyst")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("claude plugin validate ./plugins/analyst failed: %v\n%s", err, output)
	}
}

func TestAnalystReadmeDocumentsRoleSkillsArtifactsAndMCP(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	section := docsPluginSection(t, root, "analyst")
	lower := strings.ToLower(section)

	for _, heading := range []string{"**скиллы", "**артефакты", "**опциональные mcp", "**graceful degradation"} {
		if !strings.Contains(lower, heading) {
			t.Errorf("docs/plugins/analyst.md analyst section is missing %q", heading)
		}
	}
	for _, role := range []string{"аналитик", "вне конвейера", "coder", "tester", "reviewer"} {
		if !strings.Contains(lower, role) {
			t.Errorf("docs/plugins/analyst.md analyst section does not describe analyst role outside the pipeline (%q)", role)
		}
	}
	for _, skill := range []string{"/analyst:discuss", "/analyst:finish", "/analyst:handoff", "/analyst:hypothesis", "/analyst:impact-analysis", "/analyst:to-task"} {
		if !strings.Contains(lower, skill) {
			t.Errorf("docs/plugins/analyst.md analyst section does not document skill %q", skill)
		}
	}
	for _, artifact := range []string{"сесси", "гипотез", "черновик", "core-workflow:workspace-paths"} {
		if !strings.Contains(lower, artifact) {
			t.Errorf("docs/plugins/analyst.md analyst section does not document artifact type %q", artifact)
		}
	}
	for _, server := range []string{"memory", "sequential-thinking", "fetch", "context7", "mcp__postgres__", "mcp__clickhouse__"} {
		if !strings.Contains(lower, server) {
			t.Errorf("docs/plugins/analyst.md analyst section does not document optional MCP server %q", server)
		}
	}

	degradationItems := 0
	var degradationLine string
	for _, line := range strings.Split(section, "\n") {
		if strings.Contains(strings.ToLower(line), "graceful degradation") {
			degradationItems++
			degradationLine = strings.ToLower(line)
		}
	}
	if degradationItems != 1 {
		t.Errorf("docs/plugins/analyst.md has %d graceful degradation items, want 1", degradationItems)
	}
	for _, token := range []string{"без ошибок", "шумных предупреждений", "недоступные инструменты не вызываются", "в markdown"} {
		if !strings.Contains(degradationLine, token) {
			t.Errorf("docs/plugins/analyst.md graceful degradation item does not keep %q", token)
		}
	}
}
