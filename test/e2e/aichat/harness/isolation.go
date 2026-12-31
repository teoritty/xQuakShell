//go:build e2e_ai

// Data-directory isolation for the e2e-ai harness. build/bin/data - the
// developer's real vault, audit db and plugins - is renamed aside for the run
// and moved back on every exit path. The backup is never read or deleted by
// anything here; the only tree removed is the one the run itself created
// (throwaway vault, fake credentials). A sentinel file records an unfinished
// run so the next one refuses to guess: an ambiguous state is reported with
// exact paths and left for a human.
package harness

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func dataPaths(root string) (data, sentinel string) {
	bin := filepath.Join(root, "build", "bin")
	return filepath.Join(bin, "data"), filepath.Join(bin, ".e2e-ai-active")
}

// ClearStale handles the one crash the deferred restore cannot cover: a run
// killed hard enough that no defer ran. If the interrupted run left a sentinel
// naming its backup, and nothing has since claimed the data directory, the
// backup is moved back. Anything more ambiguous than that is refused and left
// untouched for a human, because guessing here is how a vault gets lost.
func ClearStale(root string) error {
	data, sentinel := dataPaths(root)
	raw, err := os.ReadFile(sentinel)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read isolation sentinel: %w", err)
	}
	backup := strings.TrimSpace(string(raw))
	if backup == "" {
		return fmt.Errorf("isolation sentinel %s is empty; resolve by hand", sentinel)
	}
	_, berr := os.Stat(backup)
	_, derr := os.Stat(data)
	switch {
	case berr != nil:
		return fmt.Errorf("isolation sentinel names %s, which does not exist; resolve by hand", backup)
	case derr == nil:
		return fmt.Errorf("a previous run left its backup at %s while a data directory also exists at %s; move the backup into place by hand — this harness never deletes backups", backup, data)
	default:
		if err := os.Rename(backup, data); err != nil {
			return fmt.Errorf("restore stale backup %s: %w", backup, err)
		}
		os.Remove(sentinel)
		fmt.Fprintf(os.Stderr, "e2e-ai: restored %s from an interrupted previous run\n", data)
		return nil
	}
}

// Isolate moves the developer's data directory aside and returns the restore.
// The restore runs exactly once no matter how many exit paths call it (defer
// plus interrupt handler): a second pass would remove the data directory the
// first pass just put back, and rename back from a backup that no longer
// exists - that is how a developer's vault gets deleted. Later calls report
// the first call's result, so a failed restore stays visible without being
// repeated.
func Isolate(root string) (func() error, error) {
	data, sentinel := dataPaths(root)
	if _, err := os.Stat(data); err != nil {
		return func() error { return nil }, nil
	}
	backup := fmt.Sprintf("%s.e2e-backup-%s", data, time.Now().UTC().Format("20060102T150405Z"))
	if err := os.Rename(data, backup); err != nil {
		return nil, fmt.Errorf("rename %s aside: %w", data, err)
	}
	if err := os.WriteFile(sentinel, []byte(backup), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "e2e-ai: warning: cannot write isolation sentinel: %v\n", err)
	}
	var once sync.Once
	var restoreErr error
	return func() error {
		once.Do(func() {
			if err := removeTreeRetry(data); err != nil {
				restoreErr = fmt.Errorf("remove the run's data dir %s: %w (backup still at %s)", data, err, backup)
				return
			}
			if err := renameRetry(backup, data); err != nil {
				restoreErr = fmt.Errorf("restore %s from %s: %w (backup preserved at %s)", data, backup, err, backup)
				return
			}
			if err := os.Remove(sentinel); err != nil && !errors.Is(err, os.ErrNotExist) {
				fmt.Fprintf(os.Stderr, "e2e-ai: warning: remove isolation sentinel: %v\n", err)
			}
		})
		return restoreErr
	}, nil
}

// Windows lets a file handle linger a moment after the process tree is killed;
// both renames retry briefly rather than declaring a restorable state lost.
func renameRetry(from, to string) error {
	var last error
	for i := 0; i < 40; i++ {
		if err := os.Rename(from, to); err == nil {
			return nil
		} else {
			last = err
		}
		time.Sleep(250 * time.Millisecond)
	}
	return last
}

func removeTreeRetry(path string) error {
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	var last error
	for i := 0; i < 40; i++ {
		if err := os.RemoveAll(path); err == nil {
			return nil
		} else {
			last = err
		}
		time.Sleep(250 * time.Millisecond)
	}
	return last
}
