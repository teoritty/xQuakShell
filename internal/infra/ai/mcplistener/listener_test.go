package mcplistener

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"xquakshell/internal/domain"
)

// stubHandler records how the framing layer calls the decision side, so the tests below assert on
// the wire - framing, size limits, connection lifetime - and never on tool semantics.
type stubHandler struct {
	calls  chan domain.AIMCPRequest
	result any
	aiErr  *domain.AIMCPError
}

func (h *stubHandler) HandleMCPRequest(_ context.Context, _ domain.AIMCPHello, req domain.AIMCPRequest) (any, *domain.AIMCPError) {
	h.calls <- req
	return h.result, h.aiErr
}

func startListener(t *testing.T, h *stubHandler) *Listener {
	t.Helper()
	l, err := Start(h)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(l.Stop)
	return l
}

// connWithReader keeps one bufio.Reader per connection: a fresh reader per read would buffer the
// next frame into a reader the next assertion never looks at again.
func connWithReader(t *testing.T, l *Listener) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.Dial("tcp", l.Addr())
	if err != nil {
		t.Fatalf("dial %s: %v", l.Addr(), err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn, bufio.NewReader(conn)
}

func writeLine(t *testing.T, conn net.Conn, line string) {
	t.Helper()
	if _, err := conn.Write([]byte(line + "\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// readFrame returns nil when the connection closed instead of answering. The caller sets one read
// deadline per connection; an answer that never arrives is a test failure, not a closed connection.
func readFrame(t *testing.T, r *bufio.Reader) map[string]any {
	t.Helper()
	line, err := r.ReadString('\n')
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			t.Fatal("no answer within the read deadline")
		}
		// EOF, a reset mid-stream and a locally-closed socket are all "the listener hung up";
		// which of them Windows reports for a peer close is not an invariant worth pinning.
		return nil
	}
	var frame map[string]any
	if err := json.Unmarshal([]byte(line), &frame); err != nil {
		t.Fatalf("response %q is not a JSON frame: %v", line, err)
	}
	return frame
}

// A well-formed line is decoded into the wire types and answered on the same connection with the
// caller's own id echoed back: harnesses multiplex nothing, but they do match answers to calls.
func TestRoundTripEchoesIDAndReachesHandler(t *testing.T) {
	h := &stubHandler{calls: make(chan domain.AIMCPRequest, 4), result: map[string]any{"ok": true}}
	l := startListener(t, h)
	if !strings.HasPrefix(l.Addr(), "127.0.0.1:") {
		t.Errorf("Addr = %s, want a loopback-only listener", l.Addr())
	}
	conn, r := connWithReader(t, l)
	mustDeadline(t, conn)
	writeLine(t, conn, `{"id":7,"method":"tools/list","hello":{"proto":"xq-mcp/1","token":"t"}}`)

	frame := readFrame(t, r)
	if frame == nil {
		t.Fatal("connection closed without an answer")
	}
	if id, ok := frame["id"].(float64); !ok || id != 7 {
		t.Errorf("frame = %v, want the request id echoed", frame)
	}
	if res, ok := frame["result"].(map[string]any); !ok || res["ok"] != true {
		t.Errorf("frame = %v, want the handler result", frame)
	}
	select {
	case req := <-h.calls:
		if req.Method != "tools/list" || req.Hello.Proto != "xq-mcp/1" {
			t.Errorf("handler got %+v, want the decoded method and hello", req)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("handler was never reached")
	}
}

// The handler's Disconnect verdict ends the connection after the refusal is written: a door that
// keeps answering for a caller who cannot authenticate pays for every wrong guess.
func TestDisconnectVerdictClosesTheConnection(t *testing.T) {
	h := &stubHandler{calls: make(chan domain.AIMCPRequest, 4), aiErr: &domain.AIMCPError{Message: "bad pairing token", Disconnect: true}}
	l := startListener(t, h)
	conn, r := connWithReader(t, l)
	mustDeadline(t, conn)
	writeLine(t, conn, `{"id":1,"method":"tools/call"}`)

	frame := readFrame(t, r)
	if frame == nil || frame["error"] != "bad pairing token" {
		t.Fatalf("frame = %v, want the refusal sentence", frame)
	}
	if frame := readFrame(t, r); frame != nil {
		t.Fatalf("frame = %v after a disconnect verdict, want the connection closed", frame)
	}
}

// A line over 4 MiB is refused without being handed to the door, and the connection is dropped
// rather than kept alive at the limit: a peer that streams past the guard has no reason to be
// talking to a pairing-gated listener in the first place.
func TestOversizedLineIsDroppedWithoutReachingHandler(t *testing.T) {
	h := &stubHandler{calls: make(chan domain.AIMCPRequest, 4), result: map[string]any{"ok": true}}
	l := startListener(t, h)
	conn, r := connWithReader(t, l)
	mustDeadline(t, conn)

	blob := strings.Repeat("a", (4<<20)+16)
	line := `{"id":1,"method":"tools/call","params":{"name":"x","arguments":{"blob":"` + blob + `"}}}`
	// The listener may hang up while this write is still in flight; a failed write is the
	// refusal this test is about, not a harness error.
	if _, err := conn.Write([]byte(line + "\n")); err != nil {
		t.Logf("write failed, which is itself the drop this test asserts: %v", err)
	}

	if frame := readFrame(t, r); frame != nil {
		t.Fatalf("oversized line got an answer %v; want the connection dropped", frame)
	}
	select {
	case req := <-h.calls:
		t.Fatalf("handler was reached with a %d-byte line", len(req.Params.Arguments))
	case <-time.After(300 * time.Millisecond):
	}
}

// A malformed line is answered as a framing error without killing the connection: one typo in a
// 40-line transcript is not a reason to drop a correctly paired harness.
func TestMalformedLineAnswersWithoutDisconnecting(t *testing.T) {
	h := &stubHandler{calls: make(chan domain.AIMCPRequest, 4), result: map[string]any{"ok": true}}
	l := startListener(t, h)
	conn, r := connWithReader(t, l)
	mustDeadline(t, conn)

	writeLine(t, conn, "this is not json")
	frame := readFrame(t, r)
	if frame == nil || frame["error"] == nil {
		t.Fatalf("frame = %v, want a framing error", frame)
	}
	writeLine(t, conn, `{"id":2,"method":"tools/list"}`)
	if frame := readFrame(t, r); frame == nil || frame["result"] == nil {
		t.Fatalf("frame = %v, want the connection to still answer", frame)
	}
}

// Stop must not leave the accept goroutine holding the port: the settings save that turns pairing
// off calls Stop, and a listener that kept answering after it would keep sessions reachable from
// a pairing the user has already switched off.
func TestStopClosesTheListeningSocket(t *testing.T) {
	h := &stubHandler{calls: make(chan domain.AIMCPRequest, 4)}
	l, err := Start(h)
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr()
	l.Stop()

	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err == nil {
		conn.Close()
		t.Errorf("dialing %s after Stop connected; want the socket released", addr)
	}
}

func mustDeadline(t *testing.T, conn net.Conn) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
}
