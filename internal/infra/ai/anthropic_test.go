package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"xquakshell/internal/domain"
)

// anthropicWire mirrors the request fields the Messages API needs. system is deliberately typed as
// a string: the port's system prompt has to be hoisted out of messages, because Anthropic rejects a
// message with role system.
type anthropicWire struct {
	Model     string `json:"model"`
	System    string `json:"system"`
	MaxTokens int    `json:"max_tokens"`
	Stream    bool   `json:"stream"`
	Messages  []struct {
		Role    string `json:"role"`
		Content []struct {
			Type      string         `json:"type"`
			Text      string         `json:"text"`
			ToolUseID string         `json:"tool_use_id"`
			Content   string         `json:"content"`
			Name      string         `json:"name"`
			Input     map[string]any `json:"input"`
		} `json:"content"`
	} `json:"messages"`
	Tools []struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		InputSchema map[string]any `json:"input_schema"`
	} `json:"tools"`
}

func TestAnthropicTurnSendsTheKeyAndVersionHeadersWithAHoistedSystemPrompt(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"type":"message","role":"assistant","content":[{"type":"text","text":"done"}],"stop_reason":"end_turn"}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds: testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages: []domain.AIMessage{
			{Role: "system", Content: "be brief"},
			{Role: "user", Content: "hello"},
			{Role: "assistant", Content: "yo"},
			{Role: "tool", Content: `{"ok":true}`, ToolCallID: "toolu_4", ToolName: "list_dir"},
		},
		Tools: []domain.AIToolDef{
			{
				Name:        "list_dir",
				Description: "list a directory",
				SchemaJSON:  `{"type":"object","properties":{"path":{"type":"string"}}}`,
			},
			// A broker tool that declares no schema still has to be advertised: this dialect
			// requires input_schema, so the adapter has to fill in an empty object rather than
			// omit the field or drop the tool.
			{Name: "whoami"},
		},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if res.Text != "done" {
		t.Errorf("Text = %q, want done", res.Text)
	}
	if len(res.Calls) != 0 {
		t.Errorf("calls = %+v, want none for stop_reason end_turn", res.Calls)
	}
	if got := rec.header.Get("x-api-key"); got != testAPIKey {
		t.Errorf("x-api-key = %q, want %q", got, testAPIKey)
	}
	if got := rec.header.Get("anthropic-version"); got == "" {
		t.Error("anthropic-version is empty; the API rejects an unversioned request")
	}
	if got := rec.header.Get("Authorization"); got != "" {
		t.Errorf("Authorization = %q, want unset: this dialect authenticates with x-api-key", got)
	}

	var wire anthropicWire
	decodeBody(t, rec, &wire)
	if wire.Model != "some-model" {
		t.Errorf("model = %q, want some-model", wire.Model)
	}
	if wire.MaxTokens <= 0 {
		t.Errorf("max_tokens = %d, want a positive number: Messages requires one and the request fails without it", wire.MaxTokens)
	}
	if wire.System != "be brief" {
		t.Errorf("system = %q, want the system prompt hoisted out of messages", wire.System)
	}
	wantRoles := []string{"user", "assistant", "user"}
	if len(wire.Messages) != len(wantRoles) {
		t.Fatalf("got %d messages, want %d: %+v", len(wire.Messages), len(wantRoles), wire.Messages)
	}
	for i, role := range wantRoles {
		if wire.Messages[i].Role != role {
			t.Errorf("messages[%d].role = %q, want %q (Anthropic has no system role in messages)", i, wire.Messages[i].Role, role)
		}
	}
	last := wire.Messages[2].Content
	if len(last) != 1 || last[0].Type != "tool_result" {
		t.Fatalf("last message content = %+v, want one tool_result block", last)
	}
	if last[0].ToolUseID != "toolu_4" {
		t.Errorf("tool_result tool_use_id = %q, want toolu_4 so the answer binds to the call it answers", last[0].ToolUseID)
	}
	if last[0].Content != `{"ok":true}` {
		t.Errorf("tool_result content = %q, want the tool output unchanged", last[0].Content)
	}
	if len(wire.Tools) != 2 {
		t.Fatalf("got %d tools, want both advertised: %+v", len(wire.Tools), wire.Tools)
	}
	if wire.Tools[0].Name != "list_dir" {
		t.Errorf("tool 0 name = %q, want list_dir", wire.Tools[0].Name)
	}
	if wire.Tools[0].InputSchema["type"] != "object" {
		t.Errorf("input_schema = %v, want the port's schema JSON passed through", wire.Tools[0].InputSchema)
	}
	if wire.Tools[1].Name != "whoami" || wire.Tools[1].InputSchema == nil {
		t.Errorf("tool 1 = %+v, want whoami with a non-nil input_schema", wire.Tools[1])
	} else if wire.Tools[1].InputSchema["properties"] == nil {
		t.Errorf("tool 1 input_schema = %v, want an empty object schema for a tool with no declared arguments",
			wire.Tools[1].InputSchema)
	}
}

