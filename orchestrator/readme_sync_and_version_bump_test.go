package orchestrator_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func workspaceRoot(t *testing.T) string {
	t.Helper()
	if root := strings.TrimSpace(os.Getenv("AI_WORKSPACE_ROOT")); root != "" {
		return root
	}
	return filepath.Dir(moduleRoot(t))
}

func noteRowStatus(t *testing.T, document string, id string) string {
	t.Helper()
	prefix := "| `" + id + "` | `"
	for _, line := range strings.Split(document, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		status, _, ok := strings.Cut(strings.TrimPrefix(line, prefix), "`")
		if !ok {
			t.Fatalf("note row %s has no closing status fence: %s", id, line)
		}
		return status
	}
	t.Fatalf("document is missing note row %s", id)
	return ""
}

func TestReadmesDescribeConsultAndSprintStatusContracts(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	readme := readDocFile(t, filepath.Join(root, "README.md"))
	analystReadme := readDocFile(t, filepath.Join(root, "plugins", "analyst", "README.md"))
	analystSection := extractDocumentSection(t, readme, "### 10. `analyst`", "\n---\n")
	analystEscalation := extractDocumentSection(t, analystReadme, "## Эскалация из `core-workflow`", "## Текущая сессия и интерактивный диалог")

	cases := []struct {
		name     string
		document string
		tokens   []string
	}{
		{
			name:     "root-readme-consult",
			document: analystSection,
			tokens: []string{
				"выжимки Worker",
				"`ANSWER_BEGIN`/`ANSWER_END`",
				"короткий живой разговорный ответ",
				"без канцелярских заголовков и номеров строк",
				"`RESPONSE_BEGIN`/`RESPONSE_END`",
				"меню из четырёх вариантов",
				"`--no-menu`",
				"исключительно для `core-workflow:create-task`",
			},
		},
		{
			name:     "analyst-readme-consult",
			document: documentLineContaining(t, analystReadme, "| `/analyst:consult` |"),
			tokens: []string{
				"короткий живой разговорный ответ",
				"`ANSWER_BEGIN`/`ANSWER_END`",
				"без канцелярских заголовков и номеров строк",
				"меню из четырёх вариантов",
				"переход в живое обсуждение `/analyst:discuss`",
				"`--no-menu`",
				"строго для `core-workflow:create-task`",
			},
		},
		{
			name:     "root-readme-sprint-status",
			document: documentLineContaining(t, readme, "`/core-workflow:sprint-status"),
			tokens:   []string{"read-only по задачам и отчётам", "`notes.md`", "`/analyst:consult`", "четырёх вариантов"},
		},
		{
			name:     "analyst-readme-sprint-status",
			document: documentLineContaining(t, analystEscalation, "- `sprint-status`"),
			tokens:   []string{"четырёх вариантов", "--report", "`--task`"},
		},
		{
			name:     "root-readme-escalation",
			document: documentLineContaining(t, analystSection, "Эскалация из `core-workflow`"),
			tokens:   []string{"`create-task`", "`run-task`", "`run-sprint`", "`sprint-status`", "`--no-menu`", "шаг продолжается без ошибки"},
		},
		{
			name:     "analyst-readme-escalation",
			document: analystEscalation,
			tokens:   []string{"`create-task`", "`run-task`", "`run-sprint`", "`sprint-status`", "`--no-menu`", "шаг продолжается без ошибки"},
		},
		{
			name:     "root-readme-pointer-writers",
			document: documentLineContaining(t, analystSection, "Текущая сессия и диалог"),
			tokens:   []string{"`/analyst:discuss`", "`/analyst:finish`", "`/analyst:resume`", "`/analyst:impact-analysis`", "`/analyst:consult`", "`/analyst:to-task`", "`/analyst:status` только читает"},
		},
		{
			name:     "analyst-readme-pointer-writers",
			document: documentLineContaining(t, analystReadme, "Указатель обновляют"),
			tokens:   []string{"`discuss`", "`finish`", "`resume`", "`impact-analysis`", "`consult`", "`to-task`", "`status` только читает"},
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, token := range tc.tokens {
				if !strings.Contains(tc.document, token) {
					t.Errorf("%s does not describe %q", tc.name, token)
				}
			}
		})
	}
}

