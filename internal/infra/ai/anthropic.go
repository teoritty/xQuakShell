package ai

import (
	"context"
	"encoding/json"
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

	// defaultMaxTokens bounds the reply. Messages requires max_tokens, so the adapter has to supply
	// one; it is a request limit rather than a budget anyone chose, and the port has no field for it.
	defaultMaxTokens = 8192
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
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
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
func splitMessages(msgs []domain.AIMessage) (string, []antMessage, error) {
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
			blocks, err := assistantBlocks(m)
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
func assistantBlocks(m domain.AIMessage) ([]antBlock, error) {
	if len(m.ToolCalls) == 0 {
		return []antBlock{{Type: "text", Text: m.Content}}, nil
	}
	blocks := make([]antBlock, 0, len(m.ToolCalls)+1)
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

// antResponse lists only what this adapter reads; a message carries far more (id, usage, model) that
// a turn has no use for.
type antResponse struct {
	Content []antBlock `json:"content"`
}

// antEvent is one streamed event. Every event type the API sends is described by these fields; the
// ones a given event does not use stay zero, which is cheaper than a decoder per event type.
type antEvent struct {
	Type         string    `json:"type"`
	Index        int       `json:"index"`
	ContentBlock antBlock  `json:"content_block"`
	Delta        antDelta  `json:"delta"`
	Error        *antError `json:"error"`
}

type antDelta struct {
	Type        string `json:"type"`
	Text        string `json:"text"`
	PartialJSON string `json:"partial_json"`
}

type antError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

func (c *anthropicClient) Turn(ctx context.Context, req domain.AITurnRequest) (domain.AITurnResult, error) {
	tools, err := antTools(req.Tools)
	if err != nil {
		return domain.AITurnResult{}, err
	}
	system, messages, err := splitMessages(req.Messages)
	if err != nil {
		return domain.AITurnResult{}, err
	}
	payload := antRequest{
		Model:     req.Creds.Model,
		System:    system,
		MaxTokens: defaultMaxTokens,
		Messages:  messages,
		Tools:     tools,
		Stream:    req.OnDelta != nil,
	}
	httpReq, err := c.tr.newRequest(ctx, joinEndpoint(req.Creds.BaseURL, messagesPath), payload, apiKeyAuth(req.Creds.APIKey))
	if err != nil {
		return domain.AITurnResult{}, err
	}
	resp, err := c.tr.send(httpReq)
	if err != nil {
		return domain.AITurnResult{}, err
	}
	defer resp.Body.Close()

	if req.OnDelta == nil {
		raw, err := readCapped(resp.Body, maxResponseBytes)
		if err != nil {
			return domain.AITurnResult{}, err
		}
		return parseMessage(raw)
	}
	return c.stream(ctx, resp.Body, req.OnDelta)
}

func (c *anthropicClient) stream(ctx context.Context, body io.Reader, onDelta func(string)) (domain.AITurnResult, error) {
	state := newStreamState()
	if err := scanSSE(ctx, body, func(payload []byte) error {
		var event antEvent
		if err := json.Unmarshal(payload, &event); err != nil {
			return fmt.Errorf("decode AI stream event: %w", err)
		}
		if err := absorbEvent(state, event, onDelta); err != nil {
			return err
		}
		return state.checkSize()
	}); err != nil {
		return domain.AITurnResult{}, err
	}
	return state.result(), nil
}

// absorbEvent folds one streamed event into the answer being assembled. content_block_start is where
// a tool call's identity appears and input_json_delta is where its arguments drip in, which is why
// the two have to be joined by index rather than read as they arrive.
func absorbEvent(state *streamState, event antEvent, onDelta func(string)) error {
	switch event.Type {
	case "content_block_start":
		if event.ContentBlock.Type == "tool_use" {
			state.calls.note(event.Index, event.ContentBlock.ID, event.ContentBlock.Name)
		}
	case "content_block_delta":
		switch event.Delta.Type {
		case "text_delta":
			if event.Delta.Text != "" {
				state.text.WriteString(event.Delta.Text)
				onDelta(event.Delta.Text)
			}
		case "input_json_delta":
			state.calls.appendArgs(event.Index, event.Delta.PartialJSON)
		}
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

// parseMessage reads a whole non-streamed answer. stop_reason is not consulted either: a tool_use
// block in content is the call, and stop_reason only says the model stopped to wait for it, so
// reading the blocks is what makes the calls non-empty for a tool_use turn.
func parseMessage(raw []byte) (domain.AITurnResult, error) {
	var parsed antResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.AITurnResult{}, fmt.Errorf("decode AI response: %w", err)
	}
	res := domain.AITurnResult{}
	for _, block := range parsed.Content {
		switch block.Type {
		case "text":
			res.Text += block.Text
		case "tool_use":
			res.Calls = append(res.Calls, domain.AIToolCall{
				ID:       block.ID,
				Name:     block.Name,
				ArgsJSON: argsOrEmpty(string(block.Input)),
			})
		}
	}
	return res, nil
}
