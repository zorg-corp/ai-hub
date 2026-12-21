package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReadmeDaemonFlagsMatchUsage(t *testing.T) {
	t.Parallel()
	documented := extractDaemonFlagsBlock(t, readReadmeFile(t))

	var buffer bytes.Buffer
	printDaemonUsage(&buffer)
	actual := strings.TrimSpace(buffer.String())

	if documented != actual {
		t.Fatalf("documented daemon flags do not match printDaemonUsage:\ndocumented:\n%s\nactual:\n%s", documented, actual)
	}
}

func readReadmeFile(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file path")
	}
	path := filepath.Join(filepath.Dir(file), "..", "..", "README.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func extractDaemonFlagsBlock(t *testing.T, document string) string {
	t.Helper()
	const marker = "Флаги `daemon`"
	start := strings.Index(document, marker)
	if start < 0 {
		t.Fatal("README.md does not document daemon flags")
	}
	rest := document[start:]

	open := strings.Index(rest, "```text\n")
	if open < 0 {
		t.Fatal("daemon flags block is not a text fence")
	}
	rest = rest[open+len("```text\n"):]

	end := strings.Index(rest, "\n```")
	if end < 0 {
		t.Fatal("daemon flags block is not closed")
	}
	return rest[:end]
}
