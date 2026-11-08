package detachwin

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// EventTabReturned tells the main window a tab is back; its payload is a ReturnedTab.
const EventTabReturned = "DetachedTabReturned"

var (
	// ErrAlreadyDetached is a Prepare for a tab that already has, or is getting, a window.
	ErrAlreadyDetached = errors.New("detachwin: tab is already in a separate window")
	// ErrNotPrepared is a Detach for a tab that was never prepared, or whose preparation lapsed.
	ErrNotPrepared = errors.New("detachwin: tab was not prepared for detaching")
	// ErrHubStopped is any request after the application started shutting down.
	ErrHubStopped = errors.New("detachwin: shutting down")
)

// Child is one detached window process as the hub sees it: its stdout to read, its stdin to write.
type Child interface {
	io.ReadWriteCloser
	Kill() error
	Wait() error
}

// Launcher starts one detached window process.
type Launcher interface {
	Launch() (Child, error)
}

// DetachRequest is the main window handing a tab over.
type DetachRequest struct {
	TabID    string          `json:"tabId"`
	Kind     string          `json:"kind"`
	Title    string          `json:"title"`
	Snapshot json.RawMessage `json:"snapshot"`
	X        int             `json:"x"`
	Y        int             `json:"y"`
	Width    int             `json:"width"`
	Height   int             `json:"height"`
}

// InitPayload is the first frame a window receives: what to show, and where.
type InitPayload DetachRequest

// ReturnedTab is the payload of EventTabReturned.
type ReturnedTab struct {
	TabID    string          `json:"tabId"`
	Snapshot json.RawMessage `json:"snapshot"`
	DropX    int             `json:"dropX"`
	DropY    int             `json:"dropY"`
}

// HubOptions are the hub's dependencies. Everything that knows about Wails, the AppAPI or the
// process model is passed in here, so the hub itself is testable over in-memory pipes.
type HubOptions struct {
	Launcher   Launcher
	Dispatcher *Dispatcher
	// ToMain emits to the main window only, never back through the hub.
	ToMain func(name string, data any)
	// Routes maps per-tab event names to the JSON key holding the tab id.
	Routes map[string]string
	// ReadyTimeout bounds how long a new window may take to report ready before its tab returns.
	ReadyTimeout time.Duration
	// AnswerWithin bounds how long ReturnAll waits for each window's final snapshot.
	AnswerWithin time.Duration
	// Assets serves what the main window's asset server serves beyond the embedded bundle.
	Assets http.Handler
	// MainWindowRect says where the main window is on screen, for dropping a window back onto it.
	// Nil, or false, where the platform cannot tell.
	MainWindowRect func() (Rect, bool)
}

// Hub owns every detached window of the main process (ADR-024).
type Hub struct {
	opts HubOptions

	mu          sync.Mutex
	stopped     bool
	tabs        map[string]*window
	awaitingAck map[string][]queued
}

// NewHub fills in the timeouts a caller left at zero: a hub with no ready timeout would keep a
// tab in limbo forever behind a window that never came up.
func NewHub(o HubOptions) *Hub {
	if o.ReadyTimeout <= 0 {
		o.ReadyTimeout = 15 * time.Second
	}
	if o.AnswerWithin <= 0 {
		o.AnswerWithin = 2 * time.Second
	}
	return &Hub{opts: o, tabs: map[string]*window{}, awaitingAck: map[string][]queued{}}
}

// Prepare starts holding a tab's output back from the main window, before the main window takes
// the snapshot it hands to Detach. Anything that arrives after this call is delivered to the new
// window once it is ready, so nothing falls between the snapshot and the first live byte.
func (h *Hub) Prepare(tabID string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopped {
		return ErrHubStopped
	}
	if _, busy := h.tabs[tabID]; busy {
		return ErrAlreadyDetached
	}
	h.tabs[tabID] = &window{tabID: tabID, state: statePrepared}
	return nil
}

// Detach opens the window for a prepared tab. A second Detach for a tab that already has a window
// is a no-op, so a double click or a button racing a drag opens one window.
func (h *Hub) Detach(req DetachRequest) error {
	h.mu.Lock()
	w, ok := h.tabs[req.TabID]
	switch {
	case h.stopped:
		h.mu.Unlock()
		return ErrHubStopped
	case ok && w.state != statePrepared:
		h.mu.Unlock()
		return nil
	case !ok:
		h.mu.Unlock()
		return ErrNotPrepared
	}
	w.req = req
	w.state = stateStarting
	h.mu.Unlock()

	child, err := h.opts.Launcher.Launch()
	if err != nil {
		h.cancelPrepared(req.TabID)
		return err
	}
	h.start(w, child)
	return nil
}

