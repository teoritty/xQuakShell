// Package mcplistener is the socket half of the MCP door: it accepts newline-delimited JSON on a
// loopback port, frames each line into the wire types, and answers or hangs up. It decides nothing
// about tools, sessions or pairing tokens - the door's Handler does - because a second copy of
// those decisions at the socket is a second, weaker enforcement point.
package mcplistener

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"

	"xquakshell/internal/domain"
	"xquakshell/internal/pkg/safego"
)

// maxLineBytes bounds one request line at 4 MiB. The guard exists before any parsing: the framing
// layer cannot know the caller is paired until it has the hello, and the hello is inside the line,
// so the size limit is the only protection the framing layer has against an unbounded write on a
// port that is open while pairing is on.
const maxLineBytes = 4 << 20

// Handler is the door's decision side. Returning an AIMCPError with Disconnect set means this
// connection is finished: the answer is written, then the socket closes.
type Handler interface {
	HandleMCPRequest(ctx context.Context, hello domain.AIMCPHello, req domain.AIMCPRequest) (any, *domain.AIMCPError)
}

type Listener struct {
	ln        net.Listener
	handler   Handler
	ctx       context.Context
	cancel    context.CancelFunc
	closeOnce sync.Once
}

// Start binds 127.0.0.1:0 and begins accepting. Port 0 is not laziness: two instances of the
// application, or a restart while an old harness is reconnecting, must never collide on a fixed
// port, and the endpoint file already carries whichever port was won.
func Start(handler Handler) (*Listener, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen for the MCP door: %w", err)
	}
	// Detached on purpose: the listener's life is the pairing setting's, not the settings save
	// that happened to start it. Deriving from the save's context would kill the listener the
	// moment the save returned, and deriving from a request context would do the same to a
	// request the pairing UI makes.
	ctx, cancel := context.WithCancel(context.Background())
	l := &Listener{ln: ln, handler: handler, ctx: ctx, cancel: cancel}
	safego.GoNamed("ai.mcp.accept", l.acceptLoop)
	return l, nil
}

// Addr returns the dial address ("127.0.0.1:<port>"), what the endpoint file records.
func (l *Listener) Addr() string { return l.ln.Addr().String() }

// Stop releases the port and cancels in-flight handler calls. It is idempotent: the settings save
// that turns pairing off and the application shutdown can both reach it for the same listener.
func (l *Listener) Stop() {
	l.closeOnce.Do(func() {
		l.cancel()
		if err := l.ln.Close(); err != nil {
			slog.Warn("closing the MCP door listener failed", "err", err)
		}
	})
}

func (l *Listener) acceptLoop() {
	for {
		conn, err := l.ln.Accept()
		if err != nil {
			// Every Stop closes the listener, so an accept failure after cancellation is the
			// expected exit, not a fault worth a log line.
			if l.ctx.Err() != nil {
				return
			}
			slog.Warn("MCP door accept failed", "err", err)
			return
		}
		safego.GoNamed("ai.mcp.conn", func() { l.serveConn(conn) })
	}
}

func (l *Listener) serveConn(conn net.Conn) {
	defer func() {
		if err := conn.Close(); err != nil {
			slog.Warn("closing an MCP door connection failed", "err", err)
		}
	}()
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 64<<10), maxLineBytes)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if !l.serveLine(conn, line) {
			return
		}
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			// Silently dropped: the peer is unauthenticated until the hello inside the line is
			// read, and a size probe does not deserve a description of the guard it hit.
			return
		}
		if l.ctx.Err() == nil {
			slog.Warn("MCP door connection read failed", "err", err)
		}
	}
}

// serveLine answers one request and reports whether the connection may live on.
func (l *Listener) serveLine(conn net.Conn, line string) bool {
	var req domain.AIMCPRequest
	if err := json.Unmarshal([]byte(line), &req); err != nil {
		return l.writeFrame(conn, nil, "the request line is not valid JSON")
	}
	result, aiErr := l.handler.HandleMCPRequest(l.ctx, req.Hello, req)
	if aiErr != nil {
		if !l.writeFrame(conn, req.ID, aiErr.Message) {
			return false
		}
		return !aiErr.Disconnect
	}
	return l.writeFrameWithResult(conn, req.ID, result)
}

func (l *Listener) writeFrame(conn net.Conn, id json.RawMessage, errMsg string) bool {
	return l.write(conn, wireFrame{ID: id, Error: errMsg})
}

func (l *Listener) writeFrameWithResult(conn net.Conn, id json.RawMessage, result any) bool {
	return l.write(conn, wireFrame{ID: id, Result: result})
}

// wireFrame keeps Result raw-pointer typed and Error string typed with omitempty each: a result
// of null and an empty error must not both or neither appear, and omitempty on an `any` field
// would drop a legitimate false or 0 payload the day someone advertises one.
type wireFrame struct {
	ID     json.RawMessage `json:"id"`
	Result any             `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func (l *Listener) write(conn net.Conn, f wireFrame) bool {
	raw, err := json.Marshal(f)
	if err != nil {
		// The frame contents are strings, numbers and broker payloads built in this process; an
		// unencodable value means a bug upstream, and the log says so while the peer loses the
		// answer - the alternative, hand-rolling a fallback frame per field type, hides it.
		slog.Warn("encoding an MCP door answer failed", "err", err)
		return true
	}
	if _, err := conn.Write(append(raw, '\n')); err != nil {
		return false
	}
	return true
}
