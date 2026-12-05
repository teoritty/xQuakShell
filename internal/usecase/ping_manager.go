package usecase

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"xquakshell/internal/domain"
	"xquakshell/internal/pkg/safego"
)

type PingResult struct {
	ConnectionID string `json:"connectionId"`
	Reachable    bool   `json:"reachable"`
	LatencyMs    int64  `json:"latencyMs"`
}

type PingEventHandler func(results []PingResult)

// PingCycleHandler announces a cycle's start (true) and end (false). The UI
// uses it to spin pending indicators on manual re-ping and to gate the
// re-ping button while a cycle is running.
type PingCycleHandler func(running bool)

type pingJob struct {
	connID string
	host   string
	port   int
}

type PingManager struct {
	mu             sync.RWMutex
	settings       domain.PingSettings
	results        map[string]PingResult
	handler        PingEventHandler
	cycleHandler   PingCycleHandler
	cancel         context.CancelFunc
	connRepo       domain.ConnectionRepository
	protocolLookup domain.ConnectionProtocolLookup
	limiter        domain.ConcurrencyLimiter
	pinger         domain.Pinger
	cycleMu        sync.Mutex
	cycleRunning   bool
}

func NewPingManager(connRepo domain.ConnectionRepository, settings domain.PingSettings, limiter domain.ConcurrencyLimiter, pinger domain.Pinger) *PingManager {
	if limiter == nil {
		panic("usecase: PingManager requires ConcurrencyLimiter")
	}
	if pinger == nil {
		panic("usecase: PingManager requires Pinger")
	}
	return &PingManager{
		settings: settings,
		results:  make(map[string]PingResult),
		connRepo: connRepo,
		limiter:  limiter,
		pinger:   pinger,
	}
}

func (pm *PingManager) Start(handler PingEventHandler, cycle PingCycleHandler) {
	pm.mu.Lock()
	pm.handler = handler
	pm.cycleHandler = cycle
	if pm.cancel != nil {
		pm.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	pm.cancel = cancel
	pm.mu.Unlock()

	safego.GoNamed("ping.run", func() { pm.run(ctx) })
}

func (pm *PingManager) Stop() {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if pm.cancel != nil {
		pm.cancel()
		pm.cancel = nil
	}
}

func (pm *PingManager) SetProtocolLookup(lookup domain.ConnectionProtocolLookup) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.protocolLookup = lookup
}

func (pm *PingManager) effectivePort(conn domain.Connection) int {
	pm.mu.RLock()
	lookup := pm.protocolLookup
	pm.mu.RUnlock()
	return conn.EffectivePort(lookup)
}

func (pm *PingManager) currentSettings() domain.PingSettings {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	return pm.settings
}

// PingByConnectionID loads a connection and pings it immediately.
func (pm *PingManager) PingByConnectionID(ctx context.Context, connID string) {
	if pm == nil || pm.connRepo == nil {
		return
	}
	conn, err := pm.connRepo.GetByID(ctx, connID)
	if err != nil {
		return
	}
	host := conn.EffectiveHost()
	port := pm.effectivePort(*conn)
	if host == "" || port <= 0 {
		return
	}
	safego.GoNamed("ping.single", func() { pm.PingSingle(ctx, connID, host, port) })
}

// PingSingle pings a single connection immediately.
func (pm *PingManager) PingSingle(ctx context.Context, connID, host string, port int) {
	if ctx == nil {
		// A nil context reaches here from callers that have none to give (the settings
		// path fires pings without a request behind them). The limiter and the TCP dial
		// below both require a non-nil one, so substitute rather than refuse the ping.
		ctx = context.Background()
	}
	if err := pm.limiter.Acquire(ctx); err != nil {
		return
	}
	defer pm.limiter.Release()

	result := pm.tcpPing(ctx, connID, host, port)
	pm.mu.Lock()
	pm.results[connID] = result
	handler := pm.handler
	pm.mu.Unlock()
	if handler != nil {
		handler(pm.GetResults())
	}
}

// RefreshAll runs one full ping cycle immediately, for an explicit user
// request. A cycle already running is skipped rather than queued: the
// in-flight one answers the same question, and with fresher data than a
// queued second pass would.
func (pm *PingManager) RefreshAll(ctx context.Context) {
	safego.GoNamed("ping.refresh", func() { pm.pingAll(ctx) })
}