func TestReadmesDescribeConsultLiveAnswerInContractOrder(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	want := []string{
		"главный вывод",
		"2–3 риска",
		"принятые по умолчанию решения",
		"1–2 развилки с последствиями",
	}
	cases := []struct {
		name   string
		path   string
		marker string
	}{
		{name: "root-readme", path: filepath.Join(root, "README.md"), marker: "`consult` — модельно-инвокабельный one-shot"},
		{name: "analyst-readme", path: filepath.Join(root, "plugins", "analyst", "README.md"), marker: "| `/analyst:consult` |"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			line := documentLineContaining(t, readDocFile(t, tc.path), tc.marker)
			const prefix = "живой разговорный ответ ("
			start := strings.Index(line, prefix)
			if start < 0 {
				t.Fatalf("%s does not open the consult live answer list", tc.name)
			}
			rest := line[start+len(prefix):]
			end := strings.Index(rest, ")")
			if end < 0 {
				t.Fatalf("%s does not close the consult live answer list", tc.name)
			}
			parts := strings.Split(rest[:end], ", ")
			if len(parts) != len(want) {
				t.Fatalf("%s lists %d consult answer parts, want %d: %v", tc.name, len(parts), len(want), parts)
			}
			for i := range want {
				if parts[i] != want[i] {
					t.Errorf("%s consult answer part %d = %q, want %q", tc.name, i+1, parts[i], want[i])
				}
			}
			if strings.Contains(strings.ToLower(rest[:end]), "относительные ссылки") {
				t.Errorf("%s lists relative links among the consult answer parts", tc.name)
			}
			if !strings.Contains(rest[end:], "Относительные ссылки") {
				t.Errorf("%s does not state the relative-links requirement outside the consult answer list", tc.name)
			}
			for _, removed := range []string{
				"1. Суть и картина мира",
				"2. Пограничные случаи",
				"3. Решено по умолчанию",
				"4. Развилки",
				"Смысловые ветки продолжения",
			} {
				if strings.Contains(line, removed) {
					t.Errorf("%s still lists forbidden consult block %q", tc.name, removed)
				}
			}
		})
	}
}

func TestAnalystReleaseVersionIsSyncedAcrossManifestsAndVersionTests(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	const version = "1.8.2"
	for _, manifest := range []string{".claude-plugin", ".cursor-plugin"} {
		path := filepath.Join(root, "plugins", "analyst", manifest, "plugin.json")
		if got := readPluginManifestVersion(t, path); got != version {
			t.Errorf("%s version = %q, want %q", path, got, version)
		}
	}
	handoff := extractDocumentSection(t, readDocFile(t, filepath.Join(moduleRoot(t), "plugins_analyst_handoff_docs_test.go")), "\nfunc TestAnalystManifestsDeclareHandoffReleaseVersion(t *testing.T) {", "\nfunc ")
	if !strings.Contains(handoff, `"`+version+`"`) {
		t.Errorf("TestAnalystManifestsDeclareHandoffReleaseVersion does not pin version %q", version)
	}
	increment := extractDocumentSection(t, readDocFile(t, filepath.Join(moduleRoot(t), "readme_sync_and_version_bump_test.go")), "\nfunc TestAnalystAndCoreWorkflowManifestsDeclareIncrementVersions(t *testing.T) {", "\nfunc ")
	line := documentLineContaining(t, increment, `{plugin: "analyst",`)
	if !strings.Contains(line, `version: "`+version+`"`) {
		t.Errorf("TestAnalystAndCoreWorkflowManifestsDeclareIncrementVersions analyst case = %q, want version %q", strings.TrimSpace(line), version)
	}
}

