package detachwin

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeChild is the hub's end of an in-memory pipe; the test drives the other end as if it were
// the detached window process.
type fakeChild struct {
	net.Conn
	killed atomic.Bool
	done   chan struct{}
	once   sync.Once
}

func (c *fakeChild) Close() error {
	c.once.Do(func() { close(c.done) })
	return c.Conn.Close()
}
func (c *fakeChild) Kill() error { c.killed.Store(true); return c.Close() }
func (c *fakeChild) Wait() error { <-c.done; return nil }

type fakeLauncher struct {
	mu       sync.Mutex
	launches int
	peers    chan net.Conn
	children []*fakeChild
}

func newFakeLauncher() *fakeLauncher { return &fakeLauncher{peers: make(chan net.Conn, 8)} }

func (l *fakeLauncher) Launch() (Child, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.launches++
	hubSide, childSide := net.Pipe()
	c := &fakeChild{Conn: hubSide, done: make(chan struct{})}
	l.children = append(l.children, c)
	l.peers <- childSide
	return c, nil
}

// peer is the test's view of one detached window.
type peer struct {
	t    *testing.T
	conn net.Conn
}

func (l *fakeLauncher) nextPeer(t *testing.T) *peer {
	t.Helper()
	select {
	case c := <-l.peers:
		return &peer{t: t, conn: c}
	case <-time.After(2 * time.Second):
		t.Fatal("no window was launched")
		return nil
	}
}

func (p *peer) read() Frame {
	p.t.Helper()
	_ = p.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	f, err := ReadFrame(p.conn)
	if err != nil {
		p.t.Fatalf("child read: %v", err)
	}
	return f
}

func (p *peer) send(f Frame) {
	p.t.Helper()
	if err := WriteFrame(p.conn, f); err != nil {
		p.t.Fatalf("child write: %v", err)
	}
}

func (p *peer) expectInit() InitPayload {
	p.t.Helper()
	f := p.read()
	if f.Kind != KindControl || f.Method != ControlInit {
		p.t.Fatalf("first frame = %+v, want control init", f)
	}
	var init InitPayload
	if err := json.Unmarshal(f.Data, &init); err != nil {
		p.t.Fatal(err)
	}
	return init
}

// mainRecorder stands in for the main window.
type mainRecorder struct {
	mu     sync.Mutex
	events []recorded
	signal chan struct{}
}

type recorded struct {
	name string
	data any
}

func newMainRecorder() *mainRecorder { return &mainRecorder{signal: make(chan struct{}, 64)} }

func (m *mainRecorder) emit(name string, data any) {
	m.mu.Lock()
	m.events = append(m.events, recorded{name, data})
	m.mu.Unlock()
	m.signal <- struct{}{}
}

func (m *mainRecorder) waitFor(t *testing.T, name string) recorded {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		m.mu.Lock()
		for _, e := range m.events {
			if e.name == name {
				m.mu.Unlock()
				return e
			}
		}
		m.mu.Unlock()
		select {
		case <-m.signal:
		case <-deadline:
			t.Fatalf("main window never received %s; got %v", name, m.names())
		}
	}
}

func (m *mainRecorder) names() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.events))
	for i, e := range m.events {
		out[i] = e.name
	}
	return out
}

type output struct {
	SessionID string `json:"sessionId"`
	Output    string `json:"output"`
}

type harness struct {
	hub    *Hub
	launch *fakeLauncher
	main   *mainRecorder
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{launch: newFakeLauncher(), main: newMainRecorder()}
	h.hub = NewHub(HubOptions{
		Launcher:     h.launch,
		Dispatcher:   NewDispatcher(&fakeTarget{}, nil),
		ToMain:       h.main.emit,
		Routes:       map[string]string{"TerminalOutput": "sessionId"},
		ReadyTimeout: time.Second,
		AnswerWithin: 300 * time.Millisecond,
	})
	t.Cleanup(h.hub.Stop)
	return h
}

func (h *harness) detach(t *testing.T, tabID string) *peer {
	t.Helper()
	if err := h.hub.Prepare(tabID); err != nil {
		t.Fatal(err)
	}
	if err := h.hub.Detach(DetachRequest{TabID: tabID, Kind: "session", Title: tabID, Snapshot: json.RawMessage(`{"terminal":"S0"}`)}); err != nil {
		t.Fatal(err)
	}
	return h.launch.nextPeer(t)
}

func expectOutput(t *testing.T, p *peer, want string) {
	t.Helper()
	f := p.read()
	var o output
	_ = json.Unmarshal(f.Data, &o)
	if f.Kind != KindEvent || f.Event != "TerminalOutput" || o.Output != want {
		t.Fatalf("child got %+v (output %q), want TerminalOutput %q", f, o.Output, want)
	}
}

func TestHubDetachSendsInitWithSnapshot(t *testing.T) {
	h := newHarness(t)
	p := h.detach(t, "s1")
	init := p.expectInit()
	if init.TabID != "s1" || init.Kind != "session" || string(init.Snapshot) != `{"terminal":"S0"}` {
		t.Errorf("init = %+v; the window must open on the tab and state it was given", init)
	}
}

