package ai

import (
	"context"
	"io"
	"net/http"
	"testing"

	"xquakshell/internal/domain"
)

// A redacted_thinking block arrives whole at content_block_start and gets no
// deltas afterward: the only way to replay it verbatim is to keep the event's
// own bytes. Without this fixture, deleting the absorbEvent case (or passing nil
// as the raw payload) changes no test while silently breaking replay for the one
// block type that can never be rebuilt from fields.
func TestAnthropicStreamCapturesRedactedThinkingVerbatim(t *testing.T) {
	whole := `{"type":"redacted_thinking","data":"ENCRYPTED-BLOB-ABCD"}`
	rec := &recorded{}
	srv := providerThat(t, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w,
			"data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":"+whole+"}\n\n"+
				"data: {\"type\":\"content_block_stop\",\"index\":0}\n\n"+
				"data: {\"type\":\"content_block_start\",\"index\":1,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n"+
				"data: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"text_delta\",\"text\":\"done\"}}\n\n"+
				"data: {\"type\":\"content_block_stop\",\"index\":1}\n\n"+
				"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\n"+
				"data: {\"type\":\"message_stop\"}\n\n")
	}, rec)
	defer srv.Close()

	client, err := New(domain.AIDialectAnthropic)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	thought := 0
	res, err := client.Turn(context.Background(), domain.AITurnRequest{
		Creds:      testCreds(srv.URL, domain.AIDialectAnthropic),
		Messages:   []domain.AIMessage{{Role: "user", Content: "go"}},
		OnThinking: func(string) { thought++ },
	})
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if thought != 0 {
		t.Errorf("OnThinking fired %d times, want 0: a redacted block has no displayable text", thought)
	}
	if len(res.Thinking) != 1 {
		t.Fatalf("Thinking = %+v, want the one redacted block", res.Thinking)
	}
	block := res.Thinking[0]
	if block.Type != "redacted_thinking" {
		t.Errorf("Type = %q, want redacted_thinking", block.Type)
	}
	if block.Text != "" {
		t.Errorf("Text = %q, want empty; the payload is opaque and must not be rendered", block.Text)
	}
	if string(block.Raw) != whole {
		t.Errorf("Raw = %s, want the exact event bytes %s; replay is byte-identical or nothing", block.Raw, whole)
	}
}