// cancelPrepared gives the main window back what was held for a tab that never got its window.
func (h *Hub) cancelPrepared(tabID string) {
	h.mu.Lock()
	w := h.tabs[tabID]
	delete(h.tabs, tabID)
	h.mu.Unlock()
	if w != nil {
		h.emitAll(w.queue)
	}
}

// Sink is the AppAPI event sink. It returns true for an event that belongs to a tab outside the
// main window, which must then not reach the main window as well.
func (h *Hub) Sink(name string, data any) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.tabs) == 0 && len(h.awaitingAck) == 0 {
		return false
	}
	ev, err := encodeEvent(name, data)
	if err != nil {
		slog.Warn("detached window event dropped", "event", name, "err", err)
		return false
	}
	if tab := routeOf(h.opts.Routes, name, ev.raw); tab != "" {
		return h.routeLocked(tab, ev)
	}
	for _, w := range h.tabs {
		if w.state == stateLive {
			w.sendLocked(h, ev.frame())
		}
	}
	return false
}

func (h *Hub) routeLocked(tab string, ev queued) bool {
	if q, ok := h.awaitingAck[tab]; ok {
		h.awaitingAck[tab] = append(q, ev)
		return true
	}
	w, ok := h.tabs[tab]
	if !ok {
		return false
	}
	if w.state == stateLive {
		w.sendLocked(h, ev.frame())
		w.rememberLocked(ev)
	} else {
		w.queue = append(w.queue, ev)
	}
	return true
}

// AckReturned is the main window confirming it restored a returned tab; the output held back
// meanwhile is delivered now, in order, including anything that arrives while it is delivered.
func (h *Hub) AckReturned(tabID string) {
	for {
		h.mu.Lock()
		q, ok := h.awaitingAck[tabID]
		if !ok || len(q) == 0 {
			delete(h.awaitingAck, tabID)
			h.mu.Unlock()
			return
		}
		h.awaitingAck[tabID] = []queued{}
		h.mu.Unlock()
		h.emitAll(q)
	}
}

// ReturnAll brings every tab home, as the vault lock requires. Each window gets AnswerWithin to
// hand over its latest state; a window that does not answer is closed and its tab returned with
// the snapshot the hub already holds.
func (h *Hub) ReturnAll() {
	h.mu.Lock()
	var waits []chan struct{}
	var prepared []string
	for tab, w := range h.tabs {
		switch w.state {
		case statePrepared:
			prepared = append(prepared, tab)
		case stateStarting, stateLive:
			w.beginReturnLocked(h, 0, 0)
			waits = append(waits, w.returned)
		case stateReturning:
			waits = append(waits, w.returned)
		}
	}
	h.mu.Unlock()
	for _, tab := range prepared {
		h.cancelPrepared(tab)
	}
	deadline := time.After(h.opts.AnswerWithin)
	for _, done := range waits {
		select {
		case <-done:
		case <-deadline:
		}
	}
	for _, w := range h.snapshotOfWindows() {
		h.finishReturn(w, nil)
	}
}

// Detached lists the tabs currently outside the main window.
func (h *Hub) Detached() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, 0, len(h.tabs))
	for tab := range h.tabs {
		out = append(out, tab)
	}
	return out
}

// Stop kills every window. It is the application shutting down, so nothing is returned.
func (h *Hub) Stop() {
	h.mu.Lock()
	h.stopped = true
	windows := make([]*window, 0, len(h.tabs))
	for _, w := range h.tabs {
		windows = append(windows, w)
	}
	h.mu.Unlock()
	for _, w := range windows {
		w.kill()
	}
}

func (h *Hub) snapshotOfWindows() []*window {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]*window, 0, len(h.tabs))
	for _, w := range h.tabs {
		if w.child != nil {
			out = append(out, w)
		}
	}
	return out
}

func (h *Hub) emitAll(q []queued) {
	for _, ev := range q {
		h.opts.ToMain(ev.name, ev.data)
	}
}
