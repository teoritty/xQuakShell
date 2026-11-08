//go:build windows

package detachwin

import "testing"

func TestMainWindowRectIsFalseWithoutAWindow(t *testing.T) {
	// A test binary owns no top-level window. Answering anything but false here would let a drop
	// anywhere on screen count as a drop onto the main window.
	if r, ok := MainWindowRect(); ok {
		t.Errorf("MainWindowRect() = %+v, true for a process with no window", r)
	}
}

func TestWatchWindowMovesWithoutAWindowFails(t *testing.T) {
	if err := watchWindowMoves(nil); err != ErrNoWindow {
		t.Errorf("watchWindowMoves() = %v, want ErrNoWindow", err)
	}
}

func TestCursorScreenPosAnswers(t *testing.T) {
	if _, _, ok := CursorScreenPos(); !ok {
		t.Skip("no interactive desktop for this session")
	}
}
