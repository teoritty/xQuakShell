package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"xquakshell/internal/domain"
)

const (
	// messagesPath carries the version, unlike the OpenAI dialect, because the Anthropic base URL is
	// the bare host.
	messagesPath = "/v1/messages"

	// anthropicVersion is the Messages API revision this adapter speaks. It is a wire constant, not a
	// setting: the request is meaningless without it and no user has a reason to change it.
	anthropicVersion = "2023-06-01"

	// fallbackMaxTokens bounds the reply when no thinking competes for it. Messages requires
	// max_tokens, so the adapter has to supply one; it is a request limit rather than a budget
	// anyone chose, and the port has no field for it.
	fallbackMaxTokens = 8192

	// thinkingMaxTokens replaces the fallback whenever the request asks for thinking: thinking
	// tokens count against max_tokens, and an 8192 cap shared with a summary can leave the actual
	// answer cut mid-sentence before the model has said anything.
	thinkingMaxTokens = 16000

	// stopMaxTokens is the Messages spelling of "ran out of output room". The OpenAI family
	// spells the same stop condition length, so the constant lives with this dialect.
	stopMaxTokens = "max_tokens"
)

// anthropicClient implements the Anthropic Messages dialect.
type anthropicClient struct {
	tr *transport
}

func newAnthropicClient() *anthropicClient {
	return &anthropicClient{tr: newTransport()}
}

// apiKeyAuth is this dialect's authentication: a bare key header plus the revision the request is
// written against. The Authorization header is deliberately absent — a gateway that sees both would
// have two credentials to reconcile.
func apiKeyAuth(apiKey string) http.Header {
	header := http.Header{}
	header.Set("x-api-key", apiKey)
	header.Set("anthropic-version", anthropicVersion)
	return header
}

