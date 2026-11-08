package wails

import (
	"sync"
	"testing"
)

func TestEmitReachesTheEventSink(t *testing.T) {
	a := &AppAPI{}
	var mu sync.Mutex
	var got []string
	a.SetEventSink(func(name string, data any) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, name)
	})

	a.emit(EventVaultLocked, nil)
	a.emit(EventTerminalOutput, TerminalOutputPayload{SessionID: "s1"})

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[0] != EventVaultLocked || got[1] != EventTerminalOutput {
		t.Fatalf("sink saw %v, want [%s %s]; every emitted event must reach detached windows",
			got, EventVaultLocked, EventTerminalOutput)
	}
}

func TestEmitWithoutSinkOrContextIsSafe(t *testing.T) {
	a := &AppAPI{}
	// Before startup there is neither a Wails context nor a sink; events raised that early
	// (a plugin publishing state while the app boots) must be dropped, not panic.
	a.emit(EventPingUpdated, nil)
}
