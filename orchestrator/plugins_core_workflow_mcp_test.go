package orchestrator_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

var readOnlyMemoryTools = []string{
	"mcp__memory__read_graph",
	"mcp__memory__search_nodes",
	"mcp__memory__open_nodes",
	"mcp__plugin_memory_memory__read_graph",
	"mcp__plugin_memory_memory__search_nodes",
	"mcp__plugin_memory_memory__open_nodes",
}

var memoryToolPrefixes = []string{"mcp__memory__", "mcp__plugin_memory_memory__"}

var memoryWriteToolNames = []string{
	"create_entities",
	"add_observations",
	"create_relations",
	"delete_entities",
	"delete_observations",
	"delete_relations",
}

var pipelineMCPToolPrefixes = map[string]string{
	"mcp__sequential-thinking__":                            "sequentialthinking",
	"mcp__plugin_sequential-thinking_sequential-thinking__": "sequentialthinking",
	"mcp__fetch__":              "fetch",
	"mcp__plugin_fetch_fetch__": "fetch",
}

func coreWorkflowAgentPath(t *testing.T, role string) string {
	t.Helper()
	return filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "core-workflow", "agents", role+".md")
}

func readCoreWorkflowAgent(t *testing.T, role string) (string, map[string]any, string) {
	t.Helper()
	path := coreWorkflowAgentPath(t, role)
	header, body := splitAnalystFrontmatter(t, path)
	var metadata map[string]any
	if err := yaml.Unmarshal([]byte(header), &metadata); err != nil {
		t.Fatalf("parse %s front matter: %v", path, err)
	}
	return path, metadata, body
}

func frontmatterToolList(t *testing.T, path string, metadata map[string]any, key string) []string {
	t.Helper()
	raw, ok := metadata[key].([]any)
	if !ok {
		t.Fatalf("%s declares %s that is not a list: %v", path, key, metadata[key])
	}
	tools := make([]string, 0, len(raw))
	for _, tool := range raw {
		tools = append(tools, fmt.Sprint(tool))
	}
	return tools
}

func TestArchitectAgentAllowsOnlyReadOnlyMemoryTools(t *testing.T) {
	t.Parallel()
	path, metadata, _ := readCoreWorkflowAgent(t, "architect")
	tools := frontmatterToolList(t, path, metadata, "tools")

	for _, want := range readOnlyMemoryTools {
		if !slices.Contains(tools, want) {
			t.Errorf("%s tools are missing read-only Memory tool %q", path, want)
		}
	}
	for _, prefix := range memoryToolPrefixes {
		if slices.Contains(tools, prefix+"*") {
			t.Errorf("%s allows wildcard Memory tools %q", path, prefix+"*")
		}
		for _, write := range memoryWriteToolNames {
			if slices.Contains(tools, prefix+write) {
				t.Errorf("%s allows Memory write tool %q", path, prefix+write)
			}
		}
	}
	for _, tool := range tools {
		if strings.Contains(tool, "memory") && !slices.Contains(readOnlyMemoryTools, tool) {
			t.Errorf("%s allows Memory tool %q that is not read-only", path, tool)
		}
	}
}

func TestArchitectAgentSearchesGraphFirstAndKeepsSourcesByReference(t *testing.T) {
	t.Parallel()
	path, _, body := readCoreWorkflowAgent(t, "architect")
	lower := strings.ToLower(body)

	for _, token := range []string{
		"проверка графа знаний перед проектированием",
		"search_nodes",
		"open_nodes",
		"read_graph",
		"по умолчанию — точечный",
		"только при полной ревизии",
		"1–3 атомарных",
		"docs/adr/",
		".ai-workspace/",
		"не переносится и не дублируется",
	} {
		if !strings.Contains(lower, strings.ToLower(token)) {
			t.Errorf("%s does not declare %q", path, token)
		}
	}

	for _, line := range strings.Split(body, "\n") {
		lowerLine := strings.ToLower(line)
		for _, write := range []string{"create_entities", "add_observations", "create_relations"} {
			if strings.Contains(lowerLine, write) && !strings.Contains(lowerLine, "запрещ") {
				t.Errorf("%s calls Memory write tool %q outside a prohibition: %q", path, write, strings.TrimSpace(line))
			}
		}
	}
}

func TestPipelineAgentsExcludeMCPToolsAndInheritRoleTools(t *testing.T) {
	t.Parallel()
	want := slices.Clone(readOnlyMemoryTools)
	for _, prefix := range memoryToolPrefixes {
		for _, write := range memoryWriteToolNames {
			want = append(want, prefix+write)
		}
	}
	for prefix, tool := range pipelineMCPToolPrefixes {
		want = append(want, prefix+tool)
	}

	for _, role := range []string{"coder", "tester", "reviewer"} {
		role := role
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			path, metadata, _ := readCoreWorkflowAgent(t, role)
			if _, ok := metadata["tools"]; ok {
				t.Errorf("%s declares a tools allowlist instead of inheriting the role tool set", path)
			}
			disallowed := frontmatterToolList(t, path, metadata, "disallowedTools")
			for _, tool := range want {
				if !slices.Contains(disallowed, tool) {
					t.Errorf("%s does not exclude MCP tool %q", path, tool)
				}
			}
			for _, tool := range disallowed {
				if !slices.Contains(want, tool) {
					t.Errorf("%s excludes unexpected tool %q outside the MCP isolation contract", path, tool)
				}
			}
		})
	}
}

