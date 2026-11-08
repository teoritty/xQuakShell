package wails

import (
	wailsrt "github.com/wailsapp/wails/v2/pkg/runtime"
)

// EventSink is offered every event before the main window sees it, so the same event can reach
// the detached windows (ADR-024). It returns true when the event belongs to a tab that lives in a
// detached window and must therefore not reach the main window too; a terminal's output delivered
// to both would be shown twice once the tab comes back. It runs on the emitting goroutine and must
// not block.
type EventSink func(name string, data any) (consumed bool)

// wailsEmit is the Wails emitter, held in a variable so the package's tests can observe what
// reaches the main window without a running webview.
var wailsEmit = wailsrt.EventsEmit

// SetEventSink installs the detached-window fan-out. It is safe to call while events are flowing:
// the sink is read atomically on every emit.
func (a *AppAPI) SetEventSink(s EventSink) {
	if s == nil {
		a.windows.sink.Store(nil)
		return
	}
	a.windows.sink.Store(&s)
}

// emit is the only way the presentation layer talks to the frontend. An event sent around it
// reaches the main window and silently never reaches a detached one, which is why
// test/unit/architecture forbids calling the Wails emitter anywhere else in this package.
func (a *AppAPI) emit(name string, data any) {
	if s := a.windows.sink.Load(); s != nil && (*s)(name, data) {
		return
	}
	a.EmitToMainWindow(name, data)
}

// EmitToMainWindow sends an event to the main window only. The detached-window hub uses it for
// what it owes the main window - a returned tab, the output queued while it travelled - which
// must not be offered back to the hub as if it were new.
func (a *AppAPI) EmitToMainWindow(name string, data any) {
	if a.ctx != nil {
		wailsEmit(a.ctx, name, data)
	}
}
