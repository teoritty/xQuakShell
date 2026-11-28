//go:build windows

package detachwin

import (
	"errors"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Win32 glue for dragging between windows (ADR-024). Wails v2 exposes neither a window handle nor
// move notifications, so both are found here: the window by its process id, the moves by
// subclassing its window procedure.

var (
	user32                = windows.NewLazySystemDLL("user32.dll")
	procGetWindowRect     = user32.NewProc("GetWindowRect")
	procGetCursorPos      = user32.NewProc("GetCursorPos")
	procIsIconic          = user32.NewProc("IsIconic")
	procGetWindow         = user32.NewProc("GetWindow")
	procSetWindowLongPtrW = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW   = user32.NewProc("CallWindowProcW")
	procSetWindowPos      = user32.NewProc("SetWindowPos")
)

const (
	swpNoSize     = 0x0001
	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010
)

// moveOwnWindow places this process's window at an absolute screen point. Wails positions a
// window relative to the monitor it is already on, which cannot put a window dropped on the second
// monitor under the pointer; the point here comes from GetCursorPos, in the same coordinates.
// It reports nothing: no caller can act on a failure beyond what it already does,
// and a window that is gone by the time we move it is a window already being closed.
func moveOwnWindow(x, y int) {
	hwnd := processWindow(windows.GetCurrentProcessId())
	if hwnd == 0 {
		return
	}
	procSetWindowPos.Call(uintptr(hwnd), 0, uintptr(x), uintptr(y), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
}

const (
	gwOwner         = 4
	wmEnterSizeMove = 0x0231
	wmExitSizeMove  = 0x0232
	wmMoving        = 0x0216
)

// gwlpWndProc is GWLP_WNDPROC (-4) in the unsigned form SetWindowLongPtrW's argument takes.
var gwlpWndProc = ^uintptr(3)

type winRect struct{ Left, Top, Right, Bottom int32 }
type winPoint struct{ X, Y int32 }

// ErrNoWindow is a process that has no visible top-level window to work with yet.
var ErrNoWindow = errors.New("detachwin: no window found for this process")

// The EnumWindows callback is created once: every NewCallback takes one of a fixed number of
// slots for the life of the process. The search it serves is therefore serialized.
var (
	enumMu   sync.Mutex
	enumPID  uint32
	enumBest windows.HWND
	enumArea int64
	enumCB   = windows.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err != nil || pid != enumPID {
			return 1
		}
		if !windows.IsWindowVisible(hwnd) {
			return 1
		}
		if owner, _, _ := procGetWindow.Call(uintptr(hwnd), gwOwner); owner != 0 {
			return 1 // a dialog or tool window, not the application window
		}
		if r, ok := windowRect(hwnd); ok {
			if area := int64(r.Right-r.Left) * int64(r.Bottom-r.Top); area > enumArea {
				enumBest, enumArea = hwnd, area
			}
		}
		return 1
	})
)

// processWindow is the largest visible top-level window of a process: Wails creates exactly one,
// and anything else it owns - a WebView2 helper - is either owned, hidden or smaller.
func processWindow(pid uint32) windows.HWND {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumPID, enumBest, enumArea = pid, 0, 0
	_ = windows.EnumWindows(enumCB, nil) // an enumeration stopped early still leaves the best seen
	return enumBest
}

func windowRect(hwnd windows.HWND) (Rect, bool) {
	var r winRect
	// #nosec G103 -- GetWindowRect fills a RECT the size of winRect; the pointer does not outlive the call.
	ok, _, _ := procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&r)))
	if ok == 0 {
		return Rect{}, false
	}
	return Rect{Left: int(r.Left), Top: int(r.Top), Right: int(r.Right), Bottom: int(r.Bottom)}, true
}

// MainWindowRect is this process's window on screen; false while it is minimized, when nothing
// can be dropped onto it.
func MainWindowRect() (Rect, bool) {
	hwnd := processWindow(windows.GetCurrentProcessId())
	if hwnd == 0 {
		return Rect{}, false
	}
	if iconic, _, _ := procIsIconic.Call(uintptr(hwnd)); iconic != 0 {
		return Rect{}, false
	}
	return windowRect(hwnd)
}

// CursorScreenPos is the pointer's position in physical screen pixels.
func CursorScreenPos() (x, y int, ok bool) {
	var p winPoint
	// #nosec G103 -- GetCursorPos fills a POINT the size of winPoint; the pointer does not outlive the call.
	if r, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); r == 0 {
		return 0, 0, false
	}
	return int(p.X), int(p.Y), true
}

// The subclassed window procedure, like the enumeration callback, exists once per process; a
// detached window process has exactly one window, so there is one reporter to serve.
var (
	subclassMu sync.Mutex
	prevProc   uintptr
	reporter   *moveReporter
	moving     bool
	wndProcCB  = windows.NewCallback(func(hwnd windows.HWND, msg uint32, wparam, lparam uintptr) uintptr {
		subclassMu.Lock()
		r, prev := reporter, prevProc
		switch msg {
		case wmEnterSizeMove:
			moving = false
		case wmMoving:
			moving = true
		case wmExitSizeMove:
			if !moving {
				r = nil // a resize, not a move
			}
			moving = false
		}
		subclassMu.Unlock()
		if r != nil && (msg == wmMoving || msg == wmExitSizeMove) {
			if x, y, ok := CursorScreenPos(); ok {
				if msg == wmMoving {
					r.moved(x, y)
				} else {
					r.dropped(x, y)
				}
			}
		}
		res, _, _ := procCallWindowProcW.Call(prev, uintptr(hwnd), uintptr(msg), wparam, lparam)
		return res
	})
)

// watchWindowMoves reports this process's window moves to r: hovers while it is dragged by its
// title bar, and the point where it is let go.
func watchWindowMoves(r *moveReporter) error {
	hwnd := processWindow(windows.GetCurrentProcessId())
	if hwnd == 0 {
		return ErrNoWindow
	}
	subclassMu.Lock()
	defer subclassMu.Unlock()
	if prevProc != 0 {
		return nil
	}
	reporter = r
	prev, _, err := procSetWindowLongPtrW.Call(uintptr(hwnd), gwlpWndProc, wndProcCB)
	if prev == 0 {
		reporter = nil
		return err
	}
	prevProc = prev
	return nil
}
