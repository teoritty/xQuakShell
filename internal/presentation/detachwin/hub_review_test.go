package detachwin

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

// Regressions from the branch review: each test names the way a tab could get stuck, be lost, or
// hold the vault lock open.

func readyPeer(t *testing.T, h *harness, tab string) *peer {
	t.Helper()
	p := h.detach(t, tab)
	p.expectInit()
	p.send(Frame{Kind: KindControl, Method: ControlReady})
	return p
}

func TestHubReturnAllIsBoundedWithSeveralSilentWindows(t *testing.T) {
	h := newHarness(t)
	readyPeer(t, h, "s1")
	readyPeer(t, h, "s2")
	readyPeer(t, h, "s3") // none of them answers the snapshot request

	done := make(chan struct{})
	go func() {
		h.hub.ReturnAll()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("ReturnAll hung on silent windows; the vault lock waits on it and would never complete")
	}
	if n := len(h.hub.Detached()); n != 0 {
		t.Errorf("%d tabs still detached after ReturnAll", n)
	}
}

func TestHubPrepareWithoutDetachExpires(t *testing.T) {
	h := newHarness(t)
	if err := h.hub.Prepare("s1"); err != nil {
		t.Fatal(err)
	}
	h.hub.Sink("TerminalOutput", output{SessionID: "s1", Output: "held"})
	got := h.main.waitFor(t, "TerminalOutput").data.(output)
	if got.Output != "held" {
		t.Errorf("released %q, want the held output back in the main window", got.Output)
	}
	if err := h.hub.Prepare("s1"); err != nil {
		t.Errorf("Prepare after the lapse = %v; a lapsed preparation must not block the next attempt", err)
	}
}

func TestHubCancelReleasesHeldOutput(t *testing.T) {
	h := newHarness(t)
	if err := h.hub.Prepare("s1"); err != nil {
		t.Fatal(err)
	}
	h.hub.Sink("TerminalOutput", output{SessionID: "s1", Output: "held"})
	h.hub.Cancel("s1")
	if got := h.main.waitFor(t, "TerminalOutput").data.(output); got.Output != "held" {
		t.Errorf("released %q, want the held output", got.Output)
	}
	if h.hub.Sink("TerminalOutput", output{SessionID: "s1", Output: "live"}) {
		t.Error("output after Cancel was still held back; the tab never left the main window")
	}
	h.hub.Cancel("s1") // a second cancel, or one for a tab that has a window, is a no-op
}

func TestHubReturnWithoutAnAnswerFallsBack(t *testing.T) {
	h := newHarness(t)
	p := readyPeer(t, h, "s1")
	p.send(Frame{Kind: KindControl, Method: ControlReturn})
	if f := p.read(); f.Method != ControlSnapshot {
		t.Fatalf("got %+v, want the snapshot request", f)
	}
	// The window never answers: its snapshot was too large to send, or its view was gone.
	ret := h.main.waitFor(t, EventTabReturned).data.(ReturnedTab)
	if string(ret.Snapshot) != `{"terminal":"S0"}` {
		t.Errorf("returned with %s, want the snapshot the hub held", ret.Snapshot)
	}
}

func TestHubQueuesBroadcastsUntilReady(t *testing.T) {
	h := newHarness(t)
	p := h.detach(t, "s1")
	p.expectInit()
	// The session closes while the window is still starting.
	h.hub.Sink("SessionStateChanged", map[string]string{"sessionId": "s1", "state": "closed"})
	p.send(Frame{Kind: KindControl, Method: ControlReady})
	if f := p.read(); f.Event != "SessionStateChanged" {
		t.Fatalf("first frame after ready = %+v, want the state change it missed while starting", f)
	}
}

// blockingLauncher holds Launch until released, so Stop can land while a window is being created.
type blockingLauncher struct {
	*fakeLauncher
	release chan struct{}
}

func (b *blockingLauncher) Launch() (Child, error) {
	<-b.release
	return b.fakeLauncher.Launch()
}

func TestHubStopDuringLaunchKillsTheNewWindow(t *testing.T) {
	bl := &blockingLauncher{fakeLauncher: newFakeLauncher(), release: make(chan struct{})}
	hub := NewHub(HubOptions{Launcher: bl, Dispatcher: NewDispatcher(&fakeTarget{}, nil), ToMain: func(string, any) {}})
	if err := hub.Prepare("s1"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = hub.Detach(DetachRequest{TabID: "s1"})
	}()
	time.Sleep(50 * time.Millisecond)
	hub.Stop()
	close(bl.release)
	wg.Wait()
	bl.mu.Lock()
	defer bl.mu.Unlock()
	if len(bl.children) != 1 || !bl.children[0].killed.Load() {
		t.Error("a window launched while the application was stopping was left running")
	}
}

// orderTarget records the order its input method runs in, with the first call slowed down so a
// concurrent dispatcher would overtake it.
type orderTarget struct {
	mu  sync.Mutex
	got []string
}

func (o *orderTarget) SendTerminalInput(_ string, data string, _ string) error {
	if data == "a" {
		time.Sleep(60 * time.Millisecond)
	}
	o.mu.Lock()
	o.got = append(o.got, data)
	o.mu.Unlock()
	return nil
}

func TestHubKeepsInputCallsInOrder(t *testing.T) {
	launch, main := newFakeLauncher(), newMainRecorder()
	target := &orderTarget{}
	hub := NewHub(HubOptions{Launcher: launch, Dispatcher: NewDispatcher(target, nil), ToMain: main.emit,
		OrderedMethods: []string{"SendTerminalInput"}})
	t.Cleanup(hub.Stop)
	_ = hub.Prepare("s1")
	_ = hub.Detach(DetachRequest{TabID: "s1"})
	p := launch.nextPeer(t)
	p.expectInit()
	for i, key := range []string{"a", "b", "c"} {
		args := []json.RawMessage{json.RawMessage(`"s1"`), json.RawMessage(`"` + key + `"`), json.RawMessage(`""`)}
		p.send(Frame{Kind: KindCall, ID: uint64(i + 1), Method: "SendTerminalInput", Args: args})
	}
	for range 3 {
		p.read()
	}
	target.mu.Lock()
	defer target.mu.Unlock()
	if strings.Join(target.got, "") != "abc" {
		t.Errorf("keystrokes reached the session as %q, want \"abc\"; typing must not reorder", strings.Join(target.got, ""))
	}
}

func TestHubDispatchErrorsAreUserSafe(t *testing.T) {
	h := newHarness(t)
	p := h.detach(t, "s1")
	p.expectInit()
	p.send(Frame{Kind: KindCall, ID: 5, Method: "NoSuchMethod"})
	f := p.read()
	if f.Error == "" || strings.Contains(f.Error, "detachwin") || strings.Contains(f.Error, "NoSuchMethod") {
		t.Errorf("error shown to the user = %q; internal names and package prefixes must not reach the UI", f.Error)
	}
}

