package detachwin

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	wailsrt "github.com/wailsapp/wails/v2/pkg/runtime"
)

// EventCloseRequested tells a detached window's frontend the user pressed the OS close button.
// The frontend asks whether to return the tab, disconnect it, or do nothing.
const EventCloseRequested = "DetachedCloseRequested"

// initTimeout bounds how long the frontend waits for its tab; the hub sends it before anything
// else, so a window that has not heard by then never will.
const initTimeout = 10 * time.Second

// DetachedWindowApp is bound to a detached window. Wails derives the bridge path from the package
// and type, so the frontend finds it at window.go.detachwin.DetachedWindowApp (liveGateway.ts).
type DetachedWindowApp struct {
	ctx        context.Context
	link       *childLink
	allowClose atomic.Bool
}

// Call runs one AppAPI method in the main process. Every backend call the window's frontend makes
// arrives here; the window itself holds no session and no vault.
func (a *DetachedWindowApp) Call(method string, args []json.RawMessage) (json.RawMessage, error) {
	return a.link.call(a.ctx, method, args)
}

// Init returns the tab this window shows and the state it was handed with.
func (a *DetachedWindowApp) Init() (InitPayload, error) {
	ctx, cancel := context.WithTimeout(a.ctx, initTimeout)
	defer cancel()
	return a.link.waitInit(ctx)
}

// Ready reports that the frontend restored its tab and subscribed to events; output held back
// while the tab travelled is delivered from now on.
func (a *DetachedWindowApp) Ready() error {
	return a.link.sendControl(ControlReady, nil)
}

// ReturnToMain asks for the tab to go back. dropX/dropY is the screen point it was dropped on,
// or zero for "wherever the main window likes".
func (a *DetachedWindowApp) ReturnToMain(dropX, dropY int) error {
	return a.link.sendControl(ControlReturn, map[string]int{"dropX": dropX, "dropY": dropY})
}

// SendSnapshot answers EventSnapshotRequested with the tab's current state, opaque to Go.
func (a *DetachedWindowApp) SendSnapshot(snapshot json.RawMessage) error {
	return a.link.send(Frame{Kind: KindControl, Method: ControlSnapshot, Data: snapshot})
}

// CloseWindow closes the window without asking again: the user already chose, or the tab ended.
func (a *DetachedWindowApp) CloseWindow() {
	a.allowClose.Store(true)
	if a.ctx != nil {
		wailsrt.Quit(a.ctx)
	}
}

// beforeClose turns the OS close button into a question for the user; a misclick on the wrong X
// must not cost a session (ADR-024).
func (a *DetachedWindowApp) beforeClose(ctx context.Context) (prevent bool) {
	if a.allowClose.Load() {
		return false
	}
	wailsrt.EventsEmit(ctx, EventCloseRequested)
	return true
}

// placeWindow applies the size, position and title the tab was detached with.
func (a *DetachedWindowApp) placeWindow(ctx context.Context) {
	init, err := a.Init()
	if err != nil {
		slog.Warn("detached window never received its tab", "err", err)
		return
	}
	if init.Title != "" {
		wailsrt.WindowSetTitle(ctx, init.Title+" — xQuakShell")
	}
	if init.Width > 0 && init.Height > 0 {
		wailsrt.WindowSetSize(ctx, init.Width, init.Height)
	}
	a.attachWindowGlue(init.X, init.Y)
}

// glueAttempts × glueInterval bounds the wait for the native window to exist and be visible; it
// appears a moment after startup, and a window that never does has bigger problems than dragging.
const (
	glueAttempts = 40
	glueInterval = 100 * time.Millisecond
)

// attachWindowGlue starts reporting the window's own moves, for dropping it back onto the main
// window, and puts it under the pointer it was dragged out to. Both need the native window, which
// exists only shortly after startup; neither exists outside Windows, where this does nothing.
func (a *DetachedWindowApp) attachWindowGlue(x, y int) {
	reporter := newMoveReporter(a.link)
	for range glueAttempts {
		if err := watchWindowMoves(reporter); err == nil {
			if x != 0 || y != 0 {
				moveOwnWindow(x, y)
			}
			return
		}
		time.Sleep(glueInterval)
	}
	slog.Warn("detached window: native window not found; drag-to-return is unavailable")
}

// childAssetHandler serves what the window's embedded bundle does not contain by asking the main
// process, whose asset handlers know the installed plugins.
func childAssetHandler(link *childLink) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		arg, err := json.Marshal(r.URL.RequestURI())
		if err != nil {
			http.Error(w, "bad path", http.StatusBadRequest)
			return
		}
		raw, err := link.call(r.Context(), AssetMethod, []json.RawMessage{arg})
		var reply AssetReply
		if err == nil {
			err = json.Unmarshal(raw, &reply)
		}
		if err != nil {
			http.Error(w, "asset unavailable", http.StatusBadGateway)
			return
		}
		if reply.ContentType != "" {
			w.Header().Set("Content-Type", reply.ContentType)
		}
		w.WriteHeader(reply.Status)
		if _, err := w.Write(reply.Body); err != nil {
			slog.Debug("detached window asset write", "path", r.URL.Path, "err", err)
		}
	})
}
