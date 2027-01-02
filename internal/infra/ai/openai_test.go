package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"xquakshell/internal/domain"
	"xquakshell/internal/pkg/httpsafe"
)

const testAPIKey = "sk-test"

// recorded holds what a fake provider saw, so a test can assert on the bytes the adapter put on
// the wire rather than on what it meant to put there.
type recorded struct {
	header http.Header
	body   []byte
}

// providerThat answers every request with reply and records the request it answered.
func providerThat(t *testing.T, reply func(http.ResponseWriter), rec *recorded) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		rec.body = body
		rec.header = r.Header.Clone()
		reply(w)
	}))
}

func mustParse(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return u
}

func testCreds(baseURL, dialect string) domain.AICreds {
	return domain.AICreds{
		Dialect: dialect,
		BaseURL: baseURL,
		APIKey:  testAPIKey,
		Model:   "some-model",
	}
}

// sseData joins SSE data lines the way a provider frames them, blank line between events.
func sseData(lines ...string) string {
	var b strings.Builder
	for _, line := range lines {
		b.WriteString("data: ")
		b.WriteString(line)
		b.WriteString("\n\n")
	}
	return b.String()
}

// openAIWire mirrors the request fields the port is supposed to carry. Anything the adapter sends
// that is not listed here is dropped on decode, so the list doubles as the contract.
type openAIWire struct {
	Model    string `json:"model"`
	Stream   bool   `json:"stream"`
	Messages []struct {
		Role       string `json:"role"`
		Content    string `json:"content"`
		ToolCallID string `json:"tool_call_id"`
	} `json:"messages"`
	Tools []struct {
		Type     string `json:"type"`
		Function struct {
			Name       string         `json:"name"`
			Parameters map[string]any `json:"parameters"`
		} `json:"function"`
	} `json:"tools"`
}

func decodeBody(t *testing.T, rec *recorded, dst any) {
	t.Helper()
	if err := json.Unmarshal(rec.body, dst); err != nil {
		t.Fatalf("request body is not JSON: %v\nbody: %s", err, rec.body)
	}
}

func TestNewRejectsAnUnknownDialectAndNamesBothValidOnes(t *testing.T) {
	client, err := New("gemini")
	if err == nil {
		t.Fatalf("New(gemini) = %v, want an error", client)
	}
	for _, want := range []string{"openai", "anthropic"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("New(gemini) error %q does not name the allowed dialect %q", err, want)
		}
	}
}

func TestNewReturnsADifferentAdapterPerDialect(t *testing.T) {
	for _, dialect := range []string{domain.AIDialectOpenAI, domain.AIDialectAnthropic} {
		client, err := New(dialect)
		if err != nil {
			t.Fatalf("New(%q): %v", dialect, err)
		}
		if client == nil {
			t.Fatalf("New(%q) returned a nil client with a nil error", dialect)
		}
	}
}

func TestOpenAITurnSendsBearerAuthAndTheChatCompletionsShape(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}]}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds: testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages: []domain.AIMessage{
			{Role: "system", Content: "be brief"},
			{Role: "user", Content: "hello"},
			{Role: "assistant", Content: "yo"},
			{Role: "tool", Content: `{"ok":true}`, ToolCallID: "call_9", ToolName: "run_command"},
		},
		Tools: []domain.AIToolDef{{
			Name:        "list_dir",
			Description: "list a directory",
			SchemaJSON:  `{"type":"object","properties":{"path":{"type":"string"}}}`,
		}},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if res.Text != "hi" {
		t.Errorf("Text = %q, want %q", res.Text, "hi")
	}
	if got := rec.header.Get("Authorization"); got != "Bearer "+testAPIKey {
		t.Errorf("Authorization = %q, want %q", got, "Bearer "+testAPIKey)
	}

	var wire openAIWire
	decodeBody(t, rec, &wire)
	if wire.Model != "some-model" {
		t.Errorf("model = %q, want %q", wire.Model, "some-model")
	}
	if wire.Stream {
		t.Errorf("stream = true, want false when the caller passed no OnDelta")
	}
	wantRoles := []string{"system", "user", "assistant", "tool"}
	if len(wire.Messages) != len(wantRoles) {
		t.Fatalf("got %d messages, want %d", len(wire.Messages), len(wantRoles))
	}
	for i, role := range wantRoles {
		if wire.Messages[i].Role != role {
			t.Errorf("messages[%d].role = %q, want %q", i, wire.Messages[i].Role, role)
		}
	}
	if wire.Messages[3].ToolCallID != "call_9" {
		t.Errorf("tool message tool_call_id = %q, want call_9 so the provider can match the answer to the call",
			wire.Messages[3].ToolCallID)
	}
	if len(wire.Tools) != 1 || wire.Tools[0].Type != "function" {
		t.Fatalf("tools = %+v, want one tool of type function", wire.Tools)
	}
	if wire.Tools[0].Function.Name != "list_dir" {
		t.Errorf("tool name = %q, want list_dir", wire.Tools[0].Function.Name)
	}
	if wire.Tools[0].Function.Parameters["type"] != "object" {
		t.Errorf("tool parameters = %v, want the schema JSON passed through unchanged",
			wire.Tools[0].Function.Parameters)
	}
}