// GetResults returns a snapshot of current ping results.
func (pm *PingManager) GetResults() []PingResult {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	out := make([]PingResult, 0, len(pm.results))
	for _, r := range pm.results {
		out = append(out, r)
	}
	return out
}

// UpdateSettings reconfigures ping settings and restarts if needed.
func (pm *PingManager) UpdateSettings(s domain.PingSettings) {
	pm.mu.Lock()
	pm.settings = s
	pm.mu.Unlock()
	pm.limiter.SetLimit(s.EffectiveMaxConcurrent())
}

func (pm *PingManager) run(ctx context.Context) {
	pm.pingAll(ctx)

	settings := pm.currentSettings()
	mode := settings.Mode
	intervalSec := settings.EffectiveIntervalSeconds()

	if mode != "" && mode != domain.PingModeInterval {
		// on_change mode: no ticker, just wait for context (PingSingle called from SaveConnection)
		<-ctx.Done()
		return
	}

	if intervalSec < 1 {
		intervalSec = 5
	}
	ticker := time.NewTicker(time.Duration(intervalSec) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			settings = pm.currentSettings()
			if settings.Enabled && (settings.Mode == "" || settings.Mode == domain.PingModeInterval) {
				pm.pingAll(ctx)
			}
		}
	}
}

func (pm *PingManager) tryBeginCycle() bool {
	pm.cycleMu.Lock()
	if pm.cycleRunning {
		pm.cycleMu.Unlock()
		return false
	}
	pm.cycleRunning = true
	pm.cycleMu.Unlock()
	// A skipped cycle announces nothing: the running one announced itself, and
	// a second start would leave the UI spinning on a cycle that never runs.
	pm.emitCycle(true)
	return true
}

func (pm *PingManager) emitCycle(running bool) {
	pm.mu.RLock()
	h := pm.cycleHandler
	pm.mu.RUnlock()
	if h != nil {
		h(running)
	}
}

func (pm *PingManager) endCycle() {
	pm.cycleMu.Lock()
	pm.cycleRunning = false
	pm.cycleMu.Unlock()
	pm.emitCycle(false)
}

func (pm *PingManager) pingAll(ctx context.Context) {
	if !pm.tryBeginCycle() {
		slog.Debug("ping: cycle skipped, previous still running")
		return
	}
	defer pm.endCycle()

	conns, err := pm.connRepo.GetAllConnections(ctx)
	if err != nil {
		slog.Warn("ping: failed to load connections", "err", err)
		return
	}

	jobsCh := make(chan pingJob, len(conns))
	nJobs := 0
	for _, c := range conns {
		host := c.EffectiveHost()
		port := pm.effectivePort(c)
		if host == "" || port <= 0 {
			continue
		}
		nJobs++
		jobsCh <- pingJob{connID: c.ID, host: host, port: port}
	}
	close(jobsCh)
	if nJobs == 0 {
		return
	}

	settings := pm.currentSettings()
	workers := settings.EffectiveMaxConcurrent()
	if workers > nJobs {
		workers = nJobs
	}

	resultsCh := make(chan PingResult, len(conns))
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		safego.GoNamed("ping.worker", func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case job, ok := <-jobsCh:
					if !ok {
						return
					}
					resultsCh <- pm.tcpPing(ctx, job.connID, job.host, job.port)
				}
			}
		})
	}
	// Each result is published the moment it lands, not once the cycle ends: a
	// batched cycle made every answered host wait for the slowest dial, so at
	// startup one unreachable connection hid every latency dot for a full dial
	// timeout. PingSingle already publishes this way; the cycle now matches it.
	// One consumer, not the workers themselves, keeps the publishes ordered so
	// an older snapshot can never overwrite a newer one in the UI.
	safego.GoNamed("ping.closer", func() {
		wg.Wait()
		close(resultsCh)
	})
	for r := range resultsCh {
		pm.mu.Lock()
		pm.results[r.ConnectionID] = r
		handler := pm.handler
		pm.mu.Unlock()
		if handler != nil {
			handler(pm.GetResults())
		}
	}
}

func (pm *PingManager) tcpPing(ctx context.Context, connID, host string, port int) PingResult {
	addr := domain.HostPort(host, port)
	start := time.Now()
	err := pm.pinger.Ping(ctx, "tcp", addr)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return PingResult{ConnectionID: connID, Reachable: false, LatencyMs: latency}
	}
	return PingResult{ConnectionID: connID, Reachable: true, LatencyMs: latency}
}
