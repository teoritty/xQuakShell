//go:build !windows

package detachwin

// On Linux the windows are moved by the compositor, and under Wayland an application is never
// told where its windows are; detaching and returning work through buttons and the tree's menu
// only (ADR-024).

// MainWindowRect is never known here.
func MainWindowRect() (Rect, bool) { return Rect{}, false }

// CursorScreenPos is never known here.
func CursorScreenPos() (x, y int, ok bool) { return 0, 0, false }

func watchWindowMoves(*moveReporter) error { return nil }

func moveOwnWindow(int, int) bool { return false }
