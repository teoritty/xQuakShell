package wails

import (
	"errors"
	"log/slog"
	"sync/atomic"

	"xquakshell/internal/presentation/detachwin"
)

// DetachCommands is the detached-window hub as the API sees it (ADR-024).
type DetachCommands interface {
	Prepare(tabID string) error
	Detach(req detachwin.DetachRequest) error
	Cancel(tabID string)
	AckReturned(tabID string)
	ReturnAll()
	Stop()
}

var (
	errDetachUnavailable = errors.New("separate windows are not available")
	errDetachLocked      = errors.New("unlock the vault to open a tab in a separate window")
	errDetachBadTab      = errors.New("this tab cannot be opened in a separate window")
	errDetachAlready     = errors.New("this tab is already in a separate window")
	errDetachFailed      = errors.New("the separate window could not be opened")
)

// detachError maps what the hub returns to what the user is told (CLAUDE.md §5.2): the one case
// the user can act on keeps its meaning, everything else - a missing executable, a pipe that
// failed - is logged and becomes a single message.
func detachError(op string, err error) error {
	if errors.Is(err, detachwin.ErrAlreadyDetached) {
		return errDetachAlready
	}
	slog.Warn("detach failed", "op", op, "err", err)
	return errDetachFailed
}

// detachedWindows is the AppAPI's link to the detached-window hub: the sink every event is offered
// to first, and the commands the bound methods forward to. Both stay unset in a build or test
// without a hub, and then everything behaves as a single-window application.
type detachedWindows struct {
	sink atomic.Pointer[EventSink]
	cmds DetachCommands
}

func (a *AppAPI) stopDetachedWindows() {
	if a.windows.cmds != nil {
		a.windows.cmds.Stop()
	}
}

// detachKinds are the tab kinds a detached window can render.
var detachKinds = map[string]bool{"session": true, "surface": true, "local": true}

// SetDetachCommands installs the hub. Without one every detach call fails with a message.
func (a *AppAPI) SetDetachCommands(d DetachCommands) { a.windows.cmds = d }

// PrepareDetachTab starts holding a tab's output back, before the frontend snapshots the tab.
func (a *AppAPI) PrepareDetachTab(tabID string) error {
	if err := a.detachAllowed(tabID); err != nil {
		return err
	}
	if err := a.windows.cmds.Prepare(tabID); err != nil {
		return detachError("prepare", err)
	}
	return nil
}

// CancelDetachTab gives a prepared tab back to the main window when its detach will not happen -
// the snapshot failed, or DetachTab refused - so its output is not held until the preparation
// lapses.
func (a *AppAPI) CancelDetachTab(tabID string) {
	if a.windows.cmds != nil {
		a.windows.cmds.Cancel(tabID)
	}
}

// DetachTab opens the separate window for a prepared tab.
func (a *AppAPI) DetachTab(req DetachRequestDTO) error {
	if err := a.detachAllowed(req.TabID); err != nil {
		return err
	}
	if !detachKinds[req.Kind] {
		return errDetachBadTab
	}
	if err := a.windows.cmds.Detach(detachRequestFromDTO(req)); err != nil {
		return detachError("open", err)
	}
	return nil
}

// DetachDropPoint reports where a tab drag out of the main window ended. The webview cannot say
// where a drag ends outside its own page, and its coordinates are logical pixels on one monitor;
// the OS answers in the physical screen pixels the new window is placed with.
func (a *AppAPI) DetachDropPoint() DropPointDTO {
	x, y, known := detachwin.CursorScreenPos()
	main, mainKnown := detachwin.MainWindowRect()
	return dropPointFrom(x, y, known, main, mainKnown)
}

func dropPointFrom(x, y int, known bool, main detachwin.Rect, mainKnown bool) DropPointDTO {
	return DropPointDTO{X: x, Y: y, Outside: known && mainKnown && !main.Contains(x, y)}
}

// AckDetachedTabReturned confirms the main window restored a returned tab; the output held back
// while it travelled follows.
func (a *AppAPI) AckDetachedTabReturned(tabID string) {
	if a.windows.cmds != nil {
		a.windows.cmds.AckReturned(tabID)
	}
}

// detachAllowed refuses a detach the frontend should not have offered. A locked vault has closed
// every session, and a window opened then would show a tab with nothing behind it.
func (a *AppAPI) detachAllowed(tabID string) error {
	if a.windows.cmds == nil {
		return errDetachUnavailable
	}
	if tabID == "" {
		return errDetachBadTab
	}
	if !a.IsVaultUnlocked() {
		return errDetachLocked
	}
	return nil
}

// returnDetachedTabs is the first step of the lock: every tab comes home with its latest state
// before the sessions behind it close, so the reconnect machinery finds them where it always has.
func (a *AppAPI) returnDetachedTabs() {
	if a.windows.cmds != nil {
		a.windows.cmds.ReturnAll()
	}
}