func TestHubDetachIsIdempotent(t *testing.T) {
	h := newHarness(t)
	h.detach(t, "s1").expectInit()
	if err := h.hub.Detach(DetachRequest{TabID: "s1"}); err != nil {
		t.Errorf("second Detach = %v, want nil; a double click must not be an error", err)
	}
	if err := h.hub.Prepare("s1"); !errors.Is(err, ErrAlreadyDetached) {
		t.Errorf("Prepare of a detached tab = %v, want ErrAlreadyDetached", err)
	}
	h.launch.mu.Lock()
	defer h.launch.mu.Unlock()
	if h.launch.launches != 1 {
		t.Errorf("launched %d windows for one tab, want 1", h.launch.launches)
	}
}

func TestHubBuffersOutputUntilReady(t *testing.T) {
	h := newHarness(t)
	if err := h.hub.Prepare("s1"); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"a", "b", "c"} {
		if !h.hub.Sink("TerminalOutput", output{SessionID: "s1", Output: s}) {
			t.Fatalf("output %q for a tab in transit was not consumed; it would also reach the main window", s)
		}
	}
	if err := h.hub.Detach(DetachRequest{TabID: "s1", Snapshot: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	p := h.launch.nextPeer(t)
	p.expectInit()
	p.send(Frame{Kind: KindControl, Method: ControlReady})
	h.hub.Sink("TerminalOutput", output{SessionID: "s1", Output: "d"})
	for _, want := range []string{"a", "b", "c", "d"} {
		expectOutput(t, p, want)
	}
}

func TestHubRoutesOutputToOwnerOnly(t *testing.T) {
	h := newHarness(t)
	p1 := h.detach(t, "s1")
	p1.expectInit()
	p1.send(Frame{Kind: KindControl, Method: ControlReady})
	p2 := h.detach(t, "s2")
	p2.expectInit()
	p2.send(Frame{Kind: KindControl, Method: ControlReady})
	time.Sleep(50 * time.Millisecond) // let both ready frames land; ordering across two pipes is not defined

	if h.hub.Sink("TerminalOutput", output{SessionID: "s9", Output: "x"}) {
		t.Error("output for a tab that is not detached was consumed; the main window would never see it")
	}
	h.hub.Sink("TerminalOutput", output{SessionID: "s2", Output: "for-2"})
	if h.hub.Sink("PingUpdated", map[string]int{"n": 1}) {
		t.Error("a broadcast event was consumed; the main window needs it too")
	}
	expectOutput(t, p2, "for-2")
	if f := p2.read(); f.Event != "PingUpdated" {
		t.Errorf("window 2 next frame = %+v, want the broadcast PingUpdated", f)
	}
	if f := p1.read(); f.Event != "PingUpdated" {
		t.Errorf("window 1 next frame = %+v, want PingUpdated and nothing of tab s2", f)
	}
}

func TestHubDispatchesChildCalls(t *testing.T) {
	h := newHarness(t)
	p := h.detach(t, "s1")
	p.expectInit()
	p.send(Frame{Kind: KindCall, ID: 41, Method: "GetFolders"})
	f := p.read()
	if f.Kind != KindResult || f.ID != 41 || string(f.Result) != `["a","b"]` || f.Error != "" {
		t.Fatalf("result = %+v, want id 41 with [\"a\",\"b\"]", f)
	}
	p.send(Frame{Kind: KindCall, ID: 42, Method: "Fail", Args: []json.RawMessage{json.RawMessage(`"x"`)}})
	if f := p.read(); f.ID != 42 || f.Error != errFakeNotFound.Error() {
		t.Fatalf("error result = %+v, want id 42 carrying the method's message", f)
	}
}

func TestHubReturnFlowHandsOverSnapshotThenQueuedOutput(t *testing.T) {
	h := newHarness(t)
	p := h.detach(t, "s1")
	p.expectInit()
	p.send(Frame{Kind: KindControl, Method: ControlReady})

	p.send(Frame{Kind: KindControl, Method: ControlReturn, Data: json.RawMessage(`{"dropX":10,"dropY":20}`)})
	if f := p.read(); f.Kind != KindControl || f.Method != ControlSnapshot {
		t.Fatalf("hub answered return with %+v, want a snapshot request", f)
	}
	// Output arriving between the request and the snapshot belongs after the snapshot.
	if !h.hub.Sink("TerminalOutput", output{SessionID: "s1", Output: "late"}) {
		t.Fatal("output during the return was not held back")
	}
	p.send(Frame{Kind: KindControl, Method: ControlSnapshot, Data: json.RawMessage(`{"terminal":"S1"}`)})

	ret := h.main.waitFor(t, EventTabReturned).data.(ReturnedTab)
	if ret.TabID != "s1" || string(ret.Snapshot) != `{"terminal":"S1"}` || ret.DropX != 10 || ret.DropY != 20 {
		t.Fatalf("returned = %+v; the main window must get the child's latest state and drop point", ret)
	}
	for _, n := range h.main.names() {
		if n == "TerminalOutput" {
			t.Fatal("queued output reached the main window before it acknowledged the tab")
		}
	}
	h.hub.AckReturned("s1")
	h.main.waitFor(t, "TerminalOutput")
	if h.hub.Sink("TerminalOutput", output{SessionID: "s1", Output: "after"}) {
		t.Error("output after the return was consumed; the tab is back in the main window")
	}
}

func TestHubReturnsTabWhenChildExits(t *testing.T) {
	h := newHarness(t)
	p := h.detach(t, "s1")
	p.expectInit()
	p.send(Frame{Kind: KindControl, Method: ControlReady})
	h.hub.Sink("TerminalOutput", output{SessionID: "s1", Output: "seen-by-child"})
	expectOutput(t, p, "seen-by-child")

	_ = p.conn.Close() // the window crashed or was killed

	ret := h.main.waitFor(t, EventTabReturned).data.(ReturnedTab)
	if ret.TabID != "s1" || string(ret.Snapshot) != `{"terminal":"S0"}` {
		t.Fatalf("returned = %+v, want the detach-time snapshot; a crash must not lose the tab", ret)
	}
	h.hub.AckReturned("s1")
	got := h.main.waitFor(t, "TerminalOutput").data.(output)
	if got.Output != "seen-by-child" {
		t.Errorf("replayed %q, want the output the dead window had shown since its snapshot", got.Output)
	}
}

func TestHubReadyTimeoutReturnsTab(t *testing.T) {
	h := newHarness(t)
	p := h.detach(t, "s1")
	p.expectInit() // never sends ready
	h.main.waitFor(t, EventTabReturned)
}

func TestHubReturnAllWaitsForAnswersThenUsesWhatItHas(t *testing.T) {
	h := newHarness(t)
	p1 := h.detach(t, "s1")
	p1.expectInit()
	p1.send(Frame{Kind: KindControl, Method: ControlReady})
	p2 := h.detach(t, "s2")
	p2.expectInit()
	p2.send(Frame{Kind: KindControl, Method: ControlReady})

	answered := make(chan struct{})
	go func() {
		defer close(answered)
		if f := p1.read(); f.Method == ControlSnapshot {
			p1.send(Frame{Kind: KindControl, Method: ControlSnapshot, Data: json.RawMessage(`{"terminal":"S1"}`)})
		}
	}()
	// p2 never answers.

	start := time.Now()
	h.hub.ReturnAll()
	<-answered
	if time.Since(start) > 2*time.Second {
		t.Fatalf("ReturnAll took %v; a silent window must not stall the lock", time.Since(start))
	}
	snaps := map[string]string{}
	h.main.mu.Lock()
	for _, e := range h.main.events {
		if r, ok := e.data.(ReturnedTab); ok {
			snaps[r.TabID] = string(r.Snapshot)
		}
	}
	h.main.mu.Unlock()
	if snaps["s1"] != `{"terminal":"S1"}` || snaps["s2"] != `{"terminal":"S0"}` {
		t.Fatalf("returned snapshots = %v, want s1 from its answer and s2 from detach time", snaps)
	}
	if len(h.hub.Detached()) != 0 {
		t.Errorf("still detached after ReturnAll: %v", h.hub.Detached())
	}
}

func TestHubServesAssetsToWindows(t *testing.T) {
	h := newHarness(t)
	h.hub.opts.Assets = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/plugin-assets/x/icon.svg" || r.URL.RawQuery != "v=2" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte("<svg/>"))
	})
	p := h.detach(t, "s1")
	p.expectInit()
	p.send(Frame{Kind: KindCall, ID: 9, Method: AssetMethod, Args: []json.RawMessage{json.RawMessage(`"/plugin-assets/x/icon.svg?v=2"`)}})
	f := p.read()
	var reply AssetReply
	if err := json.Unmarshal(f.Result, &reply); err != nil || f.ID != 9 {
		t.Fatalf("reply %+v (%v)", f, err)
	}
	if reply.Status != 200 || string(reply.Body) != "<svg/>" || reply.ContentType != "image/svg+xml" {
		t.Errorf("asset reply = %+v; a detached window must load plugin assets the way the main window does", reply)
	}
	p.send(Frame{Kind: KindCall, ID: 10, Method: AssetMethod, Args: []json.RawMessage{json.RawMessage(`"/nope"`)}})
	if f := p.read(); json.Unmarshal(f.Result, &reply) != nil || reply.Status != 404 {
		t.Errorf("missing asset = %+v, want status 404 passed through", reply)
	}
}

func TestHubStopKillsChildren(t *testing.T) {
	h := newHarness(t)
	h.detach(t, "s1").expectInit()
	h.hub.Stop()
	h.launch.mu.Lock()
	defer h.launch.mu.Unlock()
	if !h.launch.children[0].killed.Load() {
		t.Error("Stop left a window running; it would outlive the application")
	}
}
