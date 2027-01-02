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
	Model     string          `json:"model"`
	System    string          `json:"system"`
	MaxTokens int             `json:"max_tokens"`
	Thinking  json.RawMessage `json:"thinking"`
	Stream    bool            `json:"stream"`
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

// The streaming thinking events are verified against platform.claude.com/docs/en/build-with-claude/streaming:
// content_block_start carries the empty block, thinking_delta carries the summary text in a `thinking`
// field, and signature_delta carries the integrity signature just before content_block_stop.
func TestAnthropicStreamCollectsThinkingSummaryAndSignature(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w,
			"event: content_block_start\n"+
				"data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"thinking\",\"thinking\":\"\",\"signature\":\"\"}}\n\n"+
				"event: content_block_delta\n"+
				"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"First, \"}}\n\n"+
				"event: content_block_delta\n"+
				"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"check the host.\"}}\n\n"+
				"event: content_block_delta\n"+
				"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"signature_delta\",\"signature\":\"SIG-1\"}}\n\n"+
				"event: content_block_stop\n"+
				"data: {\"type\":\"content_block_stop\",\"index\":0}\n\n"+
				"event: content_block_start\n"+
				"data: {\"type\":\"content_block_start\",\"index\":1,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n"+
				"event: content_block_delta\n"+
				"data: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"text_delta\",\"text\":\"All good.\"}}\n\n"+
				"event: content_block_stop\n"+
				"data: {\"type\":\"content_block_stop\",\"index\":1}\n\n"+
				"event: message_delta\n"+
				"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\n")
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var thinking []string
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages: []domain.AIMessage{{Role: "user", Content: "check"}},
		OnThinking: func(s string) {
			thinking = append(thinking, s)
		},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if got, want := strings.Join(thinking, ""), "First, check the host."; got != want {
		t.Errorf("OnThinking joined to %q, want %q in arrival order", got, want)
	}
	if res.Text != "All good." {
		t.Errorf("Text = %q, want the answer kept separate from the thinking summary", res.Text)
	}
	if len(res.Thinking) != 1 {
		t.Fatalf("Thinking = %+v, want exactly one block", res.Thinking)
	}
	blk := res.Thinking[0]
	if blk.Type != "thinking" || blk.Text != "First, check the host." || blk.Signature != "SIG-1" {
		t.Errorf("Thinking[0] = %+v, want the joined summary and signature", blk)
	}
	var final struct {
		Type      string `json:"type"`
		Thinking  string `json:"thinking"`
		Signature string `json:"signature"`
	}
	if err := json.Unmarshal(blk.Raw, &final); err != nil {
		t.Fatalf("Raw %q does not decode as a content block: %v", blk.Raw, err)
	}
	if final.Type != "thinking" || final.Thinking != blk.Text || final.Signature != blk.Signature {
		t.Errorf("Raw decodes to %+v, want the same block the final Message would carry", final)
	}
}

