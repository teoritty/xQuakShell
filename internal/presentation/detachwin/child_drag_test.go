package detachwin

import (
	"encoding/json"
	"testing"
	"time"
)

func TestMoveReporterSendsHoverAndDrop(t *testing.T) {
	h := newLinkHarness(t)
	r := newMoveReporter(h.link)
	defer r.stop()

	r.moved(10, 20)
	f := h.parent.read()
	var p screenPoint
	if f.Method != ControlDragHover || json.Unmarshal(f.Data, &p) != nil || p.X != 10 || p.Y != 20 {
		t.Fatalf("first frame = %+v, want dragHover at (10,20)", f)
	}
	r.dropped(30, 40)
	f = h.parent.read()
	if f.Method != ControlDragDrop || json.Unmarshal(f.Data, &p) != nil || p.X != 30 || p.Y != 40 {
		t.Fatalf("drop frame = %+v, want dragDrop at (30,40)", f)
	}
}

func TestMoveReporterNeverBlocksTheCaller(t *testing.T) {
	h := newLinkHarness(t) // nobody reads the parent end: the pipe is stalled
	r := newMoveReporter(h.link)
	defer r.stop()

	done := make(chan struct{})
	go func() {
		for i := range 10000 {
			r.moved(i, i)
		}
		r.dropped(1, 1)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("reporting a move blocked; it runs on the window's message loop, which must never wait on the pipe")
	}
}
