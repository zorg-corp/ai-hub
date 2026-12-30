package orchestrator_test

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWorkspacePathsDeclaresAnalysisPathsAndStatuses(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	skill := readDocFile(t, filepath.Join(root, "plugins", "core-workflow", "skills", "workspace-paths", "SKILL.md"))

	paths := []string{
		".ai-workspace/analysis/sessions/<YYYY-MM-DD>-<slug>/",
		"`prompt.md`",
		"`notes.md`",
		"`summary.md`",
		"`impact.md`",
		".ai-workspace/analysis/hypotheses/H-<NNNN>-<slug>.md",
		".ai-workspace/analysis/drafts/<NNNN>-<slug>.md",
		".ai-workspace/memory/knowledge-graph.jsonl",
		".ai-workspace/archive/analysis/YYYY-MM/",
	}
	for _, path := range paths {
		if !strings.Contains(skill, path) {
			t.Errorf("workspace-paths SKILL.md does not declare %q", path)
		}
	}

	statusSets := []string{
		"`active | summarized | handed_off | archived`",
		"`draft | validating | accepted | rejected | in_sprint | archived`",
	}
	for _, statuses := range statusSets {
		if !strings.Contains(skill, statuses) {
			t.Errorf("workspace-paths SKILL.md does not declare statuses %s", statuses)
		}
	}
}

func TestWorkspacePathsDeclaresSessionPointer(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	skill := readDocFile(t, filepath.Join(root, "plugins", "core-workflow", "skills", "workspace-paths", "SKILL.md"))
	section := extractDocumentSection(t, skill, "### Указатель текущей сессии и владение артефактами сессии", "### Правило исходных постановок")

	for _, token := range []string{".ai-workspace/analysis/state.json", "`current_session`", "`updated_at`"} {
		if !strings.Contains(section, token) {
			t.Errorf("session pointer section does not declare %q", token)
		}
	}

	resolveLine := documentLineContaining(t, section, "Порядок резолва")
	previous := -1
	for _, token := range []string{"`current_session`", "`active`", "`AskUserQuestion`", "`discuss`"} {
		index := strings.Index(resolveLine, token)
		if index < 0 {
			t.Errorf("session resolve order does not mention %q", token)
			continue
		}
		if index <= previous {
			t.Errorf("session resolve order places %q before the previous step", token)
		}
		previous = index
	}

	for _, updatingSkill := range []string{"`discuss`", "`finish`", "`resume`", "`impact-analysis`", "`to-task`"} {
		if !strings.Contains(section, updatingSkill) {
			t.Errorf("session pointer section does not list updating skill %q", updatingSkill)
		}
	}
	if !strings.Contains(section, "`status` только читает") {
		t.Error("session pointer section does not declare status as read-only")
	}
}

func TestWorkspacePathsDeclaresSummaryOwnership(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	skill := readDocFile(t, filepath.Join(root, "plugins", "core-workflow", "skills", "workspace-paths", "SKILL.md"))
	section := extractDocumentSection(t, skill, "### Указатель текущей сессии и владение артефактами сессии", "### Правило исходных постановок")

	for _, token := range []string{"`summary.md`", "главный контекст", "субагент `analyst:analyst`"} {
		if !strings.Contains(section, token) {
			t.Errorf("summary ownership section does not declare %q", token)
		}
	}
	for _, artifact := range []string{"`prompt.md`", "`notes.md`", "`impact.md`"} {
		if !strings.Contains(section, artifact) {
			t.Errorf("summary ownership section does not list subagent artifact %q", artifact)
		}
	}
}

func TestWorkspacePathsDeclaresArchiveSummaryOwnership(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	skill := readDocFile(t, filepath.Join(root, "plugins", "core-workflow", "skills", "workspace-paths", "SKILL.md"))
	section := extractDocumentSection(t, skill, "## 2. Правило работы с архивом", "## 3. Справочник ролей")

	for _, token := range []string{
		"`summary.md`",
		"`SUMMARY_BEGIN`/`SUMMARY_END`",
		"субагент `architect`",
		"главный контекст `archive-sprint`",
		"`Write`",
		"archive/YYYY-MM_<sprint-id>/",
	} {
		if !strings.Contains(section, token) {
			t.Errorf("archive summary ownership does not declare %q", token)
		}
	}
	if !strings.Contains(section, "без записи файла") {
		t.Error("archive summary ownership does not forbid the subagent from writing the file")
	}
}

