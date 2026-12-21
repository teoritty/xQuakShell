package main

import (
	"encoding/json"
	"testing"

	"xquakshell/internal/domain"
)

// The refusal sentences and exit codes are the product here: a harness shows its user nothing but
// the bridge's one-line stderr and its exit status, so the table below is the whole support
// vocabulary of a pairing that failed. Every row pins the exact sentence a user reads.
func TestDecideHandshakeTable(t *testing.T) {
	ok := func() *helloAck {
		return &helloAck{Proto: domain.AIMCPProto, AppVersion: "2.0.0"}
	}
	tests := []struct {
		name       string
		ourVersion string
		token      string
		ack        *helloAck
		ackErr     string
		wantMsg    string
		wantCode   int
	}{
		{
			name:       "clean",
			ourVersion: "2.0.0",
			token:      "a-token",
			ack:        ok(),
			wantCode:   exitClean,
		},
		{
			name:       "endpoint file carries no token",
			ourVersion: "2.0.0",
			token:      "",
			ack:        ok(),
			wantMsg:    "no pairing token — enable it in Settings → AI",
			wantCode:   exitAuthRefused,
		},
		{
			name:       "application refuses the token",
			ourVersion: "2.0.0",
			token:      "stale-token",
			ackErr:     "pairing token refused",
			wantMsg:    "pairing token refused",
			wantCode:   exitAuthRefused,
		},
		{
			name:       "version skew",
			ourVersion: "1.6.0",
			token:      "a-token",
			ack:        ok(),
			wantMsg:    "bridge v1.6.0 built for app v2.0.0",
			wantCode:   exitVersionSkew,
		},
		{
			name:       "protocol skew",
			ourVersion: "2.0.0",
			token:      "a-token",
			ack:        &helloAck{Proto: "xq-mcp/0", AppVersion: "2.0.0"},
			wantMsg:    "this bridge speaks xq-mcp/1; the application answered xq-mcp/0",
			wantCode:   exitVersionSkew,
		},
		{
			name:       "listener answers nothing",
			ourVersion: "2.0.0",
			token:      "a-token",
			ack:        nil,
			wantMsg:    "the application did not answer the handshake",
			wantCode:   exitNoEndpoint,
		},
	}
	for _, tc := range tests {
		gotMsg, gotCode := decideHandshake(tc.ourVersion, tc.token, tc.ack, tc.ackErr)
		if gotCode != tc.wantCode {
			t.Errorf("%s: exit code = %d, want %d (msg %q)", tc.name, gotCode, tc.wantCode, gotMsg)
		}
		if gotMsg != tc.wantMsg {
			t.Errorf("%s: message = %q, want %q", tc.name, gotMsg, tc.wantMsg)
		}
	}
}

// The exit codes are a contract with whoever scripts around the bridge: 0 clean, 2 no endpoint,
// 3 auth refused, 4 version skew. Pinning the numbers, not just the names, is what keeps a
// reshuffle of the constants from silently reassigning meanings.
func TestExitCodesAreTheDocumentedNumbers(t *testing.T) {
	if exitClean != 0 || exitNoEndpoint != 2 || exitAuthRefused != 3 || exitVersionSkew != 4 {
		t.Errorf("exit codes = %d/%d/%d/%d, want 0/2/3/4", exitClean, exitNoEndpoint, exitAuthRefused, exitVersionSkew)
	}
}

func TestParseEndpointFile(t *testing.T) {
	ep, err := parseEndpoint([]byte(`{"port":49152,"token":"t0k","tokenFile":"/x/ai/mcp-endpoint.json"}`))
	if err != nil {
		t.Fatalf("valid endpoint: %v", err)
	}
	if ep.Port != 49152 || ep.Token != "t0k" {
		t.Errorf("endpoint = %+v, want port 49152 and token t0k", ep)
	}
	// A zero port names nothing to dial, and an unparsable file is the same "no endpoint" as a
	// missing one: in both cases the fix for the user is the same - start the application with
	// pairing enabled.
	for _, bad := range []string{`{"port":0,"token":"t"}`, `not json`, `{"token":"t"}`} {
		if _, err := parseEndpoint([]byte(bad)); err == nil {
			t.Errorf("parseEndpoint(%q) succeeded, want an error", bad)
		}
	}
}

// The hello the bridge writes must be decodable by the door: this pins the shared wire shape from
// the bridge side without involving a socket.
func TestHelloLineCarriesProtoVersionTokenAndRoot(t *testing.T) {
	line, err := json.Marshal(helloLine("tok", "/some/root"))
	if err != nil {
		t.Fatal(err)
	}
	var req domain.AIMCPRequest
	if err := json.Unmarshal(line, &req); err != nil {
		t.Fatalf("hello line does not decode as a door request: %v", err)
	}
	if req.Hello.Proto != domain.AIMCPProto || req.Hello.Token != "tok" || req.Hello.LocalRoot != "/some/root" {
		t.Errorf("hello = %+v, want the proto, token and root", req.Hello)
	}
}
