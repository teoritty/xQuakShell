package detachwin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
)

// EventSnapshotRequested asks a detached window's frontend for its tab's current state; the
// answer goes back through DetachedWindowApp.SendSnapshot.
const EventSnapshotRequested = "DetachedSnapshotRequested"

// ErrWindowClosed is a call that could not finish because the main process went away.
var ErrWindowClosed = errors.New("detachwin: the main window is gone")

// childLink is a detached window's end of the pipe: it turns calls into frames and frames into
// results, events and the init payload.
type childLink struct {
	w   io.Writer
	wmu sync.Mutex

	nextID  atomic.Uint64
	mu      sync.Mutex
	pending map[uint64]chan Frame
	closed  bool

	initOnce  sync.Once
	initReady chan struct{}
	init      InitPayload

	emit func(name string, data json.RawMessage)
	quit func()
}

func newChildLink(w io.Writer, emit func(string, json.RawMessage), quit func()) *childLink {
	return &childLink{w: w, pending: map[uint64]chan Frame{}, initReady: make(chan struct{}), emit: emit, quit: quit}
}

// run reads the main process's frames until the pipe ends. The pipe ending is the main process
// exiting or crashing, so the window has nothing left to show and quits.
func (l *childLink) run(r io.Reader) {
	for {
		f, err := ReadFrame(r)
		if err != nil {
			break
		}
		l.dispatch(f)
	}
	l.mu.Lock()
	l.closed = true
	for id, ch := range l.pending {
		close(ch)
		delete(l.pending, id)
	}
	l.mu.Unlock()
	l.quit()
}

func (l *childLink) dispatch(f Frame) {
	switch f.Kind {
	case KindResult:
		l.mu.Lock()
		ch, ok := l.pending[f.ID]
		delete(l.pending, f.ID)
		l.mu.Unlock()
		if ok {
			ch <- f
		}
	case KindEvent:
		l.emit(f.Event, f.Data)
	case KindControl:
		l.control(f)
	}
}

func (l *childLink) control(f Frame) {
	switch f.Method {
	case ControlInit:
		l.initOnce.Do(func() {
			if err := json.Unmarshal(f.Data, &l.init); err != nil {
				slog.Error("detached window init decode failed", "err", err)
			}
			close(l.initReady)
		})
	case ControlSnapshot:
		l.emit(EventSnapshotRequested, nil)
	}
}

func (l *childLink) waitInit(ctx context.Context) (InitPayload, error) {
	select {
	case <-l.initReady:
		return l.init, nil
	case <-ctx.Done():
		return InitPayload{}, ctx.Err()
	}
}

// call runs one AppAPI method in the main process and waits for its result.
func (l *childLink) call(ctx context.Context, method string, args []json.RawMessage) (json.RawMessage, error) {
	id := l.nextID.Add(1)
	ch := make(chan Frame, 1)
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil, ErrWindowClosed
	}
	l.pending[id] = ch
	l.mu.Unlock()

	if err := l.send(Frame{Kind: KindCall, ID: id, Method: method, Args: args}); err != nil {
		l.forget(id)
		return nil, err
	}
	select {
	case f, ok := <-ch:
		if !ok {
			return nil, ErrWindowClosed
		}
		if f.Error != "" {
			return nil, errors.New(f.Error)
		}
		return f.Result, nil
	case <-ctx.Done():
		l.forget(id)
		return nil, ctx.Err()
	}
}

func (l *childLink) forget(id uint64) {
	l.mu.Lock()
	delete(l.pending, id)
	l.mu.Unlock()
}

func (l *childLink) sendControl(method string, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return l.send(Frame{Kind: KindControl, Method: method, Data: raw})
}

func (l *childLink) send(f Frame) error {
	l.wmu.Lock()
	defer l.wmu.Unlock()
	if err := WriteFrame(l.w, f); err != nil {
		return errors.Join(ErrWindowClosed, err)
	}
	return nil
}