func documentLineContaining(t *testing.T, document string, marker string) string {
	t.Helper()
	for _, line := range strings.Split(document, "\n") {
		if strings.Contains(line, marker) {
			return line
		}
	}
	t.Fatalf("document is missing line containing %q", marker)
	return ""
}

func TestCoreWorkflowDeclaresAnalysisPathsOnlyInWorkspacePaths(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	pluginRoot := filepath.Join(root, "plugins", "core-workflow")
	skillDir := filepath.Join(pluginRoot, "skills", "workspace-paths")

	tokens := []string{
		".ai-workspace/analysis",
		".ai-workspace/memory",
		"analysis/sessions",
		"analysis/hypotheses",
		"analysis/drafts",
		"analysis/state.json",
		"memory/knowledge-graph.jsonl",
		"archive/analysis",
	}

	err := filepath.WalkDir(pluginRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path == skillDir {
				return filepath.SkipDir
			}
			return nil
		}
		content := readDocFile(t, path)
		for _, token := range tokens {
			if strings.Contains(content, token) {
				t.Errorf("%s duplicates analysis path %q outside skills/workspace-paths", path, token)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", pluginRoot, err)
	}
}

func TestWorkspacePathsArchiveSectionSplitsAnalysisArchives(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	skill := readDocFile(t, filepath.Join(root, "plugins", "core-workflow", "skills", "workspace-paths", "SKILL.md"))
	section := extractDocumentSection(t, skill, "## 2. Правило работы с архивом", "## 3. Справочник ролей")

	required := []string{
		".ai-workspace/archive/analysis/YYYY-MM/",
		".ai-workspace/archive/YYYY-MM_<sprint-id>/analysis/",
		"/analyst:archive",
		"archive-sprint",
		"target_sprint",
	}
	for _, value := range required {
		if !strings.Contains(section, value) {
			t.Errorf("archive rules do not distinguish %q", value)
		}
	}
}

func extractDocumentSection(t *testing.T, document string, start string, end string) string {
	t.Helper()
	startIndex := strings.Index(document, start)
	if startIndex < 0 {
		t.Fatalf("document is missing section %q", start)
	}
	rest := document[startIndex+len(start):]
	endIndex := strings.Index(rest, end)
	if endIndex < 0 {
		t.Fatalf("document is missing section terminator %q", end)
	}
	return rest[:endIndex]
}

type memoryMCPServer struct {
	Type    string            `json:"type"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}

const memoryGraphPathPlaceholder = "${AI_WORKSPACE_ROOT:-${CLAUDE_PROJECT_DIR}}"

const memoryGraphPathTemplate = memoryGraphPathPlaceholder + "/.ai-workspace/memory/knowledge-graph.jsonl"

func resolveMemoryGraphPath(t *testing.T) string {
	t.Helper()
	template := readMemoryMCPServer(t, filepath.Dir(moduleRoot(t))).Env["MEMORY_FILE_PATH"]
	if !strings.HasPrefix(template, memoryGraphPathPlaceholder) {
		t.Fatalf("MEMORY_FILE_PATH = %q, want prefix %q", template, memoryGraphPathPlaceholder)
	}
	root, ok := os.LookupEnv("AI_WORKSPACE_ROOT")
	if !ok {
		root = os.Getenv("CLAUDE_PROJECT_DIR")
	}
	return strings.Replace(template, memoryGraphPathPlaceholder, root, 1)
}

func readMemoryMCPServer(t *testing.T, root string) memoryMCPServer {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "plugins", "memory", ".mcp.json"))
	if err != nil {
		t.Fatalf("read plugins/memory/.mcp.json: %v", err)
	}
	var config struct {
		MCPServers map[string]memoryMCPServer `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatalf("parse plugins/memory/.mcp.json: %v", err)
	}
	server, ok := config.MCPServers["memory"]
	if !ok {
		t.Fatal("plugins/memory/.mcp.json does not declare server memory")
	}
	return server
}

func readPluginManifestVersion(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return manifest.Version
}