// Anthropic validates replayed thinking blocks by signature, and a signature is an opaque signed
// blob: rebuilding the object from fields would let Go re-encode the signature differently than
// the provider signed it. So the wire block must come out byte-identical to Raw, ahead of the text
// and tool_use blocks, because that is the order the model produced them in.
func TestAnthropicReplaysThinkingBlocksVerbatim(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`)
	}, rec)
	defer srv.Close()

	// Key order deliberately differs from what encoding a Go struct would emit: a from-fields
	// rebuild that happens to match a same-ordered fixture byte-for-byte would pass the verbatim
	// check while still failing against the real provider, whose bytes are this exact spelling.
	rawThinking := `{"signature":"OLD-SIG","type":"thinking","thinking":"earlier deliberation"}`
	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds: testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages: []domain.AIMessage{
			{Role: "user", Content: "carry on"},
			{
				Role:           "assistant",
				Content:        "yes",
				ThinkingBlocks: []domain.AIThinkingBlock{{Type: "thinking", Text: "earlier deliberation", Signature: "OLD-SIG", Raw: json.RawMessage(rawThinking)}},
				ToolCalls:      []domain.AIToolCall{{ID: "toolu_5", Name: "ping", ArgsJSON: `{}`}},
			},
			{Role: "tool", Content: `{"ok":true}`, ToolCallID: "toolu_5"},
		},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	var rawWire struct {
		Messages []struct {
			Content []json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	decodeBody(t, rec, &rawWire)
	if len(rawWire.Messages) < 2 || len(rawWire.Messages[1].Content) != 3 {
		t.Fatalf("assistant message content = %+v, want thinking + text + tool_use in that order", rawWire.Messages)
	}
	if got := string(rawWire.Messages[1].Content[0]); got != rawThinking {
		t.Errorf("replayed thinking block = %s, want the Raw bytes unchanged; the signature is validated over exactly these bytes", got)
	}
}

func TestAnthropicRequestAsksAdaptiveSummarizedThinking(t *testing.T) {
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
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages: []domain.AIMessage{{Role: "user", Content: "think about it"}},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	var wire anthropicWire
	decodeBody(t, rec, &wire)
	if len(wire.Thinking) == 0 {
		t.Fatal("payload carries no thinking field; without it the model never produces a summary to show")
	}
	var th struct {
		Type    string `json:"type"`
		Display string `json:"display"`
	}
	if err := json.Unmarshal(wire.Thinking, &th); err != nil {
		t.Fatalf("thinking = %q is not the documented object: %v", wire.Thinking, err)
	}
	if th.Type != "adaptive" {
		t.Errorf("thinking.type = %q, want adaptive: the budget_tokens form is a 400 on current models", th.Type)
	}
	if th.Display != "summarized" {
		t.Errorf("thinking.display = %q, want summarized: the default omits the summary text entirely", th.Display)
	}
	if wire.MaxTokens != thinkingMaxTokens {
		t.Errorf("max_tokens = %d, want %d: thinking counts against the cap, so the old 8192 leaves the answer cut mid-sentence", wire.MaxTokens, thinkingMaxTokens)
	}
}

// A gateway behind a user's base URL may refuse thinking outright. With thinking disabled the
// request must look exactly like the pre-thinking adapter: no thinking field, the original cap.
func TestAnthropicSkipsThinkingFieldWhenDisabled(t *testing.T) {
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
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds:           testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages:        []domain.AIMessage{{Role: "user", Content: "plain please"}},
		DisableThinking: true,
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	var wire anthropicWire
	decodeBody(t, rec, &wire)
	if len(wire.Thinking) != 0 {
		t.Errorf("thinking = %q, want the field absent when disabled", wire.Thinking)
	}
	if wire.MaxTokens != fallbackMaxTokens {
		t.Errorf("max_tokens = %d, want the fallback %d when no thinking competes for the cap", wire.MaxTokens, fallbackMaxTokens)
	}
}

// Review Focus 2: the default OpenAI-style model behind an Anthropic-compatible base URL sends no
// thinking blocks at all. Nothing may appear - no block, no callback, no empty row downstream.
func TestAnthropicWithoutThinkingBlocksBehavesAsBefore(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w,
			"event: content_block_start\n"+
				"data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n"+
				"event: content_block_delta\n"+
				"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"plain answer\"}}\n\n"+
				"event: content_block_stop\n"+
				"data: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	called := false
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds:      testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages:   []domain.AIMessage{{Role: "user", Content: "hi"}},
		OnDelta:    func(string) {},
		OnThinking: func(string) { called = true },
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if res.Thinking != nil {
		t.Errorf("Thinking = %+v, want nil for a response with no thinking blocks", res.Thinking)
	}
	if called {
		t.Error("OnThinking fired, want no callback when the provider sends no thinking")
	}
	if res.Text != "plain answer" {
		t.Errorf("Text = %q, want the answer unchanged", res.Text)
	}
}

// The one stop_reason the adapter must read: an answer cut at the output cap (thinking counts
// toward it) otherwise looks exactly like a finished turn.
func TestAnthropicMarksTruncatedWhenStopReasonIsMaxTokens(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"type":"message","role":"assistant","content":[{"type":"text","text":"cut mid-"}],"stop_reason":"max_tokens"}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages: []domain.AIMessage{{Role: "user", Content: "long"}},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if !res.Truncated {
		t.Errorf("Truncated = false, want true when stop_reason is max_tokens")
	}
}

// A gateway that does not accept the thinking request shape answers 400 naming it. The adapter
// retries once at the pre-thinking shape; the service layer remembers the refusal so the
// round-trip is paid once per endpoint, not once per send.
func TestAnthropic400NamingThinkingRetriesWithoutIt(t *testing.T) {
	rec := &recorded{}
	calls := 0
	srv := providerThat(t, func(w http.ResponseWriter) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"thinking: not supported for this model"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"type":"message","role":"assistant","content":[{"type":"text","text":"plain win"}],"stop_reason":"end_turn"}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages: []domain.AIMessage{{Role: "user", Content: "go"}},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if calls != 2 {
		t.Errorf("got %d requests, want exactly one retry", calls)
	}
	if res.Text != "plain win" {
		t.Errorf("Text = %q, want the second response's answer", res.Text)
	}
	if res.Degraded != "thinking" {
		t.Errorf("Degraded = %q, want \"thinking\" so the service can remember it", res.Degraded)
	}
	var wire anthropicWire
	decodeBody(t, rec, &wire)
	if len(wire.Thinking) != 0 {
		t.Errorf("retry sent thinking = %s, want the field absent", wire.Thinking)
	}
	if wire.MaxTokens != fallbackMaxTokens {
		t.Errorf("retry max_tokens = %d, want the fallback %d: the raised cap existed only to make room for thinking", wire.MaxTokens, fallbackMaxTokens)
	}
}

func TestAnthropic400NamingMaxTokensRetriesAtTheFallback(t *testing.T) {
	rec := &recorded{}
	calls := 0
	srv := providerThat(t, func(w http.ResponseWriter) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"max_tokens: 16000 > this model's limit"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"type":"message","role":"assistant","content":[{"type":"text","text":"smaller win"}],"stop_reason":"end_turn"}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages: []domain.AIMessage{{Role: "user", Content: "go"}},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if calls != 2 {
		t.Errorf("got %d requests, want exactly one retry", calls)
	}
	if res.Degraded != "max_tokens" {
		t.Errorf("Degraded = %q, want \"max_tokens\"", res.Degraded)
	}
	var wire anthropicWire
	decodeBody(t, rec, &wire)
	if len(wire.Thinking) == 0 {
		t.Errorf("retry sent no thinking, want thinking kept: only the cap was rejected, got %s", wire.Thinking)
	}
	if wire.MaxTokens != fallbackMaxTokens {
		t.Errorf("retry max_tokens = %d, want the fallback %d", wire.MaxTokens, fallbackMaxTokens)
	}
}

// Review Focus 3: a 400 that names neither knob is a real failure, not a degradation cue. One
// request, no retry loop - and the body's text never reaches the error, because a gateway error
// can quote the request, which holds the key.
func TestDegraded400ThatNamesNothingStillFails(t *testing.T) {
	rec := &recorded{}
	calls := 0
	srv := providerThat(t, func(w http.ResponseWriter) {
		calls++
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"temperature is no longer supported"}}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds:    testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages: []domain.AIMessage{{Role: "user", Content: "go"}},
	})
	if err == nil {
		t.Fatal("Turn returned no error for a 400 that names no knob")
	}
	if calls != 1 {
		t.Errorf("got %d requests, want one: a refusal to name a knob must not start a retry loop", calls)
	}
	if !errors.Is(err, domain.ErrAIRequestRejected) {
		t.Errorf("Turn error %v does not wrap ErrAIRequestRejected", err)
	}
	if strings.Contains(err.Error(), "temperature") {
		t.Errorf("error %q quotes the provider error body", err)
	}
}
