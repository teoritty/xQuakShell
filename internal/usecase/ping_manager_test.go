package usecase

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"xquakshell/internal/domain"
)

type stubConnRepo struct {
	conns []domain.Connection
}

func (s *stubConnRepo) GetAllFolders(context.Context) ([]domain.ConnectionFolder, error) {
	return nil, nil
}
func (s *stubConnRepo) SaveFolder(context.Context, *domain.ConnectionFolder) error { return nil }
func (s *stubConnRepo) DeleteFolder(context.Context, string) error                 { return nil }
func (s *stubConnRepo) GetAllConnections(context.Context) ([]domain.Connection, error) {
	return s.conns, nil
}
func (s *stubConnRepo) GetByFolder(context.Context, string) ([]domain.Connection, error) {
	return nil, nil
}
func (s *stubConnRepo) GetByID(_ context.Context, id string) (*domain.Connection, error) {
	for i := range s.conns {
		if s.conns[i].ID == id {
			c := s.conns[i]
			return &c, nil
		}
	}
	return nil, errors.New("not found")
}
func (s *stubConnRepo) Save(context.Context, *domain.Connection) error { return nil }
func (s *stubConnRepo) Delete(context.Context, string) error           { return nil }
func (s *stubConnRepo) MoveToFolder(context.Context, []string, string) error {
	return nil
}
func (s *stubConnRepo) MoveFolder(context.Context, string, string) error { return nil }
func (s *stubConnRepo) ReorderConnections(context.Context, []string, string) error {
	return nil
}
func (s *stubConnRepo) ReorderFolders(context.Context, []string, string) error { return nil }
func (s *stubConnRepo) Duplicate(context.Context, string, string, func() (string, error)) (*domain.Connection, error) {
	return nil, domain.ErrConnectionNotFound
}

type recordingPinger struct {
	mu     sync.Mutex
	active int
	peak   int
	delay  time.Duration
	pings  int32
}

func (p *recordingPinger) Ping(ctx context.Context, network, address string) error {
	atomic.AddInt32(&p.pings, 1)
	p.mu.Lock()
	p.active++
	if p.active > p.peak {
		p.peak = p.active
	}
	delay := p.delay
	p.mu.Unlock()

	select {
	case <-ctx.Done():
		p.mu.Lock()
		p.active--
		p.mu.Unlock()
		return ctx.Err()
	case <-time.After(delay):
	}

	p.mu.Lock()
	p.active--
	p.mu.Unlock()
	return nil
}

type stubConcurrencyLimiter struct {
	mu     sync.Mutex
	cond   *sync.Cond
	active int
	limit  int
}

func newStubConcurrencyLimiter(limit int) *stubConcurrencyLimiter {
	if limit < 1 {
		limit = 1
	}
	l := &stubConcurrencyLimiter{limit: limit}
	l.cond = sync.NewCond(&l.mu)
	return l
}

func (l *stubConcurrencyLimiter) Acquire(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			l.cond.Broadcast()
		case <-done:
		}
	}()
	l.mu.Lock()
	for l.active >= l.limit {
		l.cond.Wait()
		if ctx.Err() != nil {
			l.mu.Unlock()
			return ctx.Err()
		}
	}
	l.active++
	l.mu.Unlock()
	return nil
}

func (l *stubConcurrencyLimiter) Release() {
	l.mu.Lock()
	l.active--
	l.cond.Signal()
	l.mu.Unlock()
}

func (l *stubConcurrencyLimiter) SetLimit(limit int) {
	if limit < 1 {
		limit = 1
	}
	l.mu.Lock()
	l.limit = limit
	l.cond.Broadcast()
	l.mu.Unlock()
}

func testConnections(n int) []domain.Connection {
	conns := make([]domain.Connection, n)
	for i := range conns {
		conns[i] = domain.Connection{
			ID:   fmt.Sprintf("conn-%d", i),
			Host: "host.example",
			Port: 22,
		}
	}
	return conns
}

func newTestPingManager(conns []domain.Connection, maxConcurrent int, pinger domain.Pinger) *PingManager {
	return NewPingManager(&stubConnRepo{conns: conns}, domain.PingSettings{
		Enabled:       true,
		Mode:          domain.PingModeInterval,
		MaxConcurrent: maxConcurrent,
	}, newStubConcurrencyLimiter(maxConcurrent), pinger)
}

func TestNewPingManagerPanicsOnNilPinger(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic for nil Pinger")
		}
	}()
	NewPingManager(&stubConnRepo{}, domain.DefaultPingSettings(), newStubConcurrencyLimiter(1), nil)
}

