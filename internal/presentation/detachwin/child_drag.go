package detachwin

import (
	"log/slog"

	"xquakshell/internal/pkg/safego"
)

// moveReporter carries a detached window's own moves to the main process, so dropping the window
// onto the main one can return its tab (ADR-024).
//
// The calls come from the window procedure, on the thread that runs the window's message loop. A
// write to the pipe can block, and blocking there freezes the window mid-drag, so the calls only
// leave the point in a one-slot mailbox - a newer hover replaces an older one, since only where
// the window is now matters - and a goroutine does the writing.
type moveReporter struct {
	link  *childLink
	hover chan screenPoint
	drop  chan screenPoint
	done  chan struct{}
}

func newMoveReporter(link *childLink) *moveReporter {
	r := &moveReporter{
		link:  link,
		hover: make(chan screenPoint, 1),
		drop:  make(chan screenPoint, 1),
		done:  make(chan struct{}),
	}
	safego.GoNamed("detachwin.moveReporter", r.run)
	return r
}

func (r *moveReporter) moved(x, y int) { offerLatest(r.hover, screenPoint{X: x, Y: y}) }

func (r *moveReporter) dropped(x, y int) { offerLatest(r.drop, screenPoint{X: x, Y: y}) }

func (r *moveReporter) stop() { close(r.done) }

// offerLatest puts p in a one-slot channel without ever waiting, replacing what is there.
func offerLatest(ch chan screenPoint, p screenPoint) {
	for {
		select {
		case ch <- p:
			return
		default:
		}
		select {
		case <-ch:
		default:
		}
	}
}

func (r *moveReporter) run() {
	for {
		select {
		case <-r.done:
			return
		case p := <-r.hover:
			r.send(ControlDragHover, p)
		case p := <-r.drop:
			// A hover still waiting is older than the drop; sending it after would re-light the
			// main window after the window was let go.
			select {
			case <-r.hover:
			default:
			}
			r.send(ControlDragDrop, p)
		}
	}
}

func (r *moveReporter) send(verb string, p screenPoint) {
	if err := r.link.sendControl(verb, p); err != nil {
		slog.Debug("detached window move report dropped", "verb", verb, "err", err)
	}
}