func TestReadmesUseFallbackWordingAndRunSprintTaskEscalation(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))

	for _, rel := range []string{"README.md", filepath.Join("plugins", "analyst", "README.md"), filepath.Join("project-skeleton", "AGENTS.md")} {
		document := readDocFile(t, filepath.Join(root, rel))
		if !strings.Contains(document, "шаг продолжается без ошибки") {
			t.Errorf("%s does not use the fallback wording", rel)
		}
		if strings.Contains(document, "конвейер продолжается") {
			t.Errorf("%s keeps the stale fallback wording", rel)
		}
	}

	cases := []struct {
		name   string
		path   string
		marker string
	}{
		{name: "root-readme", path: filepath.Join(root, "README.md"), marker: "`/core-workflow:run-sprint [sprint-id]`"},
		{name: "analyst-readme", path: filepath.Join(root, "plugins", "analyst", "README.md"), marker: "- `run-sprint`"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			line := documentLineContaining(t, readDocFile(t, tc.path), tc.marker)
			for _, token := range []string{"`--task`", "--report", "отчёта ещё нет"} {
				if !strings.Contains(line, token) {
					t.Errorf("%s run-sprint description does not mention %q: %s", tc.name, token, strings.TrimSpace(line))
				}
			}
		})
	}
}

func TestSprintReportResolvesNote04AndKeepsNote09AsTechDebt(t *testing.T) {
	t.Parallel()
	root := workspaceRoot(t)
	path := filepath.Join(root, ".ai-workspace", "reports", "sprint-05", "sprint-report.md")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("sprint-05 report is unavailable: %v", err)
	}
	report := readDocFile(t, path)

	if got := noteRowStatus(t, report, "NOTE-04"); got != "resolved" {
		t.Errorf("NOTE-04 status = %q, want %q", got, "resolved")
	}
	note04 := documentLineContaining(t, report, "| `NOTE-04` |")
	if !strings.Contains(note04, "принятое поведение") {
		t.Errorf("NOTE-04 is not recorded as accepted behaviour: %s", strings.TrimSpace(note04))
	}

	if got := noteRowStatus(t, report, "NOTE-09"); got != "open" {
		t.Errorf("NOTE-09 status = %q, want %q", got, "open")
	}
	note09 := documentLineContaining(t, report, "| `NOTE-09` |")
	if !strings.Contains(note09, "техдолг") {
		t.Errorf("NOTE-09 is not recorded as technical debt: %s", strings.TrimSpace(note09))
	}

	t.Run("sprint-04-history-untouched", func(t *testing.T) {
		t.Parallel()
		archives, err := filepath.Glob(filepath.Join(root, ".ai-workspace", "archive", "*_sprint-04", "summary.md"))
		if err != nil {
			t.Fatalf("locate sprint-04 archive: %v", err)
		}
		if len(archives) == 0 {
			t.Skip("sprint-04 archive is unavailable")
		}
		for _, archive := range archives {
			history := readDocFile(t, archive)
			for _, id := range []string{"NOTE-03", "NOTE-04", "NOTE-09"} {
				if got := noteRowStatus(t, history, id); got != "open" {
					t.Errorf("%s status = %q in the sprint-04 archive, want %q", id, got, "open")
				}
			}
			if got := noteRowStatus(t, history, "NOTE-10"); got != "resolved" {
				t.Errorf("NOTE-10 status = %q in the sprint-04 archive, want %q", got, "resolved")
			}
			note09 := documentLineContaining(t, history, "| `NOTE-09` |")
			if !strings.Contains(note09, "Отчёт `coder` по задаче `0005`") {
				t.Errorf("sprint-04 NOTE-09 text was rewritten: %s", strings.TrimSpace(note09))
			}
		}
	})
}