func TestPingAllRespectsMaxConcurrent(t *testing.T) {
	pinger := &recordingPinger{delay: 50 * time.Millisecond}
	pm := newTestPingManager(testConnections(50), 4, pinger)

	pm.pingAll(context.Background())

	if pinger.peak > 4 {
		t.Fatalf("peak concurrent = %d, want <= 4", pinger.peak)
	}
	if got := len(pm.GetResults()); got != 50 {
		t.Fatalf("results = %d, want 50", got)
	}
}

func TestPingAllSingleFlight(t *testing.T) {
	pinger := &recordingPinger{delay: 200 * time.Millisecond}
	pm := newTestPingManager(testConnections(10), 2, pinger)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		pm.pingAll(context.Background())
	}()
	go func() {
		defer wg.Done()
		time.Sleep(20 * time.Millisecond)
		pm.pingAll(context.Background())
	}()
	wg.Wait()

	if got := atomic.LoadInt32(&pinger.pings); got != 10 {
		t.Fatalf("pings = %d, want 10 (second cycle skipped)", got)
	}
}

func TestPingAllContextCancel(t *testing.T) {
	pinger := &recordingPinger{delay: 500 * time.Millisecond}
	pm := newTestPingManager(testConnections(20), 2, pinger)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		pm.pingAll(ctx)
		close(done)
	}()

	time.Sleep(80 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("pingAll did not return after context cancel")
	}
}

func TestPingSingleUsesLimiter(t *testing.T) {
	pinger := &recordingPinger{delay: 100 * time.Millisecond}
	pm := newTestPingManager(nil, 2, pinger)

	ctx := context.Background()
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			pm.PingSingle(ctx, fmt.Sprintf("conn-%d", n), "host.example", 22)
		}(i)
	}
	wg.Wait()

	if pinger.peak > 2 {
		t.Fatalf("peak concurrent = %d, want <= 2", pinger.peak)
	}
}

// The re-ping button gates on this bracket. Ticker cycles run back-to-back at
// the default 5s interval, so announcing them left the button dark almost
// always - the reported bug was "enabled for half a second, then stuck off".
// Only a user-requested cycle may move it, and its bracket must be exactly
// one start and one end.
func TestManualCycleAnnouncesStartAndEnd(t *testing.T) {
	pm := newTestPingManager(testConnections(2), 1, &recordingPinger{delay: 50 * time.Millisecond})

	events := make(chan bool, 8)
	pm.cycleHandler = func(running bool) { events <- running }

	pm.RefreshAll(context.Background())

	var states []bool
	for i := 0; i < 2; i++ {
		select {
		case s := <-events:
			states = append(states, s)
		case <-time.After(3 * time.Second):
			t.Fatalf("cycle events = %v, want [true false]; a user-requested cycle must announce its start and its end", states)
		}
	}
	select {
	case extra := <-events:
		t.Errorf("extra cycle event %v after the manual bracket closed; an idle manager must announce nothing more", extra)
	case <-time.After(200 * time.Millisecond):
	}
	if !states[0] || states[1] {
		t.Errorf("cycle events = %v, want [true false]", states)
	}
}

// pingAll serves the ticker as well as the user; an automatic cycle must not
// touch the button state at all, or the button re-disables itself moments
// after the user's own cycle finished.
func TestAutomaticCycleAnnouncesNothing(t *testing.T) {
	pm := newTestPingManager(testConnections(2), 1, &recordingPinger{delay: 10 * time.Millisecond})

	var mu sync.Mutex
	var events []bool
	pm.cycleHandler = func(running bool) {
		mu.Lock()
		events = append(events, running)
		mu.Unlock()
	}

	pm.pingAll(context.Background())

	mu.Lock()
	defer mu.Unlock()
	if len(events) != 0 {
		t.Errorf("automatic cycle events = %v, want none; only a user-requested cycle may move the re-ping button", events)
	}
}

