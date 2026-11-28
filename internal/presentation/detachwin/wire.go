// Package detachwin moves a tab into its own OS window and back (ADR-024).
//
// Wails v2 has one window per process, so a detached window is a child process of this binary. The
// main process keeps every session; the child forwards calls to it and receives its events over the
// child's stdin/stdout, framed by this file.
package detachwin

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// FrameKind says what a frame carries.
type FrameKind string

const (
	// KindCall asks the main process to run one AppAPI method; ID correlates the result.
	KindCall FrameKind = "call"
	// KindResult answers the KindCall with the same ID.
	KindResult FrameKind = "result"
	// KindEvent carries one backend event to a child.
	KindEvent FrameKind = "event"
	// KindControl manages the window itself; Method holds one of the Control* verbs.
	KindControl FrameKind = "control"
)

// Control verbs, carried in Frame.Method of a KindControl frame.
const (
	ControlInit       = "init"
	ControlReady      = "ready"
	ControlReturn     = "return"
	ControlDisconnect = "disconnect"
	ControlLock       = "lock"
	ControlDragHover  = "dragHover"
	ControlDragDrop   = "dragDrop"
	ControlFocus      = "focus"
	ControlSnapshot   = "snapshot"
)

// MaxFrameBytes caps one frame's body. It is far above any legitimate frame - a serialized
// terminal with its scrollback is the largest, in the hundreds of kilobytes - and low enough that a
// broken peer announcing a huge length cannot make this process allocate it.
const MaxFrameBytes = 16 << 20

var (
	// ErrFrameTooLarge is a frame whose body exceeds MaxFrameBytes, in either direction.
	ErrFrameTooLarge = errors.New("detachwin: frame too large")
	// ErrMalformedFrame is a frame whose body is not a JSON Frame.
	ErrMalformedFrame = errors.New("detachwin: malformed frame")
)

// Frame is one message on the pipe between the main process and a detached window.
type Frame struct {
	Kind   FrameKind         `json:"k"`
	ID     uint64            `json:"id,omitempty"`
	Method string            `json:"m,omitempty"`
	Args   []json.RawMessage `json:"a,omitempty"`
	Result json.RawMessage   `json:"r,omitempty"`
	// Error is the text of an error the main process returned. It is the same text the main
	// window would have received from the binding, which the handlers already keep user-safe.
	Error string          `json:"e,omitempty"`
	Event string          `json:"ev,omitempty"`
	Data  json.RawMessage `json:"d,omitempty"`
}

// WriteFrame writes f as a 4-byte big-endian length followed by its JSON body, in one Write so
// that concurrent writers serialised by the caller's mutex never interleave a header and a body.
func WriteFrame(w io.Writer, f Frame) error {
	body, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("encode frame: %w", err)
	}
	if len(body) > MaxFrameBytes {
		return ErrFrameTooLarge
	}
	buf := make([]byte, 4+len(body))
	binary.BigEndian.PutUint32(buf, uint32(len(body))) // #nosec G115 -- bounded by MaxFrameBytes above
	copy(buf[4:], body)
	if _, err := w.Write(buf); err != nil {
		return fmt.Errorf("write frame: %w", err)
	}
	return nil
}

// ReadFrame reads one frame. It returns io.EOF only on a clean end between frames, and
// io.ErrUnexpectedEOF when the stream stops inside one.
func ReadFrame(r io.Reader) (Frame, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return Frame{}, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n > MaxFrameBytes {
		return Frame{}, ErrFrameTooLarge
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		if errors.Is(err, io.EOF) {
			return Frame{}, io.ErrUnexpectedEOF
		}
		return Frame{}, err
	}
	var f Frame
	if err := json.Unmarshal(body, &f); err != nil {
		return Frame{}, fmt.Errorf("%w: %w", ErrMalformedFrame, err)
	}
	return f, nil
}
