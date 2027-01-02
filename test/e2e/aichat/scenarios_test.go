//go:build e2e_ai

// The three scenarios Task 9 pins end to end: the whole AI chat pipeline — Wails
// IPC in, provider HTTP out, `ai:chat` events back — exercised against fake
// reasoning providers. The real app under `wails dev` is the thing under test;
// the fakes only replace the vendor.
//
// Why the assertions sit on the event stream and not on the transcript store:
// the store lives in the webview and is not readable over IPC, and the terminal
// events are exactly what clears the panel's busy flag. A turn that carries
// start, accumulated-text thinking and answerDraft events, the full answer,
// and done is what a person using the panel gets. Arrival ORDER is not
// asserted anywhere: `wails dev` fans events out from a goroutine per client
// per message, so frame order is not guaranteed over this channel - pinning
// it tested the fan-out, not the product.
package aichat

import (
	"strings"
	"testing"
)

// openaiFullText / antFullText are the answer texts the fakes stream, and the
// final `answer` event must carry them whole.
const (
	openaiFullText = "The reply has forty-two words."
	antFullText    = "Answer: forty-two words."
)

func TestOpenAIReasoningStream(t *testing.T) {
	configureAIChat(t, "openai", provider.baseURL(modeOpenAI))

	events := runTurn(t, "e2e-openai-1", "How many words is that?")
	assertTurnShape(t, events, openaiFullText)

	// ≥2 `thinking` events, each carrying the whole accumulated text and the
	// flush carrying it final - see liveEvents for why the assertion is
	// order-independent and what it kills.
	liveEvents(t, events, "thinking", strings.Join(openaiThinking, ""))
	liveEvents(t, events, "answerDraft", openaiFullText)

	requests := provider.requests(modeOpenAI)
	if len(requests) != 1 {
		t.Fatalf("openai provider saw %d requests, want exactly 1", len(requests))
	}
	req := requests[0]
	if req.Model != "e2e" {
		t.Errorf("request model = %q, want the configured e2e", req.Model)
	}
	if !req.Stream {
		t.Errorf("request stream = false, want true: the live callbacks require the SSE form")
	}
	if req.Messages < 2 {
		t.Errorf("request carried %d messages, want the system prompt plus the user turn", req.Messages)
	}
}

func TestAnthropicAdaptiveThinking(t *testing.T) {
	configureAIChat(t, "anthropic", provider.baseURL(modeAntThink))

	events := runTurn(t, "e2e-ant-1", "How many words is that?")
	assertTurnShape(t, events, antFullText)
	liveEvents(t, events, "thinking", strings.Join(antThinkingFragments, ""))
	liveEvents(t, events, "answerDraft", antFullText)

	requests := provider.requests(modeAntThink)
	if len(requests) < 1 {
		t.Fatal("anthropic provider saw no requests")
	}
	if !requests[0].HasThinking {
		t.Fatal("the provider never received a thinking knob: the adapter must request reasoning")
	}
	if requests[0].ThinkingType != "adaptive" {
		t.Errorf("thinking.type = %q, want adaptive", requests[0].ThinkingType)
	}

	// A second send on the same chat: nothing was rejected, so the degradation
	// memo must NOT suppress thinking — the second request carries the knob too,
	// and the turn still ends cleanly (replayed thinking blocks and all).
	events2 := runTurn(t, "e2e-ant-1", "Say it again.")
	assertTurnShape(t, events2, antFullText)
	requests = provider.requests(modeAntThink)
	if len(requests) != 2 {
		t.Fatalf("anthropic provider saw %d requests after the second send, want 2: no rejection round-trip", len(requests))
	}
	if !requests[1].HasThinking {
		t.Error("second send lost the thinking knob although nothing was ever rejected")
	}
}

