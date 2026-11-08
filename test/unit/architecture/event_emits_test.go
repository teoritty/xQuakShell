package architecture_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xquakshell/test/unit/architecture"
)

func TestEventEmitsGoThroughTheFunnel(t *testing.T) {
	repoRoot, err := findRepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	issues, err := architecture.CheckEventEmits(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range issues {
		t.Error(issue.String())
	}
}

func TestCheckEventEmitsFlagsARawEmit(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "internal", "presentation", "wails")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, src string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("emit.go", "package wails\nimport wailsrt \"github.com/wailsapp/wails/v2/pkg/runtime\"\nfunc f() { wailsrt.EventsEmit(nil, \"x\") }\n")
	write("handlers_x.go", "package wails\nimport wailsrt \"github.com/wailsapp/wails/v2/pkg/runtime\"\nfunc g() { wailsrt.EventsEmit(nil, \"y\") }\n")

	issues, err := architecture.CheckEventEmits(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 1 || !strings.Contains(issues[0].File, "handlers_x.go") {
		t.Fatalf("issues = %v, want exactly one in handlers_x.go; emit.go is the funnel and is allowed", issues)
	}
}
