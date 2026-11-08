package detachwin

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"testing"
	"time"
)

type linkHarness struct {
	link   *childLink
	parent *peer // the main process's end, driven by the test
	mu     sync.Mutex
	events []string
	data   []string
	quit   chan struct{}
}

func newLinkHarness(t *testing.T) *linkHarness {
	t.Helper()
	childSide, parentSide := net.Pipe()
	h := &linkHarness{parent: &peer{t: t, conn: parentSide}, quit: make(chan struct{})}
	var once sync.Once
	h.link = newChildLink(childSide, func(name string, data json.RawMessage) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.events = append(h.events, name)
		h.data = append(h.data, string(data))
	}, func() { once.Do(func() { close(h.quit) }) })
	go h.link.run(childSide)
	t.Cleanup(func() { _ = parentSide.Close() })
	return h
}

func (h *linkHarness) waitEvent(t *testing.T, name string) string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		h.mu.Lock()
		for i, e := range h.events {
			if e == name {
				d := h.data[i]
				h.mu.Unlock()
				return d
			}
		}
		h.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("event %s never reached the window's runtime", name)
	return ""
}

func TestChildLinkRoundTripsACall(t *testing.T) {
	h := newLinkHarness(t)
	type res struct {
		raw json.RawMessage
		err error
	}
	done := make(chan res, 1)
	go func() {
		raw, err := h.link.call(context.Background(), "GetFolders", []json.RawMessage{json.RawMessage(`1`)})
		done <- res{raw, err}
	}()
	f := h.parent.read()
	if f.Kind != KindCall || f.Method != "GetFolders" || len(f.Args) != 1 {
		t.Fatalf("parent got %+v, want the call as made", f)
	}
	h.parent.send(Frame{Kind: KindResult, ID: f.ID, Result: json.RawMessage(`["x"]`)})
	r := <-done
	if r.err != nil || string(r.raw) != `["x"]` {
		t.Fatalf("call = (%s, %v), want ([\"x\"], nil)", r.raw, r.err)
	}
}

func TestChildLinkSurfacesCallErrors(t *testing.T) {
	h := newLinkHarness(t)
	done := make(chan error, 1)
	go func() {
		_, err := h.link.call(context.Background(), "OpenSession", nil)
		done <- err
	}()
	f := h.parent.read()
	h.parent.send(Frame{Kind: KindResult, ID: f.ID, Error: "connection not found"})
	if err := <-done; err == nil || err.Error() != "connection not found" {
		t.Fatalf("err = %v, want the main process's message unchanged, as the main window would show it", err)
	}
}

func TestChildLinkForwardsEventsToRuntime(t *testing.T) {
	h := newLinkHarness(t)
	h.parent.send(Frame{Kind: KindEvent, Event: "TerminalOutput", Data: json.RawMessage(`{"sessionId":"s1"}`)})
	if d := h.waitEvent(t, "TerminalOutput"); d != `{"sessionId":"s1"}` {
		t.Errorf("event data = %s, want the payload as sent", d)
	}
}

func TestChildLinkTurnsSnapshotRequestIntoEvent(t *testing.T) {
	h := newLinkHarness(t)
	h.parent.send(Frame{Kind: KindControl, Method: ControlSnapshot})
	h.waitEvent(t, EventSnapshotRequested)
}

func TestChildLinkDeliversInit(t *testing.T) {
	h := newLinkHarness(t)
	h.parent.send(Frame{Kind: KindControl, Method: ControlInit, Data: json.RawMessage(`{"tabId":"s1","kind":"session"}`)})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	init, err := h.link.waitInit(ctx)
	if err != nil || init.TabID != "s1" || init.Kind != "session" {
		t.Fatalf("init = (%+v, %v), want tab s1", init, err)
	}
}

func TestChildExitsWhenPipeCloses(t *testing.T) {
	h := newLinkHarness(t)
	pending := make(chan error, 1)
	go func() {
		_, err := h.link.call(context.Background(), "GetFolders", nil)
		pending <- err
	}()
	h.parent.read()
	_ = h.parent.conn.Close() // the main process is gone

	select {
	case <-h.quit:
	case <-time.After(2 * time.Second):
		t.Fatal("the window kept running after its main process went away")
	}
	if err := <-pending; !errors.Is(err, ErrWindowClosed) {
		t.Errorf("pending call = %v, want ErrWindowClosed rather than a hang", err)
	}
}