func TestReadmesDescribeArchiveSummaryWriterContract(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	readme := readDocFile(t, filepath.Join(root, "README.md"))
	line := documentLineContaining(t, readme, "`/core-workflow:archive-sprint [sprint-id]`")

	for _, token := range []string{
		"субагент `architect`",
		"`SUMMARY_BEGIN`/`SUMMARY_END`",
		"главный контекст",
		"`Write`",
		"archive/YYYY-MM_<sprint-id>/",
		"останавливается без переноса артефактов",
	} {
		if !strings.Contains(line, token) {
			t.Errorf("README archive-sprint description does not mention %q: %s", token, strings.TrimSpace(line))
		}
	}
}

func TestDocsIndexAndPluginAuthoringDescribeDialogueStyleContract(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))

	rules := readDocFile(t, filepath.Join(root, ".claude", "rules", "plugin-authoring.md"))
	consult := extractDocumentSection(t, rules, "`consult` модельно-инвокабелен", "Флаг `--no-menu` подавляет меню `consult`")
	for _, token := range []string{
		"меню из четырёх вариантов",
		"`/analyst:discuss --session=<идентификатор>`",
		"`plugins/analyst/rules/dialogue-style.md`",
		"`RESPONSE_BEGIN`/`RESPONSE_END`",
		"`ANSWER_BEGIN`/`ANSWER_END`",
	} {
		if !strings.Contains(consult, token) {
			t.Errorf("plugin-authoring.md consult contract does not describe %q", token)
		}
	}
	if strings.Contains(consult, "меню из трёх вариантов") {
		t.Error("plugin-authoring.md still describes the three-item consult menu")
	}

	const link = "adr/0013-analyst-dialogue-style.md"
	index := readDocFile(t, filepath.Join(root, "docs", "index.md"))
	line := documentLineContaining(t, index, "[0013 —")
	if !strings.Contains(line, "]("+link+")") {
		t.Errorf("docs/index.md ADR 0013 entry does not link to the ADR: %s", line)
	}
	for _, token := range []string{"`rules/dialogue-style.md`", "`RESPONSE_BEGIN`/`RESPONSE_END`", "`/analyst:discuss`", "1.7.0"} {
		if !strings.Contains(line, token) {
			t.Errorf("docs/index.md ADR 0013 entry does not describe %q: %s", token, line)
		}
	}
	info, err := os.Stat(filepath.Join(root, "docs", link))
	if err != nil {
		t.Errorf("docs/index.md ADR 0013 link does not resolve: %v", err)
	} else if info.IsDir() {
		t.Error("docs/index.md ADR 0013 link points to a directory")
	}
}

func TestAnalystAndCoreWorkflowManifestsDeclareIncrementVersions(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	cases := []struct {
		plugin  string
		version string
	}{
		{plugin: "core-workflow", version: "1.19.4"},
		{plugin: "analyst", version: "1.8.2"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.plugin, func(t *testing.T) {
			t.Parallel()
			for _, manifest := range []string{".claude-plugin", ".cursor-plugin"} {
				path := filepath.Join(root, "plugins", tc.plugin, manifest, "plugin.json")
				if got := readPluginManifestVersion(t, path); got != tc.version {
					t.Errorf("%s version = %q, want %q", path, got, tc.version)
				}
			}
		})
	}
}

func TestReadmesAvoidAbsoluteLinks(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	for _, rel := range []string{"README.md", filepath.Join("plugins", "analyst", "README.md")} {
		document := readDocFile(t, filepath.Join(root, rel))
		if strings.Contains(document, "file://") {
			t.Errorf("%s contains an absolute file URL", rel)
		}
		for _, match := range markdownLinkPattern.FindAllStringSubmatch(document, -1) {
			target := match[1]
			if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			if strings.HasPrefix(target, "/") {
				t.Errorf("%s contains an absolute link target %q", rel, match[1])
			}
		}
	}
}
