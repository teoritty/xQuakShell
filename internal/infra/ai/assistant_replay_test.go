package ai

import (
	"context"
	"io"
	"net/http"
	"testing"

	"xquakshell/internal/domain"
)

// A replayed conversation must carry the asking turn, not just its answers: every provider
// rejects a tool result whose assistant tool_calls are missing ("orphan" tool messages), so an
// adapter that flattens an assistant message to prose breaks the whole next request. OpenAI wants
// the calls as a message.tool_calls array whose arguments travel as the JSON *text* the model wrote.
func TestOpenAISerializesAssistantToolCallsAndTheirResultsAsAPair(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"all set"}}]}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectOpenAI)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds: testCreds(srv.URL, domain.AIDialectOpenAI),
		Messages: []domain.AIMessage{
			{Role: "user", Content: "list /tmp"},
			{Role: "assistant", ToolCalls: []domain.AIToolCall{{ID: "call_7", Name: "exec", ArgsJSON: `{"command":"ls"}`}}},
			{Role: "tool", Content: `{"exitCode":0}`, ToolCallID: "call_7", ToolName: "exec"},
		},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}

	var wire struct {
		Messages []struct {
			Role       string `json:"role"`
			Content    string `json:"content"`
			ToolCallID string `json:"tool_call_id"`
			ToolCalls  []struct {
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"messages"`
	}
	decodeBody(t, rec, &wire)
	if len(wire.Messages) != 3 {
		t.Fatalf("wire carries %d messages, want 3", len(wire.Messages))
	}
	assistant := wire.Messages[1]
	if len(assistant.ToolCalls) != 1 {
		t.Fatalf("assistant turn carries %d tool_calls, want 1; without them the next tool result is an orphan", len(assistant.ToolCalls))
	}
	call := assistant.ToolCalls[0]
	if call.ID != "call_7" || call.Function.Name != "exec" {
		t.Errorf("wire call = %+v, want id call_7 name exec", call)
	}
	if call.Type != "function" {
		t.Errorf("wire call type = %q, want function", call.Type)
	}
	if call.Function.Arguments != `{"command":"ls"}` {
		t.Errorf("wire arguments = %q, want the arguments as the JSON text the model wrote", call.Function.Arguments)
	}
	if wire.Messages[2].Role != "tool" || wire.Messages[2].ToolCallID != "call_7" {
		t.Errorf("tool result on the wire = %+v, want role tool with tool_call_id call_7", wire.Messages[2])
	}
}

// The Anthropic dialect has no tool role and no tool_calls array: the asking turn is an assistant
// message whose content carries tool_use blocks, and the result is a user-side tool_result block
// joined by tool_use_id. Both halves have to be produced from the same port message pair.
func TestAnthropicSerializesAssistantToolUseBlocksAndTheirResults(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"type":"message","role":"assistant","content":[{"type":"text","text":"all set"}],"stop_reason":"end_turn"}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds: testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages: []domain.AIMessage{
			{Role: "user", Content: "list /tmp"},
			{Role: "assistant", Content: "let me look", ToolCalls: []domain.AIToolCall{{ID: "toolu_7", Name: "exec", ArgsJSON: `{"command":"ls"}`}}},
			{Role: "tool", Content: `{"exitCode":0}`, ToolCallID: "toolu_7", ToolName: "exec"},
		},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}

	var wire struct {
		Messages []struct {
			Role    string `json:"role"`
			Content []struct {
				Type      string         `json:"type"`
				Text      string         `json:"text"`
				ID        string         `json:"id"`
				Name      string         `json:"name"`
				ToolUseID string         `json:"tool_use_id"`
				Content   string         `json:"content"`
				Input     map[string]any `json:"input"`
			} `json:"content"`
		} `json:"messages"`
	}
	decodeBody(t, rec, &wire)
	if len(wire.Messages) != 3 {
		t.Fatalf("wire carries %d messages, want 3", len(wire.Messages))
	}
	assistant := wire.Messages[1]
	if assistant.Role != "assistant" {
		t.Fatalf("asking turn has wire role %q, want assistant", assistant.Role)
	}
	if len(assistant.Content) != 2 {
		t.Fatalf("assistant turn carries %d blocks, want the text block and the tool_use block: %+v", len(assistant.Content), assistant.Content)
	}
	if assistant.Content[0].Type != "text" || assistant.Content[0].Text != "let me look" {
		t.Errorf("assistant block[0] = %+v, want the prose the model sent with its call", assistant.Content[0])
	}
	use := assistant.Content[1]
	if use.Type != "tool_use" || use.ID != "toolu_7" || use.Name != "exec" {
		t.Errorf("assistant block[1] = %+v, want tool_use toolu_7 exec", use)
	}
	if use.Input["command"] != "ls" {
		t.Errorf("tool_use input = %v, want the arguments decoded into the input object this dialect demands", use.Input)
	}
	result := wire.Messages[2]
	if len(result.Content) != 1 || result.Content[0].Type != "tool_result" || result.Content[0].ToolUseID != "toolu_7" {
		t.Errorf("result message = %+v, want one tool_result block naming toolu_7", result)
	}
}

// http.Client.Timeout runs over the whole response body too, and a streamed answer is a body that
// stays open for as long as the model keeps generating: a client-wide timeout quietly caps the
// longest legitimate chat turn at 30s. Only the connection setup phases may be timed here; the
// stream itself is bounded by the caller's per-turn context and by this package's byte limits.
func TestTransportBoundsConnectionSetupNotTheStreamedBody(t *testing.T) {
	tr := newTransport()
	if tr.httpClient.Timeout != 0 {
		t.Errorf("http.Client.Timeout = %v, want 0; it would cut a long streamed answer mid-body", tr.httpClient.Timeout)
	}
	rt, ok := tr.httpClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("round tripper is %T, want *http.Transport carrying the setup deadlines", tr.httpClient.Transport)
	}
	if rt.ResponseHeaderTimeout != requestTimeout {
		t.Errorf("ResponseHeaderTimeout = %v, want the %v setup bound", rt.ResponseHeaderTimeout, requestTimeout)
	}
	if rt.TLSHandshakeTimeout != requestTimeout {
		t.Errorf("TLSHandshakeTimeout = %v, want the %v setup bound", rt.TLSHandshakeTimeout, requestTimeout)
	}
}