func TestAnalystAndCoreWorkflowReleaseVersionsMatchAndAdvance(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	cases := []struct {
		plugin   string
		previous string
	}{
		{plugin: "analyst", previous: "1.2.3"},
		{plugin: "core-workflow", previous: "1.13.3"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.plugin, func(t *testing.T) {
			t.Parallel()
			claudeVersion := readPluginManifestVersion(t, filepath.Join(root, "plugins", tc.plugin, ".claude-plugin", "plugin.json"))
			cursorVersion := readPluginManifestVersion(t, filepath.Join(root, "plugins", tc.plugin, ".cursor-plugin", "plugin.json"))
			if claudeVersion == "" || cursorVersion == "" {
				t.Fatalf("%s manifests declare empty versions: claude=%q cursor=%q", tc.plugin, claudeVersion, cursorVersion)
			}
			if claudeVersion != cursorVersion {
				t.Errorf("%s versions differ: claude=%q cursor=%q", tc.plugin, claudeVersion, cursorVersion)
			}
			if compareVersions(t, claudeVersion, tc.previous) <= 0 {
				t.Errorf("%s version %q is not above the previous %q", tc.plugin, claudeVersion, tc.previous)
			}
		})
	}
}

func compareVersions(t *testing.T, left string, right string) int {
	t.Helper()
	leftParts := versionParts(t, left)
	rightParts := versionParts(t, right)
	for index := 0; index < len(leftParts) || index < len(rightParts); index++ {
		leftPart := 0
		if index < len(leftParts) {
			leftPart = leftParts[index]
		}
		rightPart := 0
		if index < len(rightParts) {
			rightPart = rightParts[index]
		}
		if leftPart != rightPart {
			if leftPart > rightPart {
				return 1
			}
			return -1
		}
	}
	return 0
}

func versionParts(t *testing.T, version string) []int {
	t.Helper()
	rawParts := strings.Split(strings.TrimPrefix(version, "v"), ".")
	parts := make([]int, 0, len(rawParts))
	for _, rawPart := range rawParts {
		part, err := strconv.Atoi(rawPart)
		if err != nil {
			t.Fatalf("parse version %q: %v", version, err)
		}
		parts = append(parts, part)
	}
	return parts
}

func TestMemoryMCPConfigDeclaresStdioServer(t *testing.T) {
	t.Parallel()
	server := readMemoryMCPServer(t, filepath.Dir(moduleRoot(t)))
	if server.Type != "stdio" {
		t.Errorf("memory server type = %q, want stdio", server.Type)
	}
	if server.Command != "npx" {
		t.Errorf("memory server command = %q, want npx", server.Command)
	}
	for _, arg := range []string{"-y", "@modelcontextprotocol/server-memory"} {
		if !slices.Contains(server.Args, arg) {
			t.Errorf("memory server args %v are missing %q", server.Args, arg)
		}
	}
	wantPath := memoryGraphPathTemplate
	if got := server.Env["MEMORY_FILE_PATH"]; got != wantPath {
		t.Errorf("MEMORY_FILE_PATH = %q, want %q", got, wantPath)
	}
}

func TestMemoryPluginManifestsValidateAndMatchVersions(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))

	claudeVersion := readPluginManifestVersion(t, filepath.Join(root, "plugins", "memory", ".claude-plugin", "plugin.json"))
	cursorVersion := readPluginManifestVersion(t, filepath.Join(root, "plugins", "memory", ".cursor-plugin", "plugin.json"))
	if claudeVersion == "" || cursorVersion == "" {
		t.Fatalf("memory plugin manifests declare empty versions: claude=%q cursor=%q", claudeVersion, cursorVersion)
	}
	if claudeVersion != cursorVersion {
		t.Errorf("memory plugin versions differ: claude=%q cursor=%q", claudeVersion, cursorVersion)
	}

	if _, err := exec.LookPath("claude"); err != nil {
		t.Skipf("claude CLI is not available, skipping plugin validate for memory: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "claude", "plugin", "validate", "./plugins/memory")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("claude plugin validate ./plugins/memory failed: %v\n%s", err, output)
	}
}

func TestMemoryMCPConfigResolvesGraphPathUnderWorkspaceRoot(t *testing.T) {
	workspaceRoot := t.TempDir()
	t.Setenv("AI_WORKSPACE_ROOT", workspaceRoot)

	resolved := resolveMemoryGraphPath(t)
	want := filepath.Join(workspaceRoot, ".ai-workspace", "memory", "knowledge-graph.jsonl")
	if resolved != want {
		t.Errorf("MEMORY_FILE_PATH resolves to %q, want %q", resolved, want)
	}
	if !filepath.IsAbs(resolved) {
		t.Errorf("MEMORY_FILE_PATH resolves to relative path %q", resolved)
	}
}