func TestAllCoreWorkflowAgentsDescribeMCPDegradation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		role     string
		required []string
	}{
		{
			role: "architect",
			required: []string{
				"graceful degradation",
				"memory",
				"sequential-thinking",
				"fetch",
				"при их отсутствии",
				"не выводи ошибок",
			},
		},
		{
			role: "coder",
			required: []string{
				"mcp-изоляция и graceful degradation",
				"memory",
				"sequential-thinking",
				"fetch",
				"отсутствие этих mcp не является ошибкой",
				"не требует предупреждений",
			},
		},
		{
			role: "tester",
			required: []string{
				"mcp-изоляция и graceful degradation",
				"memory",
				"sequential-thinking",
				"fetch",
				"отсутствие этих mcp не является ошибкой",
				"не требует предупреждений",
			},
		},
		{
			role: "reviewer",
			required: []string{
				"mcp-изоляция и graceful degradation",
				"memory",
				"sequential-thinking",
				"fetch",
				"отсутствие этих mcp не является ошибкой",
				"не требует предупреждений",
			},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.role, func(t *testing.T) {
			t.Parallel()
			path, _, body := readCoreWorkflowAgent(t, tc.role)
			lower := strings.ToLower(body)
			for _, token := range tc.required {
				if !strings.Contains(lower, strings.ToLower(token)) {
					t.Errorf("%s does not describe MCP degradation rule %q", path, token)
				}
			}
		})
	}
}

func TestArchiveSprintSkillMovesTargetSprintAnalysis(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "core-workflow", "skills", "archive-sprint", "SKILL.md")
	body := readDocFile(t, path)

	for _, token := range []string{
		"target_sprint: <sprint-id>",
		"измени в YAML-шапке только поле `status` на `archived`",
		"`prompt.md` не изменяй",
		"<archive-dir>/analysis/",
		"сохранив его относительное расположение и имена файлов",
		"раскладку артефактов анализа, имена файлов и правило архивации",
		"Артефакты без `target_sprint` не изменяй и не переноси",
		"они относятся к автономному архиву аналитики по `core-workflow:workspace-paths`",
	} {
		if !strings.Contains(body, token) {
			t.Errorf("%s does not declare %q", path, token)
		}
	}

	statusIndex := strings.Index(body, "только поле `status` на `archived`")
	moveIndex := strings.Index(body, "Затем перенеси артефакт")
	if statusIndex < 0 || moveIndex < 0 || statusIndex >= moveIndex {
		t.Errorf("%s does not archive the status before moving the artifact", path)
	}
}

func TestArchiveSprintSkillRequiresSummaryMarkersFromArchitect(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "core-workflow", "skills", "archive-sprint", "SKILL.md")
	body := readDocFile(t, path)
	step := extractDocumentSection(t, body, "## Шаг 2", "## Шаг 3")

	for _, token := range []string{
		"`SUMMARY_BEGIN`",
		"`SUMMARY_END`",
		"не создаёт и не записывает файл",
		"Запрещено создавать директорию архива и записывать `summary/*.md`",
		"главный контекст `archive-sprint`",
		"`Write`",
		"archive/YYYY-MM_<sprint-id>/",
		"блок между ними пуст",
		"останови архивацию",
		"не переноси задачи, отчёты",
		"пустой `summary.md`",
		"строго до Шага 3",
	} {
		if !strings.Contains(step, token) {
			t.Errorf("%s Step 2 does not declare %q", path, token)
		}
	}

	if strings.Contains(step, "Создать директорию архива и сформировать") {
		t.Errorf("%s Step 2 still lets the subagent create the archive directory", path)
	}

	markerIndex := strings.Index(step, "извлеки блок между строками")
	writeIndex := strings.Index(step, "запиши извлечённый блок")
	step3Index := strings.Index(step, "строго до Шага 3")
	if markerIndex < 0 || writeIndex < 0 || step3Index < 0 {
		t.Fatalf("%s Step 2 is missing marker, write or ordering wording", path)
	}
	if markerIndex >= writeIndex {
		t.Errorf("%s Step 2 writes summary.md before validating the marker block", path)
	}
	if writeIndex >= step3Index {
		t.Errorf("%s Step 2 does not order the summary.md write before Step 3", path)
	}
}

func TestArchiveSprintSkillDegradesWithoutMemoryAndKeepsStatementsAndLocks(t *testing.T) {
	t.Parallel()
	path := filepath.Join(filepath.Dir(moduleRoot(t)), "plugins", "core-workflow", "skills", "archive-sprint", "SKILL.md")
	body := readDocFile(t, path)

	for _, token := range []string{
		"Если Memory недоступна, пропусти шаг без ошибки",
		"Не изменяй содержимое `statements/`",
		"сохранив имена файлов и содержимое без изменений",
		"кандидаты — только лок-файлы архивируемого спринта (`<sprint-id>-*.lock`)",
		"общие локи рабочего пространства не трогай",
	} {
		if !strings.Contains(body, token) {
			t.Errorf("%s does not declare %q", path, token)
		}
	}
}
