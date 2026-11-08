package detachwin

import (
	"encoding/json"
	"testing"
	"time"
)

func TestRectContains(t *testing.T) {
	r := Rect{Left: 100, Top: 50, Right: 900, Bottom: 650}
	cases := []struct {
		x, y int
		want bool
	}{
		{500, 300, true},
		{100, 50, true},   // the top-left corner is the window's own pixel
		{899, 649, true},  // the last pixel inside
		{900, 300, false}, // Right is exclusive, as GetWindowRect reports it
		{500, 650, false}, // Bottom is exclusive
		{99, 300, false},
		{500, 49, false},
	}
	for _, c := range cases {
		if got := r.Contains(c.x, c.y); got != c.want {
			t.Errorf("Contains(%d,%d) = %v, want %v", c.x, c.y, got, c.want)
		}
	}
}

func dragHarness(t *testing.T) (*harness, *peer) {
	t.Helper()
	h := newHarness(t)
	h.hub.opts.MainWindowRect = func() (Rect, bool) { return Rect{Left: 0, Top: 0, Right: 1000, Bottom: 800}, true }
	p := h.detach(t, "s1")
	p.expectInit()
	p.send(Frame{Kind: KindControl, Method: ControlReady})
	return h, p
}

func point(x, y int) json.RawMessage {
	b, _ := json.Marshal(map[string]int{"x": x, "y": y})
	return b
}

func hoverEvents(h *harness) []bool {
	h.main.mu.Lock()
	defer h.main.mu.Unlock()
	var out []bool
	for _, e := range h.main.events {
		if e.name == EventDragHover {
			out = append(out, e.data.(DragHover).Inside)
		}
	}
	return out
}

func waitHovers(t *testing.T, h *harness, n int) []bool {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got := hoverEvents(h); len(got) >= n {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
	return hoverEvents(h)
}

func TestHubDragHoverHighlightsTheMainWindowOnChangeOnly(t *testing.T) {
	h, p := dragHarness(t)
	p.send(Frame{Kind: KindControl, Method: ControlDragHover, Data: point(1500, 300)}) // outside: nothing to report yet
	p.send(Frame{Kind: KindControl, Method: ControlDragHover, Data: point(500, 300)})
	p.send(Frame{Kind: KindControl, Method: ControlDragHover, Data: point(510, 310)})
	p.send(Frame{Kind: KindControl, Method: ControlDragHover, Data: point(1500, 300)})
	got := waitHovers(t, h, 2)
	if len(got) != 2 || !got[0] || got[1] {
		t.Fatalf("hover events = %v, want [true false]; the main window lights up on entry and dims on exit, "+
			"and must not be flooded with one event per mouse move", got)
	}
}

func TestHubDropOverMainWindowReturnsTheTab(t *testing.T) {
	h, p := dragHarness(t)
	p.send(Frame{Kind: KindControl, Method: ControlDragHover, Data: point(400, 300)})
	p.send(Frame{Kind: KindControl, Method: ControlDragDrop, Data: point(400, 300)})
	if f := p.read(); f.Kind != KindControl || f.Method != ControlSnapshot {
		t.Fatalf("after a drop over the main window the hub sent %+v, want a snapshot request", f)
	}
	p.send(Frame{Kind: KindControl, Method: ControlSnapshot, Data: json.RawMessage(`{"terminal":"S"}`)})
	ret := h.main.waitFor(t, EventTabReturned).data.(ReturnedTab)
	if ret.DropX != 400 || ret.DropY != 300 {
		t.Errorf("returned with drop point (%d,%d), want (400,300) so the tab lands in the tile under the pointer", ret.DropX, ret.DropY)
	}
	if got := hoverEvents(h); len(got) == 0 || got[len(got)-1] {
		t.Errorf("hover events = %v; the highlight must be cleared once the window is dropped", got)
	}
}

func TestHubDropElsewhereKeepsTheWindow(t *testing.T) {
	h, p := dragHarness(t)
	p.send(Frame{Kind: KindControl, Method: ControlDragDrop, Data: point(1400, 300)})
	h.hub.Sink("TerminalOutput", output{SessionID: "s1", Output: "still-here"})
	expectOutput(t, p, "still-here")
	if len(h.hub.Detached()) != 1 {
		t.Error("a window dropped beside the main window was returned; moving a window must not close it")
	}
}

func TestHubDragIgnoredWithoutAMainWindowRect(t *testing.T) {
	h, p := dragHarness(t)
	h.hub.opts.MainWindowRect = func() (Rect, bool) { return Rect{}, false } // e.g. Linux, or minimized
	p.send(Frame{Kind: KindControl, Method: ControlDragDrop, Data: point(10, 10)})
	h.hub.Sink("TerminalOutput", output{SessionID: "s1", Output: "kept"})
	expectOutput(t, p, "kept")
}