func TestOpenAITurnMapsToolCallsBackToPortCalls(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"let me look",`+
			`"tool_calls":[{"id":"call_1","type":"function","function":`+
			`{"name":"list_dir","arguments":"{\"path\":\"/tmp\"}"}}]},`+
			`"finish_reason":"tool_calls"}]}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages: []domain.AIMessage{{Role: "user", Content: "what is in /tmp"}},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if len(res.Calls) != 1 {
		t.Fatalf("got %d calls, want 1: %+v", len(res.Calls), res.Calls)
	}
	call := res.Calls[0]
	if call.ID != "call_1" {
		t.Errorf("call ID = %q, want call_1; the broker answers a call by its ID, so losing it orphans the result", call.ID)
	}
	if call.Name != "list_dir" {
		t.Errorf("call Name = %q, want list_dir", call.Name)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(call.ArgsJSON), &args); err != nil {
		t.Fatalf("ArgsJSON %q is not parseable JSON: %v", call.ArgsJSON, err)
	}
	if args["path"] != "/tmp" {
		t.Errorf("args path = %v, want /tmp", args["path"])
	}
	if res.Text != "let me look" {
		t.Errorf("Text = %q, want the prose the model sent alongside the call", res.Text)
	}
}

func TestOpenAIStreamForwardsDeltasInOrderAndKeepsTheWholeText(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sseData(
			`{"choices":[{"delta":{"content":"He"}}]}`,
			`{"choices":[{"delta":{"content":"llo "}}]}`,
			`{"choices":[{"delta":{"content":"there"}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"stop"}]}`,
			`[DONE]`,
		))
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var deltas []string
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages: []domain.AIMessage{{Role: "user", Content: "greet"}},
		OnDelta:  func(s string) { deltas = append(deltas, s) },
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if got, want := strings.Join(deltas, ""), "Hello there"; got != want {
		t.Errorf("streamed deltas joined to %q, want %q in arrival order", got, want)
	}
	if res.Text != "Hello there" {
		t.Errorf("Text = %q, want the same text the deltas carried", res.Text)
	}
	var wire openAIWire
	decodeBody(t, rec, &wire)
	if !wire.Stream {
		t.Errorf("stream = false, want true when the caller passed OnDelta")
	}
}

func TestOpenAIStreamReassemblesAToolCallSplitAcrossChunks(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sseData(
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_7","function":{"name":"chmod","arguments":"{\"mo"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"de\":\"0600\"}"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"call_8","function":{"name":"chown","arguments":"{}"}}]}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
			`[DONE]`,
		))
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages: []domain.AIMessage{{Role: "user", Content: "fix the modes"}},
		OnDelta:  func(string) {},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if len(res.Calls) != 2 {
		t.Fatalf("got %d calls, want 2: %+v", len(res.Calls), res.Calls)
	}
	if res.Calls[0].ID != "call_7" || res.Calls[0].Name != "chmod" {
		t.Errorf("call 0 = %+v, want call_7/chmod assembled from the fragments", res.Calls[0])
	}
	if res.Calls[0].ArgsJSON != `{"mode":"0600"}` {
		t.Errorf("call 0 ArgsJSON = %q, want the argument fragments concatenated into one JSON object",
			res.Calls[0].ArgsJSON)
	}
	if res.Calls[1].ID != "call_8" || res.Calls[1].Name != "chown" {
		t.Errorf("call 1 = %+v, want call_8/chown", res.Calls[1])
	}
}

