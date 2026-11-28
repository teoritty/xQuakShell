package detachwin

import (
	"encoding/json"
	"errors"
	"log/slog"

	"xquakshell/internal/pkg/safego"
)

// laneFrames bounds the ordered calls waiting for one window. Keystrokes arrive far slower than
// they are answered; a lane this full is a window flooding the pipe, and its excess is refused.
const laneFrames = 1024

// errCallUnavailable is what a window's user sees when the dispatcher itself refused a call:
// the internal reason - an unknown or denied method, malformed arguments, a handler bug - is
// logged, never shown (CLAUDE.md §5.2).
var errCallUnavailable = errors.New("this action is not available in a separate window")

// dispatchCall answers a window's call: on its own goroutine, or in the window's ordered lane for
// the OrderedMethods, where a later keystroke must never overtake an earlier one.
func (h *Hub) dispatchCall(w *window, call Frame) {
	if !h.ordered[call.Method] {
		safego.GoNamed("detachwin.call", func() { h.answer(w, call) })
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if w.closed {
		return
	}
	select {
	case w.lane <- call:
	default:
		w.sendLocked(h, Frame{Kind: KindResult, ID: call.ID, Error: errCallUnavailable.Error()})
	}
}

func (h *Hub) answer(w *window, call Frame) {
	var res json.RawMessage
	var err error
	if call.Method == AssetMethod {
		res, err = h.serveAsset(call.Args)
	} else {
		res, err = h.opts.Dispatcher.Call(call.Method, call.Args)
	}
	reply := Frame{Kind: KindResult, ID: call.ID, Result: res}
	if err != nil {
		reply.Result, reply.Error = nil, userMessage(call.Method, err).Error()
	}
	h.mu.Lock()
	w.sendLocked(h, reply)
	h.mu.Unlock()
}

// userMessage keeps the AppAPI's own errors - already written for the user - and replaces the
// dispatcher's, which name Go methods and JSON types.
func userMessage(method string, err error) error {
	for _, internal := range []error{ErrUnknownMethod, ErrDeniedMethod, ErrBadArgs, ErrMethodPanicked} {
		if errors.Is(err, internal) {
			slog.Warn("detached window call refused", "method", method, "err", err)
			return errCallUnavailable
		}
	}
	return err
}

func routedOnly(q []queued) []queued {
	out := q[:0:0]
	for _, ev := range q {
		if ev.routed {
			out = append(out, ev)
		}
	}
	return out
}
