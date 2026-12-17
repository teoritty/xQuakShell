package usecase

import (
	"context"
	"encoding/json"
	"testing"

	"xquakshell/internal/domain"
)

// fakeMCPBroker stands in for *AIBroker behind the door's narrow port. Every method records that
// it was reached, because the door's most important promises are negative: a request that fails
// the hello or hits a locked vault must produce zero broker calls, not a broker call that happens
// to answer "vault locked".
type fakeMCPBroker struct {
	calls []string

	execOrigin   domain.AIOrigin
	execSession  string
	execCommand  string
	execResult   domain.AIExecResult
	execErr      error
	listTargets  []domain.AITarget
	listTargetsE error
	genericErr   error
}

func (f *fakeMCPBroker) called(name string) { f.calls = append(f.calls, name) }

func (f *fakeMCPBroker) ListTargets(_ context.Context, o domain.AIOrigin) ([]domain.AITarget, error) {
	f.called(aiToolListTargets)
	_ = o
	if f.listTargetsE != nil {
		return nil, f.listTargetsE
	}
	return f.listTargets, nil
}

func (f *fakeMCPBroker) Exec(_ context.Context, o domain.AIOrigin, sessionID, command string) (domain.AIExecResult, error) {
	f.called(aiToolExec)
	f.execOrigin, f.execSession, f.execCommand = o, sessionID, command
	if f.execErr != nil {
		return domain.AIExecResult{}, f.execErr
	}
	return f.execResult, nil
}

func (f *fakeMCPBroker) RemoteList(_ context.Context, _ domain.AIOrigin, _ string, _ string) ([]domain.RemoteNode, error) {
	f.called(aiToolRemoteList)
	return nil, f.genericErr
}

func (f *fakeMCPBroker) RemoteRead(_ context.Context, _ domain.AIOrigin, _ string, _ string) ([]byte, error) {
	f.called(aiToolRemoteRead)
	return nil, f.genericErr
}

func (f *fakeMCPBroker) Upload(_ context.Context, _ domain.AIOrigin, _ string, _ string, _ string) error {
	f.called(aiToolUpload)
	return f.genericErr
}

func (f *fakeMCPBroker) Download(_ context.Context, _ domain.AIOrigin, _ string, _ string) (string, error) {
	f.called(aiToolDownload)
	return "", f.genericErr
}

func (f *fakeMCPBroker) OpenSession(_ context.Context, _ domain.AIOrigin, _ string) (string, error) {
	f.called(aiToolOpenSession)
	return "", f.genericErr
}

func (f *fakeMCPBroker) CloseSession(_ context.Context, _ domain.AIOrigin, _ string) error {
	f.called(aiToolCloseSession)
	return f.genericErr
}

func (f *fakeMCPBroker) ListConnections(_ context.Context) ([]domain.AISavedConnection, error) {
	f.called(aiToolListConnections)
	return nil, f.genericErr
}

// fakeMCPLockedSettings answers like the settings service does with a locked vault: one error for
// every read, so the door's vault-locked branch is driven by the real sentinel rather than by a
// type only the test constructs.
type fakeMCPLockedSettings struct{ err error }

func (f fakeMCPLockedSettings) GetSettings() (domain.AppSettings, error) {
	return domain.AppSettings{}, f.err
}

func mcpHarness(t *testing.T, broker *fakeMCPBroker, settingsErr error) *AIMCP {
	t.Helper()
	return NewAIMCP(AIMCPConfig{
		Broker:     broker,
		Settings:   fakeMCPLockedSettings{err: settingsErr},
		Token:      func() string { return "pairing-token" },
		AppVersion: "1.6.0",
	})
}

func goodHello() domain.AIMCPHello {
	return domain.AIMCPHello{Proto: domain.AIMCPProto, AppVersion: "1.6.0", Token: "pairing-token", LocalRoot: `C:\harness\project`}
}

func mustArgs(t *testing.T, args string) json.RawMessage {
	t.Helper()
	if args == "" {
		return nil
	}
	return json.RawMessage(args)
}

func toolResultError(t *testing.T, result any) string {
	t.Helper()
	m, ok := result.(map[string]any)
	if !ok {
		t.Fatalf("result = %#v, want a map carrying an error or a payload", result)
	}
	msg, _ := m["error"].(string)
	return msg
}