func TestAnthropicToolUseBlocksBecomeCallsWithRawArgs(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"type":"message","role":"assistant","content":[`+
			`{"type":"text","text":"let me look"},`+
			`{"type":"tool_use","id":"toolu_1","name":"list_dir","input":{"path":"/tmp","recursive":false}}],`+
			`"stop_reason":"tool_use"}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages: []domain.AIMessage{{Role: "user", Content: "what is in /tmp"}},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if len(res.Calls) != 1 {
		t.Fatalf("got %d calls, want 1 for stop_reason tool_use: %+v", len(res.Calls), res.Calls)
	}
	call := res.Calls[0]
	if call.ID != "toolu_1" {
		t.Errorf("call ID = %q, want toolu_1; a tool result is matched to its call by this ID alone", call.ID)
	}
	if call.Name != "list_dir" {
		t.Errorf("call Name = %q, want list_dir", call.Name)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(call.ArgsJSON), &args); err != nil {
		t.Fatalf("ArgsJSON %q is not parseable JSON: %v", call.ArgsJSON, err)
	}
	if args["path"] != "/tmp" || args["recursive"] != false {
		t.Errorf("args = %v, want both fields the model asked for", args)
	}
	if res.Text != "let me look" {
		t.Errorf("Text = %q, want the prose block that came before the tool_use block", res.Text)
	}
}

func TestAnthropicStreamAssemblesToolUseBlocksFromContentBlockEvents(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w,
			"event: message_start\n"+
				"data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"role\":\"assistant\"}}\n\n"+
				"event: content_block_start\n"+
				"data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n"+
				"event: content_block_delta\n"+
				"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"sure\"}}\n\n"+
				"event: content_block_stop\n"+
				"data: {\"type\":\"content_block_stop\",\"index\":0}\n\n"+
				"event: content_block_start\n"+
				"data: {\"type\":\"content_block_start\",\"index\":1,\"content_block\":{\"type\":\"tool_use\",\"id\":\"toolu_9\",\"name\":\"chmod\",\"input\":{}}}\n\n"+
				"event: content_block_delta\n"+
				"data: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\\\"mode\\\":\"}}\n\n"+
				"event: content_block_delta\n"+
				"data: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"\\\"0600\\\"}\"}}\n\n"+
				"event: content_block_start\n"+
				"data: {\"type\":\"content_block_start\",\"index\":2,\"content_block\":{\"type\":\"tool_use\",\"id\":\"toolu_10\",\"name\":\"ping\",\"input\":{}}}\n\n"+
				"event: message_delta\n"+
				"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"tool_use\"}}\n\n"+
				"event: message_stop\n"+
				"data: {\"type\":\"message_stop\"}\n\n")
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var deltas []string
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages: []domain.AIMessage{{Role: "user", Content: "fix the modes"}},
		OnDelta:  func(s string) { deltas = append(deltas, s) },
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if len(deltas) != 1 || deltas[0] != "sure" {
		t.Errorf("deltas = %q, want exactly the text_delta and no argument fragments", deltas)
	}
	if res.Text != "sure" {
		t.Errorf("Text = %q, want sure", res.Text)
	}
	if len(res.Calls) != 2 {
		t.Fatalf("got %d calls, want 2: %+v", len(res.Calls), res.Calls)
	}
	if res.Calls[0].ID != "toolu_9" || res.Calls[0].Name != "chmod" {
		t.Errorf("call 0 = %+v, want toolu_9/chmod", res.Calls[0])
	}
	if res.Calls[0].ArgsJSON != `{"mode":"0600"}` {
		t.Errorf("call 0 ArgsJSON = %q, want the partial_json fragments joined into one object", res.Calls[0].ArgsJSON)
	}
	if res.Calls[1].ID != "toolu_10" {
		t.Errorf("call 1 = %+v, want toolu_10", res.Calls[1])
	}
	if res.Calls[1].ArgsJSON != "{}" {
		t.Errorf("call 1 ArgsJSON = %q, want {} for a call the model sent with no arguments", res.Calls[1].ArgsJSON)
	}
	var wire anthropicWire
	decodeBody(t, rec, &wire)
	if !wire.Stream {
		t.Errorf("stream = false, want true when the caller passed OnDelta")
	}
}

func TestAnthropicStreamReportsAProviderErrorWithoutLeakingTheKey(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"authentication_error\",\"message\":\"invalid x-api-key: "+testAPIKey+"\"}}\n\n")
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages: []domain.AIMessage{{Role: "user", Content: "hi"}},
		OnDelta:  func(string) {},
	})
	if err == nil {
		t.Fatal("Turn returned no error for a provider error event")
	}
	if !errors.Is(err, ErrProviderStatus) {
		t.Errorf("Turn error %v does not wrap ErrProviderStatus", err)
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error %q leaks the API key", err)
	}
}

func TestAnthropicHTTPErrorCarriesNoKeyBytes(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key: `+testAPIKey+`"}}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages: []domain.AIMessage{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("Turn returned no error for HTTP 401")
	}
	var status ErrStatus
	if !errors.As(err, &status) || int(status) != http.StatusUnauthorized {
		t.Errorf("Turn error = %v, want an ErrStatus(401)", err)
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error %q leaks the API key", err)
	}
}

func TestAnthropicCancelMidStreamStopsAndReportsTheCancellation(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"half\"}}\n\n")
	}, rec)
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.Turn(ctx, domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages: []domain.AIMessage{{Role: "user", Content: "long answer please"}},
		OnDelta: func(s string) {
			cancel()
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Turn error = %v, want one wrapping context.Canceled", err)
	}
}
