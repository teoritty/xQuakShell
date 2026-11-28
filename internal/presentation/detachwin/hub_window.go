package detachwin

import (
	"encoding/json"
	"log/slog"
	"time"

	"xquakshell/internal/pkg/safego"
)

type windowState int

const (
	// statePrepared: the main window is taking its snapshot; output is held, no process yet.
	statePrepared windowState = iota
	// stateStarting: the process runs but its frontend has not reported ready; output is held.
	stateStarting
	// stateLive: output flows to the window.
	stateLive
	// stateReturning: the window was asked for its final snapshot; output is held for the main window.
	stateReturning
)

const (
	// outboxFrames bounds what may wait for one window's pipe. A window that falls this far behind
	// has stopped reading, and backend goroutines that emit - terminal readers among them - must
	// never block on it, so the tab is returned instead.
	outboxFrames = 4096
	// maxReplayBytes bounds the output kept to rebuild a crashed window's terminal on top of its
	// last snapshot.
	maxReplayBytes = 2 << 20
	// exitGrace is how long a window may take to exit after its stdin closes before it is killed.
	exitGrace = 3 * time.Second
)

// window is one tab outside the main window. Every field is guarded by Hub.mu.
type window struct {
	tabID string
	state windowState
	req   DetachRequest

	child      Child
	out        chan Frame
	closed     bool
	finished   bool
	returned   chan struct{}
	readyTimer *time.Timer
	// prepareTimer releases a preparation never followed by Detach; returnTimer finishes a return
	// whose snapshot never arrives. Either would otherwise leave the tab shown nowhere.
	prepareTimer *time.Timer
	returnTimer  *time.Timer
	lane         chan Frame // OrderedMethods calls, answered one at a time

	queue       []queued
	replay      []queued
	replayBytes int
	dropX       int
	dropY       int
	hoverInside bool
}

func (h *Hub) start(w *window, child Child) {
	initData, err := json.Marshal(InitPayload(w.req))
	if err != nil {
		slog.Error("detached window init encode failed", "tab", w.tabID, "err", err)
	}
	h.mu.Lock()
	w.child = child
	w.out = make(chan Frame, outboxFrames)
	w.returned = make(chan struct{})
	w.out <- Frame{Kind: KindControl, Method: ControlInit, Data: initData}
	w.readyTimer = time.AfterFunc(h.opts.ReadyTimeout, func() { h.readyExpired(w) })
	w.lane = make(chan Frame, laneFrames)
	lane := w.lane
	h.mu.Unlock()

	safego.GoNamed("detachwin.write", func() { w.writeLoop() })
	safego.GoNamed("detachwin.read", func() { h.readLoop(w) })
	safego.GoNamed("detachwin.lane", func() {
		for call := range lane {
			h.answer(w, call)
		}
	})
}

func (w *window) writeLoop() {
	for f := range w.out {
		if err := WriteFrame(w.child, f); err != nil {
			slog.Warn("detached window pipe write failed", "tab", w.tabID, "err", err)
			w.kill()
			return
		}
	}
}

// readLoop ends when the window's stdout does: a clean return, a crash or a kill all look the
// same from here, and finishReturn makes each of them end with the tab back in the main window.
func (h *Hub) readLoop(w *window) {
	for {
		f, err := ReadFrame(w.child)
		if err != nil {
			break
		}
		h.handle(w, f)
	}
	h.finishReturn(w, nil)
	if err := w.child.Wait(); err != nil {
		slog.Debug("detached window exited", "tab", w.tabID, "err", err)
	}
}

func (h *Hub) handle(w *window, f Frame) {
	switch {
	case f.Kind == KindCall:
		h.dispatchCall(w, f)
	case f.Kind != KindControl:
		slog.Warn("detached window sent an unexpected frame", "tab", w.tabID, "kind", f.Kind)
	case f.Method == ControlReady:
		h.markReady(w)
	case f.Method == ControlReturn:
		var drop struct {
			DropX int `json:"dropX"`
			DropY int `json:"dropY"`
		}
		_ = json.Unmarshal(f.Data, &drop) // a missing drop point means "wherever the main window likes"
		h.mu.Lock()
		w.beginReturnLocked(h, drop.DropX, drop.DropY)
		h.mu.Unlock()
	case f.Method == ControlSnapshot:
		h.takeSnapshot(w, f.Data)
	case f.Method == ControlDragHover:
		h.dragHover(w, f.Data)
	case f.Method == ControlDragDrop:
		h.dragDrop(w, f.Data)
	}
}

