package store_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

type parsedTaskFile struct {
	Header map[string]any
	Body   string
}

func newWorkspace(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(filepath.Join("testdata", "workspace"))); err != nil {
		t.Fatalf("copy workspace fixture: %v", err)
	}
	return root
}

func readTaskFile(t *testing.T, path string) parsedTaskFile {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read task file %s: %v", path, err)
	}
	header, body, err := splitTestFrontMatter(data)
	if err != nil {
		t.Fatalf("split front matter %s: %v", path, err)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal(header, &parsed); err != nil {
		t.Fatalf("parse front matter %s: %v", path, err)
	}
	return parsedTaskFile{Header: parsed, Body: string(body)}
}

func splitTestFrontMatter(data []byte) ([]byte, []byte, error) {
	lines := bytes.SplitAfter(data, []byte("\n"))
	if len(lines) < 2 || string(bytes.TrimSpace(lines[0])) != "---" {
		return nil, nil, os.ErrInvalid
	}
	var header bytes.Buffer
	for index := 1; index < len(lines); index++ {
		if string(bytes.TrimSpace(lines[index])) == "---" {
			var body bytes.Buffer
			for rest := index + 1; rest < len(lines); rest++ {
				body.Write(lines[rest])
			}
			return header.Bytes(), body.Bytes(), nil
		}
		header.Write(lines[index])
	}
	return nil, nil, os.ErrInvalid
}

func taskPath(root string, sprint string, role string, name string) string {
	return filepath.Join(root, ".ai-workspace", "tasks", sprint, role, name)
}

func eventsPath(root string) string {
	return filepath.Join(root, ".ai-workspace", "events.jsonl")
}
