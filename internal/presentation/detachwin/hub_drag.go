package detachwin

import "encoding/json"

// EventDragHover tells the main window a detached window is being dragged over it (or no longer
// is), so it can show that releasing there brings the tab back. Payload: DragHover.
const EventDragHover = "DetachedDragHover"

// DragHover is the payload of EventDragHover.
type DragHover struct {
	Inside bool `json:"inside"`
}

// Rect is a window's screen rectangle in physical pixels, Right and Bottom exclusive - the shape
// GetWindowRect reports, which is also the shape the cursor position it is compared with uses.
type Rect struct {
	Left, Top, Right, Bottom int
}

// Contains reports whether a screen point lies on the window.
func (r Rect) Contains(x, y int) bool {
	return x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom
}

type screenPoint struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// overMain reports whether a point from a detached window's drag lies on the main window. It is
// false wherever the platform cannot say where the main window is - Wayland, or a main window
// that is minimized - and dragging then simply moves the window.
func (h *Hub) overMain(data json.RawMessage) (screenPoint, bool) {
	var p screenPoint
	if err := json.Unmarshal(data, &p); err != nil || h.opts.MainWindowRect == nil {
		return p, false
	}
	r, ok := h.opts.MainWindowRect()
	return p, ok && r.Contains(p.X, p.Y)
}

func (h *Hub) dragHover(w *window, data json.RawMessage) {
	_, inside := h.overMain(data)
	h.setHover(w, inside)
}

// dragDrop is the end of a window move. Released over the main window, the tab goes back and
// lands in the tile under the pointer; released anywhere else, the window has merely moved.
func (h *Hub) dragDrop(w *window, data json.RawMessage) {
	p, inside := h.overMain(data)
	h.setHover(w, false)
	if !inside {
		return
	}
	h.mu.Lock()
	w.beginReturnLocked(h, p.X, p.Y)
	h.mu.Unlock()
}

// setHover reports a change only: a drag produces a move event per pixel, and the main window
// needs to hear about entering and leaving, not about every step in between.
func (h *Hub) setHover(w *window, inside bool) {
	h.mu.Lock()
	changed := w.hoverInside != inside
	w.hoverInside = inside
	h.mu.Unlock()
	if changed {
		h.opts.ToMain(EventDragHover, DragHover{Inside: inside})
	}
}