// antBlock is one content block. The wire gives each block type its own payload field — text, input,
// content — and one struct with three optional fields is how that reads back without an interface, a
// custom marshaler and a switch, for a payload this small.
type antBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	Thinking  string          `json:"thinking,omitempty"`
	Signature string          `json:"signature,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	// Raw, when set, is the whole block as it came off the wire, and MarshalJSON sends exactly
	// those bytes for it. Thinking blocks must replay byte-identical - the signature is an opaque
	// blob validated over the encoded bytes - and Go re-encoding the parsed fields could break
	// that validation, the same reason the OpenAI adapter replays tool arguments as text.
	Raw json.RawMessage `json:"-"`
}

// MarshalJSON lets a Raw block pass through unchanged while every other block keeps the
// struct encoding. The alias type stops MarshalJSON from recursing into itself.
func (b antBlock) MarshalJSON() ([]byte, error) {
	if len(b.Raw) > 0 {
		return b.Raw, nil
	}
	type antBlockWire antBlock
	return json.Marshal(antBlockWire(b))
}

// antThinking is the thinking request object. adaptive lets the model decide whether and how much
// to think (the budget_tokens form is a 400 on current models); summarized asks for the readable
// summary, because the default omits the thinking text entirely and a live thinking row would
// stream empty strings.
type antThinking struct {
	Type    string `json:"type"`
	Display string `json:"display"`
}

type antMessage struct {
	Role    string     `json:"role"`
	Content []antBlock `json:"content"`
}

type antTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type antRequest struct {
	Model     string       `json:"model"`
	System    string       `json:"system,omitempty"`
	MaxTokens int          `json:"max_tokens"`
	Thinking  *antThinking `json:"thinking,omitempty"`
	Messages  []antMessage `json:"messages"`
	Tools     []antTool    `json:"tools,omitempty"`
	Stream    bool         `json:"stream,omitempty"`
}

// splitMessages pulls the system prompt out of the conversation. Anthropic has no system role inside
// messages and rejects a request that carries one, so this is the dialect's one structural
// difference from the port rather than a convenience.
//
// A tool result is a user-side block: the model asked for a call, and the harness answering it is
// on the user's side of the exchange. The asking turn stays on the assistant's side as tool_use
// blocks — a tool_result with no preceding tool_use in the assistant message before it is an orphan
// this endpoint refuses, so the calls have to be replayed with their prose, in the order the model
// produced them.
func splitMessages(msgs []domain.AIMessage, replayThinking bool) (string, []antMessage, error) {
	var system strings.Builder
	out := make([]antMessage, 0, len(msgs))
	for _, m := range msgs {
		switch m.Role {
		case "system":
			if system.Len() > 0 {
				system.WriteString("\n")
			}
			system.WriteString(m.Content)
		case "tool":
			out = append(out, antMessage{Role: "user", Content: []antBlock{
				{Type: "tool_result", ToolUseID: m.ToolCallID, Content: m.Content},
			}})
		case "assistant":
			blocks, err := assistantBlocks(m, replayThinking)
			if err != nil {
				return "", nil, err
			}
			out = append(out, antMessage{Role: m.Role, Content: blocks})
		default:
			out = append(out, antMessage{Role: m.Role, Content: []antBlock{{Type: "text", Text: m.Content}}})
		}
	}
	return system.String(), out, nil
}

// assistantBlocks renders one asking turn as the assistant-side content this dialect expects: the
// prose followed by a tool_use block per call. A call with no arguments still produces a block -
// this wire wants an empty input object rather than an absent one, and dropping the block would
// orphan the tool_result that follows it.
func assistantBlocks(m domain.AIMessage, replayThinking bool) ([]antBlock, error) {
	blocks := make([]antBlock, 0, len(m.ThinkingBlocks)+len(m.ToolCalls)+1)
	// A thinking block belongs to the conversation that produced it AND to a
	// request that asks for thinking: the endpoint validates the signature over
	// exactly the bytes its provider sent. So blocks replay first, and only
	// under both conditions. A block with no Raw bytes was not produced by this
	// dialect at all (this adapter's blocks always carry Raw - a mid-chat
	// dialect switch is the only way one arrives bare), and a request without
	// the knob is the shape of an endpoint that refused thinking: neither gets
	// blocks. Dropping them is the pre-thinking request shape this adapter
	// shipped before thinking existed - failing the whole conversation instead
	// would turn a settings change into a permanently broken chat.
	if replayThinking {
		for _, tb := range m.ThinkingBlocks {
			if len(tb.Raw) == 0 {
				continue
			}
			blocks = append(blocks, antBlock{Raw: tb.Raw})
		}
	}
	if len(m.ToolCalls) == 0 {
		return append(blocks, antBlock{Type: "text", Text: m.Content}), nil
	}
	if m.Content != "" {
		blocks = append(blocks, antBlock{Type: "text", Text: m.Content})
	}
	for _, call := range m.ToolCalls {
		// Unlike the OpenAI dialect, this wire embeds the arguments as a JSON object rather
		// than passing them through as text, so a malformed payload here would corrupt the
		// whole request body; it fails as the named bug it is instead.
		input := argsOrEmpty(call.ArgsJSON)
		if !json.Valid([]byte(input)) {
			return nil, fmt.Errorf("assistant tool call %s has malformed arguments", call.Name)
		}
		blocks = append(blocks, antBlock{Type: "tool_use", ID: call.ID, Name: call.Name, Input: json.RawMessage(input)})
	}
	return blocks, nil
}

// antTools mirrors the OpenAI dialect's schema guard: a malformed schema is named here instead of
// failing inside json.Marshal with a message that points at no tool.
func antTools(tools []domain.AIToolDef) ([]antTool, error) {
	if len(tools) == 0 {
		return nil, nil
	}
	out := make([]antTool, 0, len(tools))
	for _, t := range tools {
		schema := strings.TrimSpace(t.SchemaJSON)
		if schema == "" {
			// input_schema is required by this dialect, so a tool with no schema cannot be
			// advertised at all; an object with no properties is the honest translation.
			schema = `{"type":"object","properties":{}}`
		} else if !json.Valid([]byte(schema)) {
			return nil, fmt.Errorf("tool %s has a malformed JSON schema", t.Name)
		}
		out = append(out, antTool{Name: t.Name, Description: t.Description, InputSchema: json.RawMessage(schema)})
	}
	return out, nil
}

// antEvent is one streamed event. Every event type the API sends is described by these fields; the
// ones a given event does not use stay zero, which is cheaper than a decoder per event type.
type antEvent struct {
	Type         string   `json:"type"`
	Index        int      `json:"index"`
	ContentBlock antBlock `json:"content_block"`
	// ContentBlockRaw keeps the block exactly as the event carried it, which is the only way a
	// whole-block redacted_thinking (it arrives with no deltas at all) can later replay verbatim.
	// It is filled by UnmarshalJSON rather than a second content_block tag, which vet rejects as
	// a repeated tag.
	ContentBlockRaw json.RawMessage `json:"-"`
	Delta           antDelta        `json:"delta"`
	Error           *antError       `json:"error"`
}

// UnmarshalJSON decodes the event twice on purpose: once into the typed fields and once to keep
// the content_block payload's exact bytes. The alias type keeps the decode from recursing.
func (e *antEvent) UnmarshalJSON(data []byte) error {
	type antEventWire antEvent
	var wire antEventWire
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	var block struct {
		ContentBlock json.RawMessage `json:"content_block"`
	}
	if err := json.Unmarshal(data, &block); err != nil {
		return err
	}
	wire.ContentBlockRaw = block.ContentBlock
	*e = antEvent(wire)
	return nil
}

type antDelta struct {
	Type        string `json:"type"`
	Text        string `json:"text"`
	Thinking    string `json:"thinking"`
	Signature   string `json:"signature"`
	PartialJSON string `json:"partial_json"`
}

type antError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// Turn runs one model turn, degrading once inside the call when the provider's 400 names a knob
// this request sent. The service layer memoizes the outcome (AITurnResult.Degraded), so the
// refusal round-trip is paid once per endpoint rather than once per send.
func (c *anthropicClient) Turn(ctx context.Context, req domain.AITurnRequest) (domain.AITurnResult, error) {
	res, names, err := c.turnOnce(ctx, req, "")
	if err == nil || names == "" {
		return res, err
	}
	res2, _, err2 := c.turnOnce(ctx, req, names)
	if err2 != nil {
		return domain.AITurnResult{}, err2
	}
	res2.Degraded = names
	return res2, nil
}

// degraded records which knob a previous 400 in this same Turn named: "thinking" asks for the
// pre-thinking shape, "max_tokens" keeps thinking but drops the raised cap. An empty value asks
// for the best shape the port describes.
func (c *anthropicClient) turnOnce(ctx context.Context, req domain.AITurnRequest, degraded string) (domain.AITurnResult, string, error) {
	tools, err := antTools(req.Tools)
	if err != nil {
		return domain.AITurnResult{}, "", err
	}
	// The knob decision gates the replayed blocks too: an endpoint that refused
	// thinking is the least likely to accept the blocks it never returned.
	wantThinking := !req.DisableThinking && degraded != "thinking"
	system, messages, err := splitMessages(req.Messages, wantThinking)
	if err != nil {
		return domain.AITurnResult{}, "", err
	}
	payload := antRequest{
		Model:     req.Creds.Model,
		System:    system,
		MaxTokens: fallbackMaxTokens,
		Messages:  messages,
		Tools:     tools,
		// Either live callback asks for the event stream: a caller that only wants thinking still
		// needs it as it arrives, and a non-streamed answer would deliver the summary in one
		// burst at the end.
		Stream: req.OnDelta != nil || req.OnThinking != nil,
	}
	if wantThinking {
		payload.Thinking = &antThinking{Type: "adaptive", Display: "summarized"}
		if degraded != "max_tokens" && !req.DisableRaisedCap {
			payload.MaxTokens = thinkingMaxTokens
		}
	}
	httpReq, err := c.tr.newRequest(ctx, joinEndpoint(req.Creds.BaseURL, messagesPath), payload, apiKeyAuth(req.Creds.APIKey))
	if err != nil {
		return domain.AITurnResult{}, "", err
	}
	resp, names, err := c.tr.sendClassified(httpReq, wantThinking, payload.MaxTokens == thinkingMaxTokens)
	if err != nil {
		var status ErrStatus
		if errors.As(err, &status) && int(status) == http.StatusBadRequest {
			return domain.AITurnResult{}, names, fmt.Errorf("%w: %w", domain.ErrAIRequestRejected, err)
		}
		return domain.AITurnResult{}, names, err
	}
	defer resp.Body.Close()

	if req.OnDelta == nil && req.OnThinking == nil {
		raw, err := readCapped(resp.Body, maxResponseBytes)
		if err != nil {
			return domain.AITurnResult{}, "", err
		}
		res, err := parseMessage(raw)
		return res, "", err
	}
	res, err := c.stream(ctx, resp.Body, req.OnDelta, req.OnThinking)
	return res, "", err
}

func (c *anthropicClient) stream(ctx context.Context, body io.Reader, onDelta, onThinking func(string)) (domain.AITurnResult, error) {
	state := newStreamState()
	thinking := newThinkingBlocks()
	if err := scanSSE(ctx, body, func(payload []byte) error {
		var event antEvent
		if err := json.Unmarshal(payload, &event); err != nil {
			return fmt.Errorf("decode AI stream event: %w", err)
		}
		if err := absorbEvent(state, thinking, event, onDelta, onThinking); err != nil {
			return err
		}
		// Not state.checkSize: that counts the streamState thinking builder this dialect never
		// fills, while its thinking accumulates in thinkingBlocks. Same budget, different home.
		if state.text.Len()+state.calls.argsLen()+thinking.size() > maxResponseBytes {
			return fmt.Errorf("%w: streamed reply larger than %d bytes", ErrResponseTooLarge, maxResponseBytes)
		}
		return nil
	}); err != nil {
		return domain.AITurnResult{}, err
	}
	res := state.result()
	blocks, err := thinking.blocks()
	if err != nil {
		return domain.AITurnResult{}, err
	}
	res.Thinking = blocks
	return res, nil
}

// absorbEvent folds one streamed event into the answer being assembled. content_block_start is where
// a tool call's identity appears and input_json_delta is where its arguments drip in, which is why
// the two have to be joined by index rather than read as they arrive.
func absorbEvent(state *streamState, thinking *thinkingBlocks, event antEvent, onDelta, onThinking func(string)) error {
	switch event.Type {
	case "content_block_start":
		switch event.ContentBlock.Type {
		case "tool_use":
			state.calls.note(event.Index, event.ContentBlock.ID, event.ContentBlock.Name)
		case "thinking":
			// A normal thinking block starts empty and fills through the deltas below.
			thinking.start(event.Index, "thinking", nil)
		case "redacted_thinking":
			// A redacted_thinking block arrives whole at start and gets no deltas afterward, so
			// the event bytes are the whole block.
			thinking.start(event.Index, "redacted_thinking", event.ContentBlockRaw)
		}
	case "content_block_delta":
		absorbDelta(state, thinking, event, onDelta, onThinking)
	case "error":
		// Only the provider's own error class is reported, never the message: an error body from a
		// gateway in front of the provider can quote the request, and the request holds the key.
		if event.Error != nil && event.Error.Type != "" {
			return fmt.Errorf("%w: provider reported %s", ErrProviderStatus, event.Error.Type)
		}
		return fmt.Errorf("%w: provider reported an unclassified error", ErrProviderStatus)
	}
	return nil
}

// antMessageIn keeps each content block's raw bytes as well as its fields: a thinking block has to
// be captured exactly as it arrived so the next request can replay it without re-encoding an
// opaque signature.
type antMessageIn struct {
	Content    []json.RawMessage `json:"content"`
	StopReason string            `json:"stop_reason"`
}

// parseMessage reads a whole non-streamed answer. stop_reason is consulted for exactly one value:
// max_tokens, the only way an answer cut at the output cap (thinking counts toward it) is told
// apart from a finished turn. Every other value says nothing the blocks do not already say - a
// tool_use block in content is the call, whatever stop_reason claims.
func parseMessage(raw []byte) (domain.AITurnResult, error) {
	var parsed antMessageIn
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.AITurnResult{}, fmt.Errorf("decode AI response: %w", err)
	}
	res := domain.AITurnResult{Truncated: parsed.StopReason == stopMaxTokens}
	for _, block := range parsed.Content {
		var decoded antBlock
		if err := json.Unmarshal(block, &decoded); err != nil {
			return domain.AITurnResult{}, fmt.Errorf("decode AI response: %w", err)
		}
		switch decoded.Type {
		case "text":
			res.Text += decoded.Text
		case "tool_use":
			res.Calls = append(res.Calls, domain.AIToolCall{
				ID:       decoded.ID,
				Name:     decoded.Name,
				ArgsJSON: argsOrEmpty(string(decoded.Input)),
			})
		case "thinking", "redacted_thinking":
			res.Thinking = append(res.Thinking, domain.AIThinkingBlock{
				Type:      decoded.Type,
				Text:      decoded.Thinking,
				Signature: decoded.Signature,
				Raw:       block,
			})
		}
	}
	return res, nil
}
