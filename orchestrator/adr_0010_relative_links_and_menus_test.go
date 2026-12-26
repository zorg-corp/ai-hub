package orchestrator_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func adrDocumentPath(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join(filepath.Dir(moduleRoot(t)), "docs", "adr", name)
}

func TestADR0010DocumentsContextDecisionAlternativesConsequences(t *testing.T) {
	t.Parallel()
	adr := readDocFile(t, adrDocumentPath(t, "0010-relative-links-and-analyst-menus.md"))

	for _, section := range []string{
		"## Контекст (Context)",
		"## Решение (Decision)",
		"## Альтернативы (Considered Options)",
		"## Последствия (Consequences)",
	} {
		if !strings.Contains(adr, section) {
			t.Errorf("ADR 0010 is missing section %q", section)
		}
	}

	decision := extractDocumentSection(t, adr, "## Решение (Decision)", "## Альтернативы (Considered Options)")
	decisions := []struct {
		name   string
		tokens []string
	}{
		{name: "relative-links", tokens: []string{"SUMMARY_PATH", "от корня проекта"}},
		{name: "resolve-bases", tokens: []string{"`WORKSPACE_ROOT`", "`cwd`"}},
		{name: "run-sprint-menu", tokens: []string{"`run-sprint`", "(Recommended)"}},
		{name: "sprint-status-menu", tokens: []string{"`sprint-status`", "read-only"}},
		{name: "consult-contract", tokens: []string{"`ANSWER_BEGIN`/`ANSWER_END`", "`core-workflow:create-task`", "`--no-menu`"}},
	}
	for _, d := range decisions {
		for _, token := range d.tokens {
			if !strings.Contains(decision, token) {
				t.Errorf("ADR 0010 decision %q does not declare %q", d.name, token)
			}
		}
	}
}

var absolutePathPattern = regexp.MustCompile(`(^|[^A-Za-z0-9_.-])/(home|Users|tmp|var|opt|mnt|root|etc|usr)/`)

func TestADR0010AvoidsAbsolutePaths(t *testing.T) {
	t.Parallel()
	adr := readDocFile(t, adrDocumentPath(t, "0010-relative-links-and-analyst-menus.md"))

	if strings.Contains(adr, "file://") {
		t.Error("ADR 0010 contains an absolute file URL")
	}
	for number, line := range strings.Split(adr, "\n") {
		if absolutePathPattern.MatchString(line) {
			t.Errorf("ADR 0010 line %d contains an absolute path: %s", number+1, strings.TrimSpace(line))
		}
	}
	for _, match := range markdownLinkPattern.FindAllStringSubmatch(adr, -1) {
		target := match[1]
		if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
			continue
		}
		if strings.HasPrefix(target, "/") {
			t.Errorf("ADR 0010 contains an absolute link target %q", match[1])
		}
	}
	if !strings.Contains(adr, "SUMMARY_PATH") {
		t.Error("ADR 0010 does not declare the SUMMARY_PATH marker")
	}
}

func TestADRsReferenceADR0010AndKeepAcceptedStatus(t *testing.T) {
	t.Parallel()
	cases := []struct {
		file string
		refs int
	}{
		{file: "0003-orchestrator-interactive-planning.md", refs: 1},
		{file: "0007-analyst-analysis-workspace.md", refs: 1},
		{file: "0008-create-task-interactive-menus.md", refs: 1},
		{file: "0009-analyst-escalation-from-core-workflow.md", refs: 2},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.file, func(t *testing.T) {
			t.Parallel()
			adr := readDocFile(t, adrDocumentPath(t, tc.file))
			if got := strings.Count(adr, "Уточнение (ADR 0010)"); got != tc.refs {
				t.Errorf("%s has %d ADR 0010 refinements, want %d", tc.file, got, tc.refs)
			}
			if !strings.Contains(adr, "* **Статус:** Accepted") {
				t.Errorf("%s does not keep the Accepted status", tc.file)
			}
			if strings.Contains(adr, "Superseded") {
				t.Errorf("%s unexpectedly marks the decision as Superseded", tc.file)
			}
			refinement := documentLineContaining(t, adr, "Уточнение (ADR 0010)")
			if !strings.Contains(refinement, "ADR 0010") {
				t.Errorf("%s refinement does not reference ADR 0010: %s", tc.file, refinement)
			}
		})
	}
}

func TestDocsIndexAndPluginAuthoringDocumentConsultContract(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(moduleRoot(t))
	index := readDocFile(t, filepath.Join(root, "docs", "index.md"))

	const link = "adr/0010-relative-links-and-analyst-menus.md"
	line := documentLineContaining(t, index, "[0010 —")
	if !strings.Contains(line, "]("+link+")") {
		t.Errorf("docs/index.md ADR 0010 entry does not link to the ADR: %s", line)
	}
	info, err := os.Stat(filepath.Join(root, "docs", link))
	if err != nil {
		t.Errorf("docs/index.md ADR 0010 link does not resolve: %v", err)
	} else if info.IsDir() {
		t.Error("docs/index.md ADR 0010 link points to a directory")
	}

	rules := readDocFile(t, filepath.Join(root, ".claude", "rules", "plugin-authoring.md"))
	for _, token := range []string{
		"`Skill` входит в `allowed-tools` `consult` строго для `core-workflow:create-task`",
		"`--no-menu`",
		"`ANSWER_BEGIN`/`ANSWER_END`",
		"сжатую фактологическую выжимку",
		"Synthesizer",
		"короткий живой разговорный ответ",
	} {
		if !strings.Contains(rules, token) {
			t.Errorf("plugin-authoring.md does not describe consult token %q", token)
		}
	}
}