func TestMemoryMCPConfigResolvesGraphPathWithoutWorkspaceRoot(t *testing.T) {
	projectDir := t.TempDir()
	t.Setenv("AI_WORKSPACE_ROOT", projectDir)
	if err := os.Unsetenv("AI_WORKSPACE_ROOT"); err != nil {
		t.Fatalf("unset AI_WORKSPACE_ROOT: %v", err)
	}
	t.Setenv("CLAUDE_PROJECT_DIR", projectDir)

	if _, ok := os.LookupEnv("AI_WORKSPACE_ROOT"); ok {
		t.Fatal("AI_WORKSPACE_ROOT is still set")
	}
	resolved := resolveMemoryGraphPath(t)
	want := filepath.Join(projectDir, ".ai-workspace", "memory", "knowledge-graph.jsonl")
	if resolved != want {
		t.Errorf("MEMORY_FILE_PATH resolves to %q, want %q", resolved, want)
	}
	if !filepath.IsAbs(resolved) {
		t.Errorf("MEMORY_FILE_PATH resolves to relative path %q", resolved)
	}
}

func TestMemoryDocsDescribeDegradationWithoutAnalyst(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	const docsSectionName = "docs/plugins/memory.md"
	documents := map[string]string{
		docsSectionName:                docsPluginSection(t, root, "memory"),
		"skills/memory-usage/SKILL.md": readDocFile(t, filepath.Join(root, "plugins", "memory", "skills", "memory-usage", "SKILL.md")),
	}
	for name, content := range documents {
		lower := strings.ToLower(content)
		if strings.Contains(lower, "analyst") {
			t.Errorf("%s references analyst", name)
		}
		if !strings.Contains(lower, "graceful degradation") {
			t.Errorf("%s does not describe graceful degradation", name)
		}
	}
	if !strings.Contains(strings.ToLower(documents[docsSectionName]), "без графа") {
		t.Error("docs/plugins/memory.md does not describe working without the knowledge graph")
	}
	memoryDocs := strings.ToLower(documents[docsSectionName])
	for _, token := range []string{"node.js", "npx", "engines.node", "2.2.4", "2026-12-30", "вложенн", ".mcp.json", "относительн", "memory_file_path"} {
		if !strings.Contains(memoryDocs, token) {
			t.Errorf("docs/plugins/memory.md does not document %q", token)
		}
	}
	if !strings.Contains(strings.ToLower(documents["skills/memory-usage/SKILL.md"]), "без mcp") {
		t.Error("plugins/memory/skills/memory-usage/SKILL.md does not describe working without MCP")
	}
}

