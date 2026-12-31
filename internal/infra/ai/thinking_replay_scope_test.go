package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"xquakshell/internal/domain"
)

// A thinking block is only replayable inside the conversation the provider produced
// it in, with the thinking knob switched on. Two shapes break that contract and must
// degrade to today's pre-thinking request rather than poisoning the chat:
// a block carried over from another dialect (it has no Raw bytes at all), and any
// block at all when the request no longer asks for thinking.

func TestAnthropicDropsForeignThinkingBlocks(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	// The shape an OpenAI-compatible reasoning model leaves behind: text and a
	// signature-free block with no Raw. Switching dialects mid-chat must not make
	// every later send in the conversation fail.
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds: testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages: []domain.AIMessage{
			{Role: "user", Content: "carry on"},
			{
				Role:           "assistant",
				Content:        "earlier answer",
				ThinkingBlocks: []domain.AIThinkingBlock{{Type: "thinking", Text: "foreign reasoning"}},
				ToolCalls:      []domain.AIToolCall{{ID: "toolu_5", Name: "ping", ArgsJSON: `{}`}},
			},
			{Role: "tool", Content: `{"ok":true}`, ToolCallID: "toolu_5"},
		},
	})
	if err != nil {
		t.Fatalf("Turn: %v; a foreign thinking block must not break the conversation", err)
	}
	var wire struct {
		Messages []struct {
			Content []struct {
				Type string `json:"type"`
			} `json:"content"`
		} `json:"messages"`
	}
	decodeBody(t, rec, &wire)
	for _, block := range wire.Messages[1].Content {
		if block.Type == "thinking" {
			t.Fatal("a thinking block with no Raw bytes reached the wire; this endpoint cannot validate it")
		}
	}
	if len(wire.Messages[1].Content) != 2 {
		t.Fatalf("assistant content = %+v, want the text block and the tool_use block", wire.Messages[1].Content)
	}
}

func TestAnthropicDoesNotReplayThinkingWhenKnobOff(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rawThinking := `{"signature":"OLD-SIG","type":"thinking","thinking":"earlier deliberation"}`
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds:           testCreds(srv.URL, domain.AIDialectAnthropic),
		DisableThinking: true,
		Messages: []domain.AIMessage{
			{Role: "user", Content: "carry on"},
			{
				Role:           "assistant",
				Content:        "yes",
				ThinkingBlocks: []domain.AIThinkingBlock{{Type: "thinking", Text: "earlier deliberation", Signature: "OLD-SIG", Raw: json.RawMessage(rawThinking)}},
			},
			{Role: "user", Content: "and now"},
		},
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	var wire struct {
		Messages []struct {
			Content []struct {
				Type string `json:"type"`
			} `json:"content"`
		} `json:"messages"`
	}
	decodeBody(t, rec, &wire)
	for _, msg := range wire.Messages {
		for _, block := range msg.Content {
			if block.Type == "thinking" {
				t.Fatal("the degraded request replays thinking blocks it no longer asks for: the endpoint that refused the knob is the one most likely to refuse the blocks")
			}
		}
	}
}

// A gateway that accepts thinking but refuses the raised cap: once that is memoized
// the adapter must keep thinking and stop paying for the raised cap, instead of
// re-taken the 400 on every model call.
func TestAnthropicDropsRaisedCapWhenMemoized(t *testing.T) {
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`)
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.Turn(context.Background(), domain.AITurnRequest{
		Creds:            testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages:         []domain.AIMessage{{Role: "user", Content: "think, but keep it short"}},
		DisableRaisedCap: true,
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	var wire anthropicWire
	decodeBody(t, rec, &wire)
	if len(wire.Thinking) == 0 {
		t.Error("thinking must stay on: only the raised cap was refused")
	}
	if wire.MaxTokens != fallbackMaxTokens {
		t.Errorf("max_tokens = %d, want the fallback %d the gateway accepts", wire.MaxTokens, fallbackMaxTokens)
	}
}
