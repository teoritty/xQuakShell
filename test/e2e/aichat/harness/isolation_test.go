//go:build e2e_ai

package harness_test

import (
	"os"
	"path/filepath"
	"testing"

	"xquakshell/test/e2e/aichat/harness"
)

// The harness reaches restore from more than one exit path: the deferred
// restore, and an interrupt handler that restores before os.Exit (which skips
// defers). A second restore that does a second pass is destructive rather than
// redundant - the data directory it removes is the developer's just put back,
// and the backup it would rename from no longer exists.
func TestIsolateRestoreIsSafeToCallTwice(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "build", "bin", "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatalf("seed data dir: %v", err)
	}
	vault := filepath.Join(data, "vault.age")
	if err := os.WriteFile(vault, []byte("the developer's vault"), 0o600); err != nil {
		t.Fatalf("seed vault: %v", err)
	}

	restore, err := harness.Isolate(root)
	if err != nil {
		t.Fatalf("Isolate: %v", err)
	}
	// The run creates its own throwaway data directory where the developer's was.
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatalf("run-time data dir: %v", err)
	}

	if err := restore(); err != nil {
		t.Fatalf("first restore: %v", err)
	}
	if err := restore(); err != nil {
		t.Errorf("second restore returned %v; it must be a no-op, not a second pass", err)
	}
	got, err := os.ReadFile(vault)
	if err != nil {
		t.Fatalf("the developer's vault is unreadable after a second restore: %v", err)
	}
	if string(got) != "the developer's vault" {
		t.Errorf("vault content = %q, want the harness to never touch it", got)
	}
}