type pluginMCPServer struct {
	Type    string   `json:"type"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

const sequentialThinkingPackage = "@modelcontextprotocol/server-sequential-thinking"

func TestSequentialThinkingAndFetchPluginsValidateWithMatchingVersions(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	for _, plugin := range []string{"sequential-thinking", "fetch"} {
		plugin := plugin
		t.Run(plugin, func(t *testing.T) {
			t.Parallel()
			claudeVersion := readPluginManifestVersion(t, filepath.Join(root, "plugins", plugin, ".claude-plugin", "plugin.json"))
			cursorVersion := readPluginManifestVersion(t, filepath.Join(root, "plugins", plugin, ".cursor-plugin", "plugin.json"))
			if claudeVersion == "" || cursorVersion == "" {
				t.Fatalf("%s manifests declare empty versions: claude=%q cursor=%q", plugin, claudeVersion, cursorVersion)
			}
			if claudeVersion != cursorVersion {
				t.Errorf("%s versions differ: claude=%q cursor=%q", plugin, claudeVersion, cursorVersion)
			}

			if _, err := exec.LookPath("claude"); err != nil {
				t.Skipf("claude CLI is not available, skipping plugin validate for %s: %v", plugin, err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, "claude", "plugin", "validate", "./plugins/"+plugin)
			cmd.Dir = root
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("claude plugin validate ./plugins/%s failed: %v\n%s", plugin, err, output)
			}
		})
	}
}

func TestSequentialThinkingAndFetchMCPConfigsDeclareRuntimes(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	cases := []struct {
		plugin  string
		server  string
		command string
		args    []string
	}{
		{plugin: "sequential-thinking", server: "sequential-thinking", command: "npx", args: []string{"-y", sequentialThinkingPackage}},
		{plugin: "fetch", server: "fetch", command: "uvx", args: []string{"mcp-server-fetch"}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.plugin, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(root, "plugins", tc.plugin, ".mcp.json")
			var config struct {
				MCPServers map[string]pluginMCPServer `json:"mcpServers"`
			}
			if err := json.Unmarshal([]byte(readDocFile(t, path)), &config); err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}
			server, ok := config.MCPServers[tc.server]
			if !ok {
				t.Fatalf("%s does not declare server %s", path, tc.server)
			}
			if server.Type != "stdio" {
				t.Errorf("%s server type = %q, want stdio", path, server.Type)
			}
			if server.Command != tc.command {
				t.Errorf("%s server command = %q, want %q", path, server.Command, tc.command)
			}
			if !slices.Equal(server.Args, tc.args) {
				t.Errorf("%s server args = %v, want %v", path, server.Args, tc.args)
			}
		})
	}
}

func TestSequentialThinkingAndFetchReadmesDocumentRuntimesAndFallback(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	cases := []struct {
		plugin   string
		keywords []string
	}{
		{plugin: "sequential-thinking", keywords: []string{"node.js", "npx", "graceful degradation", "engines.node", "2.2.2", "2026-12-30"}},
		{plugin: "fetch", keywords: []string{"python", "uvx", "npm", "@modelcontextprotocol/server-fetch", "404", "graceful degradation", "mcp-server-fetch", "requires_python", "2026.12.25", "2026-12-30"}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.plugin, func(t *testing.T) {
			t.Parallel()
			section := strings.ToLower(docsPluginSection(t, root, tc.plugin))
			for _, keyword := range tc.keywords {
				if !strings.Contains(section, strings.ToLower(keyword)) {
					t.Errorf("docs/plugins/%s.md does not document %q", tc.plugin, keyword)
				}
			}
		})
	}
}

func TestSequentialThinkingAndFetchPluginsStayAutonomousAndRestrictPipelineRoles(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	cases := []struct {
		plugin string
		skill  string
	}{
		{plugin: "sequential-thinking", skill: "skills/sequential-thinking-usage/SKILL.md"},
		{plugin: "fetch", skill: "skills/fetch-usage/SKILL.md"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.plugin, func(t *testing.T) {
			t.Parallel()
			pluginDir := filepath.Join(root, "plugins", tc.plugin)
			err := filepath.WalkDir(pluginDir, func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if entry.IsDir() {
					return nil
				}
				if strings.Contains(strings.ToLower(readDocFile(t, path)), "analyst") {
					t.Errorf("%s references analyst", path)
				}
				return nil
			})
			if err != nil {
				t.Fatalf("walk %s: %v", pluginDir, err)
			}

			skill := strings.ToLower(readDocFile(t, filepath.Join(pluginDir, tc.skill)))
			if !strings.Contains(skill, "запрещ") {
				t.Errorf("plugins/%s/%s does not prohibit use for pipeline roles", tc.plugin, tc.skill)
			}
			for _, role := range []string{"coder", "tester", "reviewer"} {
				if !strings.Contains(skill, role) {
					t.Errorf("plugins/%s/%s does not mention role %q", tc.plugin, tc.skill, role)
				}
			}
			if !strings.Contains(skill, "graceful degradation") {
				t.Errorf("plugins/%s/%s does not describe fallback without MCP", tc.plugin, tc.skill)
			}
		})
	}
}

func TestMemorySkillDeclaresGraphRules(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	skill := readDocFile(t, filepath.Join(root, "plugins", "memory", "skills", "memory-usage", "SKILL.md"))
	lower := strings.ToLower(skill)

	for _, entityType := range []string{"DomainEntity", "Module", "BusinessRule", "Decision", "Hypothesis"} {
		if !strings.Contains(skill, entityType) {
			t.Errorf("memory-usage SKILL.md does not declare entity type %q", entityType)
		}
	}
	for _, rule := range []string{"search-first", "search_nodes", "open_nodes", "read_graph", "1–3 атомарных"} {
		if !strings.Contains(lower, strings.ToLower(rule)) {
			t.Errorf("memory-usage SKILL.md does not declare rule %q", rule)
		}
	}
	for _, prohibition := range []string{"не копируй", "полный текст adr", "отчёт"} {
		if !strings.Contains(lower, prohibition) {
			t.Errorf("memory-usage SKILL.md does not prohibit duplicating ADR and reports (%q)", prohibition)
		}
	}
}
