//go:build e2e_ai

// The fake reasoning providers. Three endpoints on one httptest server, one per
// mode; the app's configured baseUrl is the endpoint's path prefix, so
// joinEndpoint lands the dialect path (/chat/completions, /v1/messages) on the
// right handler. Every request body is recorded so the scenarios can assert
// what the adapter actually put on the wire — the only way to see the thinking
// knob and the degradation retry from outside.
package aichat

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
)

const (
	modeOpenAI     = "openai"
	modeAntThink   = "anthropic-think"
	modeAntReject  = "anthropic-reject"
	fakeSignature  = "ZmFrZS1zaWduYXR1cmU="
	fakeRefusalMsg = "this deployment does not support thinking"
)

type providerRequest struct {
	Mode         string
	Model        string
	Stream       bool
	HasThinking  bool
	ThinkingType string
	Messages     int
}

type fakeProvider struct {
	srv *httptest.Server

	mu   sync.Mutex
	reqs map[string][]providerRequest
}

func newFakeProvider() *fakeProvider {
	p := &fakeProvider{reqs: map[string][]providerRequest{}}
	p.srv = httptest.NewServer(http.HandlerFunc(p.handle))
	return p
}

func (p *fakeProvider) Close() { p.srv.Close() }

func (p *fakeProvider) baseURL(mode string) string { return p.srv.URL + "/" + mode }

func (p *fakeProvider) requests(mode string) []providerRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]providerRequest, len(p.reqs[mode]))
	copy(out, p.reqs[mode])
	return out
}

func (p *fakeProvider) record(r providerRequest) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reqs[r.Mode] = append(p.reqs[r.Mode], r)
}

// handle routes on the mode segment the baseUrl contributed.
func (p *fakeProvider) handle(w http.ResponseWriter, r *http.Request) {
	mode, rest, found := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	switch mode {
	case modeOpenAI:
		if found && rest == "chat/completions" {
			p.openAI(w, r)
			return
		}
	case modeAntThink, modeAntReject:
		if found && rest == "v1/messages" {
			p.anthropic(w, r, mode)
			return
		}
	}
	http.Error(w, "unknown endpoint", http.StatusNotFound)
}

// openAI fragments mirror what a reasoning-capable gateway sends: reasoning
// content first, then answer content, then the stop chunk and [DONE].
var (
	openaiThinking = []string{"Let me count the ", "words in that ", "sentence."}
	openaiContent  = []string{"The reply ", "has forty-two ", "words."}
)

func (p *fakeProvider) openAI(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Model    string            `json:"model"`
		Stream   bool              `json:"stream"`
		Messages []json.RawMessage `json:"messages"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	p.record(providerRequest{Mode: modeOpenAI, Model: body.Model, Stream: body.Stream, Messages: len(body.Messages)})

	w.Header().Set("Content-Type", "text/event-stream")
	flusher := w.(http.Flusher)
	sseChunk := func(payload string) {
		fmt.Fprintf(w, "data: %s\n\n", payload)
		flusher.Flush()
	}
	for _, frag := range openaiThinking {
		sseChunk(fmt.Sprintf(`{"choices":[{"index":0,"delta":{"reasoning_content":%q}}]}`, frag))
	}
	for _, frag := range openaiContent {
		sseChunk(fmt.Sprintf(`{"choices":[{"index":0,"delta":{"content":%q}}]}`, frag))
	}
	sseChunk(`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`)
	sseChunk("[DONE]")
}

var (
	antThinkingFragments = []string{"The user asks ", "a simple question. ", "I answer briefly."}
	antTextFragments     = []string{"Answer: ", "forty-two ", "words."}
)

// anthropic streams the Messages event set in the order the real API sends it.
// In reject mode the first request that carries the thinking knob gets the 400
// whose message names it — the shape the adapter's degradation was written for;
// every other request streams an answer with no thinking block, because a
// provider that refuses the knob does not return reasoning for it either.
func (p *fakeProvider) anthropic(w http.ResponseWriter, r *http.Request, mode string) {
	var body struct {
		Model    string            `json:"model"`
		Stream   bool              `json:"stream"`
		Messages []json.RawMessage `json:"messages"`
		Thinking *struct {
			Type string `json:"type"`
		} `json:"thinking"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	rec := providerRequest{Mode: mode, Model: body.Model, Stream: body.Stream, Messages: len(body.Messages)}
	if body.Thinking != nil {
		rec.HasThinking = true
		rec.ThinkingType = body.Thinking.Type
	}
	p.record(rec)

	if mode == modeAntReject && rec.HasThinking && len(p.requests(mode)) == 1 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, `{"type":"error","error":{"type":"invalid_request_error","message":%q}}`, fakeRefusalMsg)
		return
	}

	withThinking := mode == modeAntThink && rec.HasThinking
	w.Header().Set("Content-Type", "text/event-stream")
	flusher := w.(http.Flusher)
	sse := func(payload string) {
		fmt.Fprintf(w, "data: %s\n\n", payload)
		flusher.Flush()
	}
	textIndex := 0
	if withThinking {
		sse(`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`)
		for _, frag := range antThinkingFragments {
			sse(fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":%q}}`, frag))
		}
		sse(fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":%q}}`, fakeSignature))
		sse(`{"type":"content_block_stop","index":0}`)
		textIndex = 1
	}
	sse(fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"text","text":""}}`, textIndex))
	for _, frag := range antTextFragments {
		sse(fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"text_delta","text":%q}}`, textIndex, frag))
	}
	sse(fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, textIndex))
	sse(`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`)
	sse(`{"type":"message_stop"}`)
}
