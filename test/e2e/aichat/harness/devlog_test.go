//go:build e2e_ai

package harness_test

import (
	"strings"
	"sync"
	"testing"

	"xquakshell/test/e2e/aichat/harness"
)

// The dev process's stdout and stderr feed one scanner from two copy
// goroutines. A rejection line delivered intact to one pipe must be counted
// exactly once no matter how the other writer interleaves - that guarantee
// holds per Write, which is where the unguarded partial buffer and hit list
// raced. Run under -race to catch the sharing itself, not just its damage.
func TestRejectionScannerCountsWholeLinesUnderConcurrentWrites(t *testing.T) {
	sc := harness.NewRejectionScanner()
	const writers, perWriter = 8, 50
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < perWriter; j++ {
				sc.Write([]byte("build chatter " + harness.FatalMarker + " a promise settled late\n"))
			}
		}()
	}
	wg.Wait()
	hits := sc.Hits()
	if len(hits) != writers*perWriter {
		t.Errorf("hits = %d, want %d; every intact rejection line must count exactly once", len(hits), writers*perWriter)
	}
	for _, h := range hits {
		if !strings.Contains(h, harness.FatalMarker) {
			t.Errorf("hit %q does not carry the fatal marker", h)
		}
	}
}

// Pipe reads cut lines at arbitrary bytes, so the marker routinely arrives in
// pieces. A single stream's pieces stitch back into one line and count once -
// merging two streams mid-line can corrupt either one, but a scanner that
// loses its own partial state is the bug this pins.
func TestRejectionScannerStitchesLinesSplitAcrossWrites(t *testing.T) {
	sc := harness.NewRejectionScanner()
	sc.Write([]byte("noise [Unhandled rejec"))
	sc.Write([]byte("tion] late promise\ntrailing noise"))
	hits := sc.Hits()
	if len(hits) != 1 {
		t.Fatalf("hits = %d, want 1; a marker split across reads must still count", len(hits))
	}
	if !strings.Contains(hits[0], harness.FatalMarker) {
		t.Errorf("hit = %q, want the stitched whole line", hits[0])
	}
	sc.Write([]byte(" " + harness.FatalMarker + "\n"))
	if len(sc.Hits()) != 2 {
		t.Errorf("hits = %d, want 2; the buffered tail must join its continuation", len(sc.Hits()))
	}
}
