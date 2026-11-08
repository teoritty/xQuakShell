package wails

import (
	"context"
	"sync"
	"testing"
)

// recordMainEmits swaps the Wails emitter for one that records, so a test can see what reached
// the main window. Tests in this package do not run in parallel with each other's swaps.
func recordMainEmits(t *testing.T) *[]string {
	t.Helper()
	var mu sync.Mutex
	got := []string{}
	prev := wailsEmit
	wailsEmit = func(_ context.Context, name string, _ ...any) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, name)
	}
	t.Cleanup(func() { wailsEmit = prev })
	return &got
}

func TestEmitReachesTheEventSinkAndTheMainWindow(t *testing.T) {
	main := recordMainEmits(t)
	a := &AppAPI{ctx: context.Background()}
	var sunk []string
	a.SetEventSink(func(name string, _ any) bool {
		sunk = append(sunk, name)
		return false
	})

	a.emit(EventVaultLocked, nil)
	a.emit(EventSessionStateChanged, nil)

	if len(sunk) != 2 || sunk[0] != EventVaultLocked || sunk[1] != EventSessionStateChanged {
		t.Errorf("sink saw %v; every emitted event must be offered to detached windows", sunk)
	}
	if len(*main) != 2 {
		t.Errorf("main window saw %v; an event the sink did not consume must still reach it", *main)
	}
}

func TestEmitConsumedBySinkSkipsTheMainWindow(t *testing.T) {
	main := recordMainEmits(t)
	a := &AppAPI{ctx: context.Background()}
	a.SetEventSink(func(name string, _ any) bool { return name == EventTerminalOutput })

	a.emit(EventTerminalOutput, TerminalOutputPayload{SessionID: "s1"})
	a.emit(EventPingUpdated, nil)

	if len(*main) != 1 || (*main)[0] != EventPingUpdated {
		t.Fatalf("main window saw %v, want only %s; output owned by a detached window must not also "+
			"pile up in the main window, or it is replayed twice when the tab returns", *main, EventPingUpdated)
	}
}

func TestEmitWithoutSinkOrContextIsSafe(t *testing.T) {
	a := &AppAPI{}
	// Before startup there is neither a Wails context nor a sink; events raised that early
	// (a plugin publishing state while the app boots) must be dropped, not panic.
	a.emit(EventPingUpdated, nil)
}
