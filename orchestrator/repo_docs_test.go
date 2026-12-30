package orchestrator_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadmeDocumentsNewPluginsFlagsAndSections(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	readme := readDocFile(t, filepath.Join(root, "README.md"))

	sections := []string{
		"### 7. `memory` (опционально, `--memory`)",
		"### 8. `sequential-thinking` (опционально, `--sequential-thinking`)",
		"### 9. `fetch` (опционально, `--fetch`)",
		"### 10. `analyst` (опционально, `--analyst`)",
	}
	for _, section := range sections {
		if !strings.Contains(readme, section) {
			t.Errorf("README.md is missing section %q", section)
		}
	}

	flags := []string{"--analyst", "--memory", "--sequential-thinking", "--fetch"}
	for _, flag := range flags {
		if !strings.Contains(readme, "`"+flag+"`") {
			t.Errorf("README.md does not document flag %q", flag)
		}
	}

	directories := []string{"memory/", "sequential-thinking/", "fetch/", "analyst/"}
	for _, directory := range directories {
		if !strings.Contains(readme, directory) {
			t.Errorf("README.md repository tree is missing %q", directory)
		}
	}
}

func TestDocsIndexReferencesKnowledgeGraphAndAnalystADRs(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	docsDir := filepath.Join(root, "docs")
	index := readDocFile(t, filepath.Join(docsDir, "index.md"))

	cases := []struct {
		adr  string
		link string
	}{
		{adr: "0006", link: "adr/0006-knowledge-graph-memory-contract.md"},
		{adr: "0007", link: "adr/0007-analyst-analysis-workspace.md"},
	}
	for _, tc := range cases {
		if !strings.Contains(index, "]("+tc.link+")") {
			t.Errorf("docs/index.md does not reference ADR %s via %q", tc.adr, tc.link)
			continue
		}
		info, err := os.Stat(filepath.Join(docsDir, tc.link))
		if err != nil {
			t.Errorf("docs/index.md link %q does not resolve: %v", tc.link, err)
			continue
		}
		if info.IsDir() {
			t.Errorf("docs/index.md link %q points to a directory", tc.link)
		}
	}
}

func TestAnalystADRDocumentsSummaryOwnershipAndCreateTaskInvocation(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	adr := readDocFile(t, filepath.Join(root, "docs", "adr", "0007-analyst-analysis-workspace.md"))
	decision := extractDocumentSection(t, adr, "## Решение (Decision)", "## Альтернативы (Considered Options)")

	tokens := []string{
		"`summary.md`",
		"главный контекст",
		"строго валидированному пути",
		"дословно",
		"не создаёт, не изменяет и не удаляет `summary.md`",
		"Модельная инвокация `create-task`",
		"инструмент `Skill`",
		"`--no-create-task`",
	}
	for _, token := range tokens {
		if !strings.Contains(decision, token) {
			t.Errorf("ADR 0007 decision does not declare %q", token)
		}
	}
}

func TestAnalystDocumentationDescribesFinishCurrentSessionAndAutostart(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	cases := []struct {
		name       string
		path       string
		session    string
		extraToken string
	}{
		{name: "plugins-doc", path: filepath.Join(root, "docs", "plugins", "analyst.md"), session: "текущей сессии", extraToken: "отключает автозапуск"},
		{name: "analyst-docs-section", path: filepath.Join(root, "docs", "plugins", "analyst.md"), session: "текущей сессии", extraToken: "автозапуск"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			document := readDocFile(t, tc.path)
			for _, token := range []string{"/analyst:finish", tc.session, tc.extraToken, "`Skill`", "`--no-create-task`"} {
				if !strings.Contains(document, token) {
					t.Errorf("%s does not document %q", tc.path, token)
				}
			}
		})
	}
}

func TestDocsIndexDescribesUpdatedAnalystADR(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	docsDir := filepath.Join(root, "docs")
	index := readDocFile(t, filepath.Join(docsDir, "index.md"))
	line := documentLineContaining(t, index, "[0007 —")

	if !strings.Contains(line, "(adr/0007-analyst-analysis-workspace.md)") {
		t.Errorf("docs/index.md ADR 0007 entry does not link to the ADR: %s", line)
	}
	for _, token := range []string{"текущей сессии", "`summary.md`", "`/analyst:finish`", "модельная инвокация `create-task`"} {
		if !strings.Contains(line, token) {
			t.Errorf("docs/index.md ADR 0007 entry does not describe %q: %s", token, line)
		}
	}
	info, err := os.Stat(filepath.Join(docsDir, "adr", "0007-analyst-analysis-workspace.md"))
	if err != nil {
		t.Errorf("docs/index.md ADR 0007 link does not resolve: %v", err)
		return
	}
	if info.IsDir() {
		t.Error("docs/index.md ADR 0007 link points to a directory")
	}
}

func TestAgentsDocumentGitExceptionAndMCPAutonomy(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	agents := readDocFile(t, filepath.Join(root, "AGENTS.md"))

	if !strings.Contains(agents, ".ai-workspace/memory/knowledge-graph.jsonl") {
		t.Error("AGENTS.md does not name the versioned knowledge graph")
	}

	isolatedLines := 0
	for _, line := range strings.Split(agents, "\n") {
		if !strings.Contains(line, ".ai-workspace/") || !strings.Contains(line, "изолирован") {
			continue
		}
		isolatedLines++
		if !strings.Contains(strings.ToLower(line), "исключение") {
			t.Errorf("AGENTS.md claims the whole .ai-workspace is isolated: %s", strings.TrimSpace(line))
		}
	}
	if isolatedLines == 0 {
		t.Error("AGENTS.md does not describe the .ai-workspace isolation rule")
	}

	if !strings.Contains(agents, "автономны") {
		t.Error("AGENTS.md does not declare MCP plugins autonomous")
	}
	if !strings.Contains(agents, "graceful degradation") {
		t.Error("AGENTS.md does not describe graceful degradation without MCP")
	}

	restrictionLines := 0
	for _, line := range strings.Split(agents, "\n") {
		if !strings.Contains(line, "не предоставляются ролям") {
			continue
		}
		restrictionLines++
		for _, server := range []string{"`memory`", "`sequential-thinking`", "`fetch`"} {
			if !strings.Contains(line, server) {
				t.Errorf("AGENTS.md MCP restriction does not mention %s", server)
			}
		}
		for _, role := range []string{"`coder`", "`tester`", "`reviewer`"} {
			if !strings.Contains(line, role) {
				t.Errorf("AGENTS.md MCP restriction does not mention role %s", role)
			}
		}
	}
	if restrictionLines == 0 {
		t.Error("AGENTS.md does not restrict MCP tools for pipeline roles")
	}
}
