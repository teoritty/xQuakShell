package wails

import (
	wailsrt "github.com/wailsapp/wails/v2/pkg/runtime"
)

// EventSink receives every event the backend emits to the main window, so the same event can
// reach the detached windows (ADR-024). It is called on the emitting goroutine and must not block.
type EventSink func(name string, data any)

// SetEventSink installs the detached-window fan-out. It is safe to call while events are flowing:
// the sink is read atomically on every emit.
func (a *AppAPI) SetEventSink(s EventSink) {
	if s == nil {
		a.eventSink.Store(nil)
		return
	}
	a.eventSink.Store(&s)
}

// emit is the only way the presentation layer talks to the frontend. An event sent around it
// reaches the main window and silently never reaches a detached one, which is why
// test/unit/architecture forbids calling the Wails emitter anywhere else in this package.
func (a *AppAPI) emit(name string, data any) {
	if a.ctx != nil {
		wailsrt.EventsEmit(a.ctx, name, data)
	}
	if s := a.eventSink.Load(); s != nil {
		(*s)(name, data)
	}
}
