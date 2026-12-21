package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"

	"xquakshell/internal/domain"
	"xquakshell/internal/infra/ai/mcplistener"
	"xquakshell/internal/usecase"
)

// roundTripBroker answers exec with a fixed result and records the session it was asked to run
// in, standing in for the real broker behind the real door. The point of this test is the path
// between the two binaries end to end - harness JSON-RPC in, xq-mcp/1 line out, and back - not
// the broker's own policy, which has its own suites.
type roundTripBroker struct {
	execSessions []string
}

func (b *roundTripBroker) ListTargets(_ context.Context, _ domain.AIOrigin) ([]domain.AITarget, error) {
	return []domain.AITarget{{SessionID: "s-1", Open: true}}, nil
}

func (b *roundTripBroker) Exec(_ context.Context, _ domain.AIOrigin, sessionID, _ string) (domain.AIExecResult, error) {
	b.execSessions = append(b.execSessions, sessionID)
	return domain.AIExecResult{Output: "hello from the session\n", ExitCode: 0}, nil
}

func (b *roundTripBroker) RemoteList(_ context.Context, _ domain.AIOrigin, _ string, _ string) ([]domain.RemoteNode, error) {
	return nil, nil
}

func (b *roundTripBroker) RemoteRead(_ context.Context, _ domain.AIOrigin, _ string, _ string) ([]byte, error) {
	return nil, nil
}

func (b *roundTripBroker) Upload(_ context.Context, _ domain.AIOrigin, _ string, _ string, _ string) error {
	return nil
}

func (b *roundTripBroker) Download(_ context.Context, _ domain.AIOrigin, _ string, _ string) (string, error) {
	return "", nil
}

func (b *roundTripBroker) OpenSession(_ context.Context, _ domain.AIOrigin, _ string) (string, error) {
	return "", nil
}

func (b *roundTripBroker) CloseSession(_ context.Context, _ domain.AIOrigin, _ string) error {
	return nil
}

func (b *roundTripBroker) ListConnections(_ context.Context) ([]domain.AISavedConnection, error) {
	return []domain.AISavedConnection{{ConnectionID: "c-9", Name: "db-01"}}, nil
}

type openSettings struct{}

func (openSettings) GetSettings() (domain.AppSettings, error) { return domain.AppSettings{}, nil }

// doorAdapter glues the door's HandleRequest to the listener's Handler shape; main_ai.go wires the
// same adapter for the real application, and if these two signatures ever drift, this file is
// where it shows up first.
type doorAdapter struct{ door *usecase.AIMCP }

func (d doorAdapter) HandleMCPRequest(ctx context.Context, hello domain.AIMCPHello, req domain.AIMCPRequest) (any, *domain.AIMCPError) {
	return d.door.HandleRequest(ctx, hello, req)
}