func TestRejectThinkingDegradationMemo(t *testing.T) {
	configureAIChat(t, "anthropic", provider.baseURL(modeAntReject))

	// First send: the provider 400s the thinking shape, the adapter retries once
	// without it, the user sees a normal completed turn.
	events := runTurn(t, "e2e-rej-1", "How many words is that?")
	if kinds := kindsOf(events); !contains(kinds, "answer") || kinds[len(kinds)-1] != "done" {
		t.Fatalf("degraded send did not end cleanly: kinds = %v", kinds)
	}
	for _, e := range events {
		if e.Kind == "error" {
			t.Fatalf("degraded send surfaced an error event: %q", e.Detail)
		}
	}

	requests := provider.requests(modeAntReject)
	if len(requests) != 2 {
		t.Fatalf("first send made %d requests, want 2 (thinking shape, then the retry)", len(requests))
	}
	if !requests[0].HasThinking {
		t.Error("the first request should have carried thinking before the provider refused it")
	}
	if requests[1].HasThinking {
		t.Error("the retry must drop the rejected knob, but it still carried thinking")
	}

	// Second send: the memo applies to the whole chat settings, so the very
	// first request of this send already omits thinking — no repeated 400 pair.
	events2 := runTurn(t, "e2e-rej-1", "Say it again.")
	if !contains(kindsOf(events2), "done") {
		t.Fatalf("second send produced no done event: kinds = %v", kindsOf(events2))
	}
	requests = provider.requests(modeAntReject)
	if len(requests) != 3 {
		t.Fatalf("provider saw %d requests total, want 3: the memo must skip the 400 round-trip", len(requests))
	}
	if requests[2].HasThinking {
		t.Error("the memo did not reach the second send: request still carried thinking")
	}
}

// dumpWindow prints the whole turn on a stream failure: a chain break is
// usually a second emitter or a stray event, and only the full sequence shows it.
func dumpWindow(t *testing.T, events []aiEvent) {
	t.Helper()
	t.Errorf("full event window for this turn:")
	for j, e := range events {
		t.Errorf("  [%d] chat=%s kind=%s detail=%q", j, e.ChatID, e.Kind, e.Detail)
	}
}

// liveEvents pins the live-row invariant the renderer converges on, WITHOUT
// assuming arrival order: `wails dev` broadcasts each event from a goroutine
// spawned per client per message (v2.17.2 devserver.go broadcast), so two
// frames can reach this client in either order - asserting the sequence tested
// the fan-out, not the product, and flaked on it. The order-independent form
// of replace semantics: every event's detail is the whole text accumulated so
// far (a non-empty prefix of the final text, never a mid-stream fragment), at
// least two events went out, and the flush after the turn carried the full
// text. A renderer that replaces its live row per event converges on the full
// text no matter which events it saw in which order.
func liveEvents(t *testing.T, events []aiEvent, kind, fullText string) []string {
	t.Helper()
	var details []string
	for _, e := range events {
		if e.Kind == kind {
			details = append(details, e.Detail)
		}
	}
	if len(details) < 2 {
		dumpWindow(t, events)
		t.Fatalf("saw %d %q events, want at least 2 (first emit + flush at least)", len(details), kind)
	}
	sawFull := false
	for i, d := range details {
		if d == "" || !strings.HasPrefix(fullText, d) {
			dumpWindow(t, events)
			t.Fatalf("%q event %d detail = %q, want the whole text accumulated so far: every live event must be a non-empty prefix of %q, not a fragment", kind, i, d, fullText)
		}
		if d == fullText {
			sawFull = true
		}
	}
	if !sawFull {
		dumpWindow(t, events)
		t.Fatalf("no %q event carried the full text %q: the post-turn flush is what guarantees the last chunk lands", kind, fullText)
	}
	return details
}

// assertTurnShape pins the frame every turn must contain: exactly one start,
// exactly one done (it is what clears the panel), exactly one final answer
// carrying the full text, and no error event. No position is asserted - frame
// order over the dev broadcast is not guaranteed (see liveEvents), and
// ordering is not part of the product contract.
func assertTurnShape(t *testing.T, events []aiEvent, fullText string) {
	t.Helper()
	if len(events) == 0 {
		t.Fatal("the send produced no events at all")
	}
	starts, dones, answers := 0, 0, 0
	for _, e := range events {
		switch e.Kind {
		case "start":
			starts++
		case "done":
			dones++
		case "error":
			dumpWindow(t, events)
			t.Fatalf("turn carried an error event: %q", e.Detail)
		case "answer":
			answers++
			if e.Detail != fullText {
				t.Errorf("answer detail = %q, want the provider text %q", e.Detail, fullText)
			}
		}
	}
	if starts != 1 {
		t.Errorf("saw %d start events, want exactly 1", starts)
	}
	if dones != 1 {
		t.Errorf("saw %d done events, want exactly 1 (it is what clears the panel)", dones)
	}
	if answers != 1 {
		t.Errorf("saw %d answer events, want exactly 1", answers)
	}
}

func kindsOf(events []aiEvent) []string {
	kinds := make([]string, 0, len(events))
	for _, e := range events {
		kinds = append(kinds, e.Kind)
	}
	return kinds
}

func contains(haystack []string, needle string) bool {
	for _, s := range haystack {
		if s == needle {
			return true
		}
	}
	return false
}