func (h *Hub) markReady(w *window) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if w.state != stateStarting {
		return
	}
	w.readyTimer.Stop()
	w.state = stateLive
	for _, ev := range w.queue {
		w.sendLocked(h, ev.frame())
		if ev.routed {
			w.rememberLocked(ev)
		}
	}
	w.queue = nil
}

// takeSnapshot is either the answer to a return, or a live window refreshing the state the hub
// would fall back on if it crashed - which also makes the replay kept since the last one moot.
func (h *Hub) takeSnapshot(w *window, data json.RawMessage) {
	h.mu.Lock()
	switch w.state {
	case stateReturning:
		h.mu.Unlock()
		h.finishReturn(w, data)
		return
	case stateLive:
		w.req.Snapshot = data
		w.replay, w.replayBytes = nil, 0
	}
	h.mu.Unlock()
}

func (h *Hub) readyExpired(w *window) {
	h.mu.Lock()
	starting := w.state == stateStarting
	h.mu.Unlock()
	if starting {
		slog.Warn("detached window never became ready", "tab", w.tabID)
		w.kill()
	}
}

func (w *window) beginReturnLocked(h *Hub, dropX, dropY int) {
	if w.state == stateReturning || w.finished {
		return
	}
	w.state = stateReturning
	w.dropX, w.dropY = dropX, dropY
	w.sendLocked(h, Frame{Kind: KindControl, Method: ControlSnapshot})
	// A window that cannot answer - its snapshot is over the frame limit, its view is gone - must
	// not leave the tab shown nowhere with its output piling up here.
	w.returnTimer = time.AfterFunc(h.opts.AnswerWithin, func() { h.finishReturn(w, nil) })
}

// finishReturn hands the tab to the main window. A nil snapshot means the window could not give
// one; the detach-time snapshot plus the output replayed since then rebuilds where it was.
func (h *Hub) finishReturn(w *window, snapshot json.RawMessage) {
	h.mu.Lock()
	if w.finished {
		h.mu.Unlock()
		return
	}
	w.finished, w.closed = true, true
	close(w.out)
	close(w.lane)
	w.readyTimer.Stop()
	if w.returnTimer != nil {
		w.returnTimer.Stop()
	}
	if h.tabs[w.tabID] == w {
		delete(h.tabs, w.tabID)
	}
	held := w.queue
	if snapshot == nil {
		snapshot = w.req.Snapshot
		held = append(append([]queued{}, w.replay...), w.queue...)
	}
	// Broadcasts queued for a window that was still starting already reached the main window when
	// they were emitted; handing them over again would apply each twice.
	held = routedOnly(held)
	stopped := h.stopped
	if !stopped {
		h.awaitingAck[w.tabID] = append([]queued{}, held...)
	}
	h.mu.Unlock()

	close(w.returned)
	if !stopped {
		h.opts.ToMain(EventTabReturned, ReturnedTab{TabID: w.tabID, Snapshot: snapshot, DropX: w.dropX, DropY: w.dropY})
	}
	if err := w.child.Close(); err != nil {
		slog.Debug("detached window close", "tab", w.tabID, "err", err)
	}
	time.AfterFunc(exitGrace, w.kill)
}

// sendLocked never blocks: a full outbox is a window that stopped reading.
func (w *window) sendLocked(_ *Hub, f Frame) {
	if w.closed || w.out == nil {
		return
	}
	select {
	case w.out <- f:
	default:
		slog.Warn("detached window is not reading; returning its tab", "tab", w.tabID)
		w.closed = true
		w.kill()
	}
}

func (w *window) rememberLocked(ev queued) {
	w.replay = append(w.replay, ev)
	w.replayBytes += len(ev.raw)
	for w.replayBytes > maxReplayBytes && len(w.replay) > 0 {
		w.replayBytes -= len(w.replay[0].raw)
		w.replay = w.replay[1:]
	}
}

func (w *window) kill() {
	if w.child == nil {
		return
	}
	if err := w.child.Kill(); err != nil {
		slog.Debug("detached window kill", "tab", w.tabID, "err", err)
	}
}