func TestStdioRoundTripAgainstInProcessListener(t *testing.T) {
	broker := &roundTripBroker{}
	door := usecase.NewAIMCP(usecase.AIMCPConfig{
		Broker:     broker,
		Settings:   openSettings{},
		Token:      func() string { return "harness-token" },
		AppVersion: AppVersion,
	})
	ln, err := mcplistener.Start(doorAdapter{door})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ln.Stop)

	conn, err := net.Dial("tcp", ln.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })

	client := newDoorClient(conn, domain.AIMCPHello{LocalRoot: t.TempDir()})
	ack, ackErr := client.handshake("harness-token")
	if msg, code := decideHandshake(AppVersion, "harness-token", ack, ackErr); code != exitClean {
		t.Fatalf("handshake refused (code %d): %s", code, msg)
	}

	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"exec","arguments":{"sessionId":"s-1","command":"echo hi"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"bogus"}`,
	}, "\n") + "\n"
	var out bytes.Buffer
	if code := serveStdio(strings.NewReader(in), &out, client); code != exitClean {
		t.Fatalf("serveStdio exit = %d, want clean", code)
	}

	lines := decodeLines(t, out.String())
	if len(lines) != 4 {
		t.Fatalf("got %d answers, want 4 (the notification must not be answered): %v", len(lines), lines)
	}
	init := lines[0]
	if si, ok := init["result"].(map[string]any)["serverInfo"].(map[string]any); !ok || si["version"] != AppVersion {
		t.Errorf("initialize = %v, want serverInfo carrying this bridge's version", init)
	}

	tools := lines[1]["result"].(map[string]any)["tools"].([]any)
	if len(tools) != len(usecase.AIToolDefs()) {
		t.Fatalf("tools/list offered %d tools, want %d", len(tools), len(usecase.AIToolDefs()))
	}
	first := tools[0].(map[string]any)
	if first["inputSchema"] == nil || first["name"] == nil {
		t.Errorf("tool entry = %v, want MCP name/inputSchema keys", first)
	}

	call := lines[2]["result"].(map[string]any)
	if call["isError"] == true {
		t.Fatalf("exec round trip reported an error: %v", call)
	}
	text := call["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "hello from the session") {
		t.Errorf("exec text = %q, want the broker output", text)
	}
	if len(broker.execSessions) != 1 || broker.execSessions[0] != "s-1" {
		t.Errorf("broker sessions = %v, want exactly s-1", broker.execSessions)
	}

	if errObj, ok := lines[3]["error"].(map[string]any); !ok || errObj["code"] != float64(-32601) {
		t.Errorf("unknown method answer = %v, want JSON-RPC -32601", lines[3])
	}
}

// The exit codes promised in the brief, observed through the real entry path (endpoint file on
// disk, real socket, real door) rather than through decideHandshake alone: 2 when there is no
// endpoint to dial, 3 when the pairing is refused, 4 when the two halves were built for each
// other's version.
func TestRunExitCodesAgainstRealParts(t *testing.T) {
	dir := t.TempDir()

	var stderr bytes.Buffer
	if code := run([]string{dir + "/missing.json"}, strings.NewReader(""), &stderr); code != exitNoEndpoint {
		t.Errorf("missing endpoint file: exit = %d, want %d", code, exitNoEndpoint)
	}

	doorFor := func(appVersion string) *mcplistener.Listener {
		door := usecase.NewAIMCP(usecase.AIMCPConfig{
			Broker:     &roundTripBroker{},
			Settings:   openSettings{},
			Token:      func() string { return "right-token" },
			AppVersion: appVersion,
		})
		ln, err := mcplistener.Start(doorAdapter{door})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(ln.Stop)
		return ln
	}

	writeEndpoint := func(t *testing.T, ln *mcplistener.Listener, token string) string {
		t.Helper()
		parts := strings.Split(ln.Addr(), ":")
		port, err := strconv.Atoi(parts[len(parts)-1])
		if err != nil {
			t.Fatal(err)
		}
		path := dir + "/endpoint-" + token + ".json"
		raw, err := json.Marshal(map[string]any{"port": port, "token": token, "tokenFile": path})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	ln := doorFor(AppVersion)
	if code := run([]string{writeEndpoint(t, ln, "wrong-token")}, strings.NewReader(""), &stderr); code != exitAuthRefused {
		t.Errorf("wrong pairing token: exit = %d, want %d", code, exitAuthRefused)
	}

	ln = doorFor("9.9.9")
	if code := run([]string{writeEndpoint(t, ln, "right-token")}, strings.NewReader(""), &stderr); code != exitVersionSkew {
		t.Errorf("version skew: exit = %d, want %d", code, exitVersionSkew)
	}
}

func decodeLines(t *testing.T, out string) []map[string]any {
	t.Helper()
	var frames []map[string]any
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var frame map[string]any
		if err := json.Unmarshal([]byte(line), &frame); err != nil {
			t.Fatalf("answer %q is not JSON: %v", line, err)
		}
		frames = append(frames, frame)
	}
	return frames
}
