//go:build e2e_ai

// The dev-console rejection detector: `wails dev` prints `[Unhandled
// rejection]` for anything the webview's JS rejects, which is where a
// browser-only frontend bug surfaces while every tsx suite stays green.
package harness

import (
	"strings"
	"sync"
)

// FatalMarker is the console prefix the harness treats as a run failure.
const FatalMarker = "[Unhandled rejection]"

// RejectionScanner is an io.Writer that collects lines carrying FatalMarker.
// The dev process's stdout and stderr feed one scanner from two goroutines,
// so the partial-line buffer and the hit list are mutex-guarded: unguarded,
// racing writes both corrupt the buffer (dropping rejections) and trip -race.
type RejectionScanner struct {
	mu      sync.Mutex
	partial string
	hits    []string
}

func NewRejectionScanner() *RejectionScanner {
	return &RejectionScanner{}
}

func (w *RejectionScanner) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.partial += string(p)
	for {
		i := strings.IndexByte(w.partial, '\n')
		if i < 0 {
			break
		}
		line := strings.TrimSpace(w.partial[:i])
		w.partial = w.partial[i+1:]
		if strings.Contains(line, FatalMarker) {
			w.hits = append(w.hits, line)
		}
	}
	if len(w.partial) > 64*1024 {
		w.partial = ""
	}
	return len(p), nil
}

// Hits returns everything seen so far carrying FatalMarker.
func (w *RejectionScanner) Hits() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string{}, w.hits...)
}