// A click during a running cycle used to be silently skipped - the console
// logged "cycle skipped, previous still running" and the user's cleared rows
// were never refilled. A manual request must instead be served at the cycle
// boundary, and its bracket must stay balanced: every start closed by an end,
// or the button sticks.
func TestRefreshAllDuringRunningCycleIsQueuedNotDropped(t *testing.T) {
	pinger := &recordingPinger{delay: 50 * time.Millisecond}
	pm := newTestPingManager(testConnections(1), 1, pinger)

	published := make(chan []PingResult, 8)
	pm.handler = func(results []PingResult) { published <- results }
	events := make(chan bool, 16)
	pm.cycleHandler = func(running bool) { events <- running }

	pm.RefreshAll(context.Background())
	// Click again only once the first cycle is genuinely dialing.
	started := time.After(2 * time.Second)
	for atomic.LoadInt32(&pinger.pings) == 0 {
		select {
		case <-started:
			t.Fatal("first cycle never started dialing")
		case <-time.After(5 * time.Millisecond):
		}
	}
	pm.RefreshAll(context.Background())

	for i := 0; i < 2; i++ {
		select {
		case got := <-published:
			if len(got) != 1 {
				t.Fatalf("published %d results, want 1 per cycle", len(got))
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("only %d pings for 2 manual requests; a manual refresh must be queued, never dropped", atomic.LoadInt32(&pinger.pings))
		}
	}
	if got := atomic.LoadInt32(&pinger.pings); got != 2 {
		t.Errorf("pings = %d, want 2; each manual request must answer with one full cycle", got)
	}

	var states []bool
	settled := false
	for !settled {
		select {
		case s := <-events:
			states = append(states, s)
			if len(states) >= 4 && !s && countTrue(states) == countFalse(states) {
				settled = true
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("cycle events = %v, want a balanced [true false true false]; an unbalanced bracket is the stuck button", states)
		}
	}
	if want := []bool{true, false, true, false}; !reflect.DeepEqual(states, want) {
		t.Errorf("cycle events = %v, want %v; two coalesced requests produce one queued cycle, each bracket balanced", states, want)
	}
}

func countTrue(states []bool) int {
	n := 0
	for _, s := range states {
		if s {
			n++
		}
	}
	return n
}

func countFalse(states []bool) int {
	n := 0
	for _, s := range states {
		if !s {
			n++
		}
	}
	return n
}

func TestPingManagerRefreshAllRunsImmediateCycle(t *testing.T) {
	pm := newTestPingManager(testConnections(3), 2, &recordingPinger{delay: 10 * time.Millisecond})

	published := make(chan []PingResult, 8)
	pm.handler = func(results []PingResult) { published <- results }

	pm.RefreshAll(context.Background())

	deadline := time.After(2 * time.Second)
	for {
		select {
		case got := <-published:
			if len(got) == 3 {
				return
			}
		case <-deadline:
			t.Fatal("RefreshAll published no complete cycle; it must run pingAll now instead of waiting for the ticker")
		}
	}
}

// steppedPinger answers each address with its own delay, so a test can tell a
// result that arrived during the cycle from one that arrived only when the
// whole cycle finished.
type steppedPinger struct {
	delays map[string]time.Duration
}

func (p *steppedPinger) Ping(ctx context.Context, network, address string) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(p.delays[address]):
		return nil
	}
}

func TestPingAllPublishesEachResultAsItArrives(t *testing.T) {
	conns := []domain.Connection{
		{ID: "fast", Host: "fast.example", Port: 22},
		{ID: "slow", Host: "slow.example", Port: 22},
	}
	pinger := &steppedPinger{delays: map[string]time.Duration{
		domain.HostPort("fast.example", 22): 10 * time.Millisecond,
		domain.HostPort("slow.example", 22): 400 * time.Millisecond,
	}}
	pm := newTestPingManager(conns, 2, pinger)

	var mu sync.Mutex
	var snapshots [][]string
	pm.handler = func(results []PingResult) {
		ids := make([]string, 0, len(results))
		for _, r := range results {
			ids = append(ids, r.ConnectionID)
		}
		mu.Lock()
		snapshots = append(snapshots, ids)
		mu.Unlock()
	}

	pm.pingAll(context.Background())

	mu.Lock()
	defer mu.Unlock()
	if len(snapshots) < 2 {
		t.Fatalf("handler calls = %d, want >= 2; a host that already answered must be published while a slower one is still dialing", len(snapshots))
	}
	first := make(map[string]bool)
	for _, id := range snapshots[0] {
		first[id] = true
	}
	if !first["fast"] {
		t.Errorf("first publish = %v, want it to contain \"fast\"; the answered host must reach the UI without waiting for the slow dial", snapshots[0])
	}
	if first["slow"] {
		t.Errorf("first publish = %v, want it to exclude \"slow\"; publishing the slow host in the first snapshot means the cycle still batches its results", snapshots[0])
	}
	last := snapshots[len(snapshots)-1]
	if len(last) != 2 {
		t.Errorf("last publish = %v, want both hosts; every result of the cycle must be published", last)
	}
}