// A wrong or missing pairing token answers before any method runs and ends the connection: the
// token is the only thing between another local process and the user's open sessions, so the door
// refuses at the hello rather than method by method.
func TestMCPTokenRefusesEveryMethodWithoutTouchingBroker(t *testing.T) {
	for _, hello := range []domain.AIMCPHello{
		func() domain.AIMCPHello { h := goodHello(); h.Token = "guessed"; return h }(),
		func() domain.AIMCPHello { h := goodHello(); h.Token = ""; return h }(),
	} {
		broker := &fakeMCPBroker{}
		m := mcpHarness(t, broker, nil)
		_, aiErr := m.HandleRequest(context.Background(), hello, domain.AIMCPRequest{
			Method: "tools/call",
			Params: domain.AIMCPParams{Name: aiToolExec, Arguments: mustArgs(t, `{"sessionId":"s-1","command":"ls"}`)},
		})
		if aiErr == nil || !aiErr.Disconnect {
			t.Errorf("token %q: got %v, want a refusal that closes the connection", hello.Token, aiErr)
		}
		if _, aiErr := m.HandleRequest(context.Background(), hello, domain.AIMCPRequest{Method: "tools/list"}); aiErr == nil || !aiErr.Disconnect {
			t.Errorf("token %q: tools/list got %v, want the same refusal", hello.Token, aiErr)
		}
		if len(broker.calls) != 0 {
			t.Errorf("token %q: broker calls = %v, want none", hello.Token, broker.calls)
		}
	}
}

func TestMCPProtoMismatchClosesTheConnection(t *testing.T) {
	broker := &fakeMCPBroker{}
	m := mcpHarness(t, broker, nil)
	hello := goodHello()
	hello.Proto = "xq-mcp/2"
	_, aiErr := m.HandleRequest(context.Background(), hello, domain.AIMCPRequest{Method: "tools/list"})
	if aiErr == nil || !aiErr.Disconnect {
		t.Fatalf("got %v, want a protocol refusal that closes the connection", aiErr)
	}
	if len(broker.calls) != 0 {
		t.Errorf("broker calls = %v, want none after a protocol refusal", broker.calls)
	}
}

// The hello acknowledgement is the one request a version-skewed bridge may complete: the bridge
// builds its "bridge vX built for app vY" message out of the application version the ack carries,
// so refusing the ack would leave the user with a bare exit code instead of the sentence.
func TestMCPHelloAckSurvivesVersionSkewButMethodsDoNot(t *testing.T) {
	broker := &fakeMCPBroker{}
	m := mcpHarness(t, broker, nil)
	hello := goodHello()
	hello.AppVersion = "0.9.0"
	result, aiErr := m.HandleRequest(context.Background(), hello, domain.AIMCPRequest{Method: "hello"})
	if aiErr != nil {
		t.Fatalf("hello ack = %v, want it to answer so the bridge can report the skew", aiErr)
	}
	ack, ok := result.(map[string]any)
	if !ok || ack["appVersion"] != "1.6.0" || ack["proto"] != domain.AIMCPProto {
		t.Errorf("ack = %#v, want proto and this application's version", result)
	}
	_, aiErr = m.HandleRequest(context.Background(), hello, domain.AIMCPRequest{Method: "tools/list"})
	if aiErr == nil || !aiErr.Disconnect {
		t.Fatalf("skewed tools/list got %v, want a refusal that closes the connection", aiErr)
	}
}