func TestOpenAIHTTPErrorIsWrappedAndCarriesNoKeyBytes(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusUnauthorized)
		// A gateway that echoes the credential it rejected is exactly what this guards against,
		// so the body carries the key and the error must not.
		io.WriteString(w, `{"error":{"message":"Incorrect API key provided: `+testAPIKey+`"}}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages: []domain.AIMessage{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("Turn returned no error for HTTP 401")
	}
	if !errors.Is(err, ErrProviderStatus) {
		t.Errorf("Turn error %v does not wrap ErrProviderStatus, so the UI cannot tell a rejected credential from a dead network", err)
	}
	var status ErrStatus
	if !errors.As(err, &status) {
		t.Fatalf("Turn error %v does not carry the HTTP status the provider answered with", err)
	}
	if int(status) != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", int(status))
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error %q leaks the API key", err)
	}
}

func TestOpenAIStreamErrorIsWrappedAndCarriesNoKeyBytes(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `rate limited; key `+testAPIKey)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages: []domain.AIMessage{{Role: "user", Content: "hi"}},
		OnDelta:  func(string) {},
	})
	if err == nil {
		t.Fatal("Turn returned no error for HTTP 429")
	}
	if !errors.Is(err, ErrProviderStatus) {
		t.Errorf("Turn error %v does not wrap ErrProviderStatus", err)
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error %q leaks the API key", err)
	}
}

func TestOpenAICancelMidStreamStopsAndReportsTheCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sseData(`{"choices":[{"delta":{"content":"half an answer"}}]}`))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		// A second event, sent only if the client is still listening: the adapter must stop
		// forwarding the moment the caller cancels, not drain what the provider sends next.
		select {
		case <-time.After(150 * time.Millisecond):
			io.WriteString(w, sseData(`{"choices":[{"delta":{"content":" more than you asked for"}}]}`))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var streamed []string
	_, err = client.Turn(ctx, domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages: []domain.AIMessage{{Role: "user", Content: "long answer please"}},
		OnDelta: func(s string) {
			streamed = append(streamed, s)
			cancel()
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Turn error = %v, want one wrapping context.Canceled", err)
	}
	if len(streamed) != 1 {
		t.Errorf("got %d deltas before the cancel, want 1", len(streamed))
	}
}

// A tool definition whose schema is not JSON is the caller's bug, and the adapter is the last place
// that can still say which tool it was. Sending it off first turns the failure into a provider 400
// that names nothing, or a marshal error that names nothing either.
func TestTurnRefusesAMalformedToolSchemaWithoutAskingTheProvider(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		t.Error("the provider was asked to run a turn built from a malformed tool schema")
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages: []domain.AIMessage{{Role: "user", Content: "hi"}},
		Tools:    []domain.AIToolDef{{Name: "list_dir", SchemaJSON: `{"type": object`}},
	})
	if err == nil {
		t.Fatal("Turn accepted a tool schema that is not JSON")
	}
	if !strings.Contains(err.Error(), "list_dir") {
		t.Errorf("error %q does not name the tool whose schema is broken", err)
	}
	if rec.body != nil {
		t.Errorf("the provider received a request anyway: %s", rec.body)
	}
}

func TestTurnRefusesABodyLargerThanTheCap(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"`)
		io.WriteString(w, strings.Repeat("x", maxResponseBytes+1024))
		io.WriteString(w, `"}}]}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages: []domain.AIMessage{{Role: "user", Content: "hi"}},
	})
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("Turn error = %v, want ErrResponseTooLarge; an uncapped read lets a hostile endpoint exhaust the process", err)
	}
}

func TestStreamRefusesALineLargerThanTheCap(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\""+strings.Repeat("y", maxResponseBytes+1)+"\"}}]}\n\n")
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages: []domain.AIMessage{{Role: "user", Content: "hi"}},
		OnDelta:  func(string) {},
	})
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("Turn error = %v, want ErrResponseTooLarge", err)
	}
}

// The credential rides in a header on every request to this host. A redirect that leaves TLS would
// hand it to the new host in clear text, which is the same failure httpsafe exists for.
func TestTransportRefusesARedirectThatDropsTLS(t *testing.T) {
	tr := newTransport()
	if tr.httpClient.CheckRedirect == nil {
		t.Fatal("the AI transport installs no redirect policy, so a redirect could carry the key off TLS")
	}
	via := []*http.Request{{URL: mustParse(t, "https://api.example.com/v1/chat/completions")}}
	req := &http.Request{URL: mustParse(t, "http://evil.example.com/chat/completions")}
	if err := tr.httpClient.CheckRedirect(req, via); !errors.Is(err, httpsafe.ErrInsecureRedirect) {
		t.Errorf("CheckRedirect = %v, want ErrInsecureRedirect", err)
	}
}

// Reasoning-capable OpenAI-compatible providers (DeepSeek-R1, Qwen, most gateways) carry their
// deliberation in reasoning_content, separate from content. The chat panel renders it as its own
// live row, so it must reach OnThinking and the result without ever being folded into the answer.
func TestOpenAIStreamExtractsReasoningContent(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sseData(
			`{"choices":[{"delta":{"reasoning_content":"First, "}}]}`,
			`{"choices":[{"delta":{"reasoning_content":"check the host."}}]}`,
			`{"choices":[{"delta":{"content":"All "}}]}`,
			`{"choices":[{"delta":{"content":"good."}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"stop"}]}`,
			`[DONE]`,
		))
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var thinking, text []string
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages: []domain.AIMessage{{Role: "user", Content: "check"}},
		OnDelta:  func(s string) { text = append(text, s) },
		OnThinking: func(s string) {
			thinking = append(thinking, s)
		},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if got, want := strings.Join(thinking, ""), "First, check the host."; got != want {
		t.Errorf("thinking deltas joined to %q, want %q in arrival order", got, want)
	}
	if res.Text != "All good." {
		t.Errorf("Text = %q, want the answer text with reasoning kept out of it", res.Text)
	}
	if len(res.Thinking) != 1 || res.Thinking[0].Text != "First, check the host." {
		t.Errorf("Thinking = %+v, want one block holding the full reasoning", res.Thinking)
	}
}

func TestOpenAICompletionExtractsReasoningContent(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","reasoning_content":"Quiet work.","content":"Done.","finish_reason":"stop"}}]}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages: []domain.AIMessage{{Role: "user", Content: "do"}},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if res.Text != "Done." {
		t.Errorf("Text = %q, want the answer only", res.Text)
	}
	if len(res.Thinking) != 1 || res.Thinking[0].Text != "Quiet work." {
		t.Errorf("Thinking = %+v, want one block with the reasoning_content", res.Thinking)
	}
}

// The default model behind this setting sends no reasoning at all. Nothing may appear: no block,
// no callback, no empty row waiting downstream.
func TestOpenAISendsNoThinkingBlockWhenProviderGivesNone(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sseData(
			`{"choices":[{"delta":{"content":"plain answer"}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"stop"}]}`,
			`[DONE]`,
		))
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	called := false
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds:      testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages:   []domain.AIMessage{{Role: "user", Content: "hi"}},
		OnDelta:    func(string) {},
		OnThinking: func(string) { called = true },
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if res.Thinking != nil {
		t.Errorf("Thinking = %+v, want nil for a provider that sends none", res.Thinking)
	}
	if called {
		t.Errorf("OnThinking fired, want no callback when the provider sends no reasoning")
	}
}

// The live path is the one the chat panel actually drives, so the stream's own length marker needs
// the same visibility as the completion's: a cut answer mid-generation is otherwise indistinguishable
// from a finished one.
func TestOpenAIStreamMarksTruncatedWhenFinishReasonIsLength(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sseData(
			`{"choices":[{"delta":{"content":"cut mid-"}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"length"}]}`,
			`[DONE]`,
		))
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages: []domain.AIMessage{{Role: "user", Content: "long"}},
		OnDelta:  func(string) {},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if !res.Truncated {
		t.Errorf("Truncated = false, want true when the stream ends on finish_reason length")
	}
}

// Thinking counts toward the output cap, so a reasoning model can run out of room mid-answer with
// no HTTP error anywhere. Truncation has to be visible to the loop, which turns it into a note.
func TestOpenAIMarksTruncatedWhenFinishReasonIsLength(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"cut mid-"},"finish_reason":"length"}]}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages: []domain.AIMessage{{Role: "user", Content: "long"}},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if !res.Truncated {
		t.Errorf("Truncated = false, want true when finish_reason is length")
	}
}

// This dialect sends no thinking knob and never raises a cap, so a 400 here is only classified:
// it must surface as ErrAIRequestRejected for the service layer, must not retry, and must not
// echo the body - this fixture deliberately puts the key in the body to prove the capped error
// read used for classification never leaks it.
func TestOpenAI400WrapsErrAIRequestRejectedWithoutLeakingTheBody(t *testing.T) {
	rec := &recorded{}
	calls := 0
	srv := providerThat(t, func(w http.ResponseWriter) {
		calls++
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"bad model: `+testAPIKey+`"}}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages: []domain.AIMessage{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("Turn returned no error for HTTP 400")
	}
	if calls != 1 {
		t.Errorf("got %d requests, want one: this dialect has no knob to degrade", calls)
	}
	if !errors.Is(err, domain.ErrAIRequestRejected) {
		t.Errorf("Turn error %v does not wrap ErrAIRequestRejected", err)
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error %q leaks the API key from the provider error body", err)
	}
}