// Review Focus 1: with the vault locked the harness gets the structured refusal, and the broker is
// never reached - a locked vault must not produce an audit-shaped broker attempt per call.
func TestMCPLockedVaultRefusesStructuredWithoutBroker(t *testing.T) {
	broker := &fakeMCPBroker{}
	m := mcpHarness(t, broker, domain.ErrVaultLocked)
	result, aiErr := m.HandleRequest(context.Background(), goodHello(), domain.AIMCPRequest{
		Method: "tools/call",
		Params: domain.AIMCPParams{Name: aiToolExec, Arguments: mustArgs(t, `{"sessionId":"s-1","command":"ls"}`)},
	})
	if aiErr != nil {
		t.Fatalf("protocol error = %v, want the refusal inside the tool result", aiErr)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(raw), `{"error":"vault locked; no AI targets available"}`; got != want {
		t.Errorf("locked-vault result = %s, want %s", got, want)
	}
	if len(broker.calls) != 0 {
		t.Errorf("broker calls = %v, want none while the vault is locked", broker.calls)
	}
}

// The harness is offered exactly AIToolDefs(): a tool list tuned for the harness and another one
// for the chat panel is two policies pretending to be one product.
func TestMCPToolsListEqualsAIToolDefs(t *testing.T) {
	broker := &fakeMCPBroker{}
	m := mcpHarness(t, broker, nil)
	result, aiErr := m.HandleRequest(context.Background(), goodHello(), domain.AIMCPRequest{Method: "tools/list"})
	if aiErr != nil {
		t.Fatalf("tools/list = %v, want the tool list", aiErr)
	}
	res, ok := result.(map[string]any)
	if !ok {
		t.Fatalf("result = %#v, want a map with a tools entry", result)
	}
	defs, ok := res["tools"].([]domain.AIToolDef)
	if !ok {
		t.Fatalf("tools entry = %#v, want []domain.AIToolDef", res["tools"])
	}
	want := AIToolDefs()
	if len(defs) != len(want) {
		t.Fatalf("advertised %d tools, want %d", len(defs), len(want))
	}
	for i := range want {
		if defs[i].Name != want[i].Name {
			t.Errorf("tool %d = %q, want %q", i, defs[i].Name, want[i].Name)
		}
	}
}

// The origin the broker is handed carries the mcp door, the session the call named and the local
// root the hello named - the three facts the broker's own checks and audits read, and nothing else
// about the harness.
func TestMCPExecRoutesToBrokerWithHarnessOrigin(t *testing.T) {
	broker := &fakeMCPBroker{execResult: domain.AIExecResult{Output: "ok\n", ExitCode: 0}}
	m := mcpHarness(t, broker, nil)
	result, aiErr := m.HandleRequest(context.Background(), goodHello(), domain.AIMCPRequest{
		Method: "tools/call",
		Params: domain.AIMCPParams{Name: aiToolExec, Arguments: mustArgs(t, `{"sessionId":"s-1","command":"ls"}`)},
	})
	if aiErr != nil {
		t.Fatalf("exec = %v, want a result", aiErr)
	}
	if len(broker.calls) != 1 || broker.calls[0] != aiToolExec {
		t.Fatalf("broker calls = %v, want exactly one exec", broker.calls)
	}
	if broker.execSession != "s-1" || broker.execCommand != "ls" {
		t.Errorf("broker got session %q command %q, want s-1 and ls", broker.execSession, broker.execCommand)
	}
	o := broker.execOrigin
	if o.Door != domain.AIDoorMCP || o.SessionID != "s-1" || o.LocalRoot != `C:\harness\project` {
		t.Errorf("origin = %+v, want the mcp door with the named session and the hello's local root", o)
	}
	res, ok := result.(map[string]any)
	if !ok || res["result"] == nil {
		t.Errorf("result = %#v, want the exec payload under a result entry", result)
	}
}

func TestMCPScopeRefusalReachesTheHarnessAsSentence(t *testing.T) {
	broker := &fakeMCPBroker{execErr: domain.ErrAITargetNotAllowed}
	m := mcpHarness(t, broker, nil)
	result, aiErr := m.HandleRequest(context.Background(), goodHello(), domain.AIMCPRequest{
		Method: "tools/call",
		Params: domain.AIMCPParams{Name: aiToolExec, Arguments: mustArgs(t, `{"sessionId":"someone-elses-tab","command":"ls"}`)},
	})
	if aiErr != nil {
		t.Fatalf("protocol error = %v, want the refusal inside the tool result", aiErr)
	}
	if got := toolResultError(t, result); got != domain.ErrAITargetNotAllowed.Error() {
		t.Errorf("result error = %q, want the scope sentence %q", got, domain.ErrAITargetNotAllowed.Error())
	}
}

// A tool name the harness invented is refused by name; it is never routed to a nearby tool, and
// an unknown method is answered without closing a correctly-paired connection.
func TestMCPUnknownToolAndMethodRefused(t *testing.T) {
	broker := &fakeMCPBroker{}
	m := mcpHarness(t, broker, nil)
	result, aiErr := m.HandleRequest(context.Background(), goodHello(), domain.AIMCPRequest{
		Method: "tools/call",
		Params: domain.AIMCPParams{Name: "destroy_everything"},
	})
	if aiErr != nil {
		t.Fatalf("protocol error = %v, want the refusal inside the tool result", aiErr)
	}
	if got := toolResultError(t, result); got == "" {
		t.Errorf("unknown tool result = %#v, want an error entry", result)
	}
	if len(broker.calls) != 0 {
		t.Errorf("broker calls = %v, want none for an unknown tool", broker.calls)
	}
	_, aiErr = m.HandleRequest(context.Background(), goodHello(), domain.AIMCPRequest{Method: "bogus/method"})
	if aiErr == nil || aiErr.Disconnect {
		t.Fatalf("unknown method = %v, want a refusal that keeps the connection open", aiErr)
	}
}

func TestMCPInternalProtocolMethodNames(t *testing.T) {
	if domain.AIMethodHello != "hello" || domain.AIMethodToolsList != "tools/list" || domain.AIMethodToolsCall != "tools/call" {
		t.Errorf("method names = %q %q %q, want hello, tools/list, tools/call",
			domain.AIMethodHello, domain.AIMethodToolsList, domain.AIMethodToolsCall)
	}
}
