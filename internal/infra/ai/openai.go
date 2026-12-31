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

// chatCompletionsPath is appended to the base URL from settings. The OpenAI-compatible convention is
// that the base already carries the API version (…/v1), which is why this path has no version in it.
const chatCompletionsPath = "/chat/completions"

// finishLength is the OpenAI-family stop signal for "ran out of output room". Anthropic spells the
// same condition max_tokens, so the constant is dialect-local rather than shared in httpdo.
const finishLength = "length"

// openAIChat implements the OpenAI-compatible Chat Completions dialect, which is also what most
// self-hosted gateways speak, so the base URL is a setting rather than a constant.
type openAIChat struct {
	tr *transport
}

func newOpenAIChat() *openAIChat {
	return &openAIChat{tr: newTransport()}
}

// bearerAuth is the whole of this dialect's authentication. It is set on the request and never
// copied anywhere else, so nothing in this package can hand the key to an error or a log line.
func bearerAuth(apiKey string) http.Header {
	header := http.Header{}
	header.Set("Authorization", "Bearer "+apiKey)
	return header
}

// outMessage is one conversation line on the wire. A tool result is a message of its own role with
// the call ID attached, which is how the provider matches an answer to the call it answers; the
// asking side travels as a message.tool_calls array on the assistant message, because a result
// replayed without the turn that asked for it is an orphan the endpoint rejects.
type outMessage struct {
	Role       string        `json:"role"`
	Content    string        `json:"content"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
	ToolCalls  []outToolCall `json:"tool_calls,omitempty"`
}

// outToolCall mirrors inToolCall back out. Arguments travel as the JSON *text* the model wrote, not
// as a decoded object - that is this dialect's shape, and re-encoding would let Go's key ordering
// silently disagree with what the provider tokenised on the previous turn.
type outToolCall struct {
	ID       string              `json:"id"`
	Type     string              `json:"type"`
	Function outToolCallFunction `json:"function"`
}

type outToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type outFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type outTool struct {
	Type     string      `json:"type"`
	Function outFunction `json:"function"`
}

type outRequest struct {
	Model    string       `json:"model"`
	Messages []outMessage `json:"messages"`
	Tools    []outTool    `json:"tools,omitempty"`
	Stream   bool         `json:"stream,omitempty"`
}

// portMessages maps the port's conversation onto the wire. Roles pass through unchanged: the port
// documents exactly the four this dialect takes, and inventing a role for anything else would hide
// a caller bug behind a request the provider would then reject for a different reason.
func portMessages(msgs []domain.AIMessage) []outMessage {
	out := make([]outMessage, 0, len(msgs))
	for _, m := range msgs {
		wire := outMessage{Role: m.Role, Content: m.Content, ToolCallID: m.ToolCallID}
		for _, call := range m.ToolCalls {
			wire.ToolCalls = append(wire.ToolCalls, outToolCall{
				ID:       call.ID,
				Type:     "function",
				Function: outToolCallFunction{Name: call.Name, Arguments: argsOrEmpty(call.ArgsJSON)},
			})
		}
		out = append(out, wire)
	}
	return out
}

// portTools advertises the broker's tools. An invalid schema is refused here rather than surfacing
// later as a json.Marshal error that names no tool, which is the only way a caller could tell which
// of its tool definitions is broken.
func portTools(tools []domain.AIToolDef) ([]outTool, error) {
	if len(tools) == 0 {
		return nil, nil
	}
	out := make([]outTool, 0, len(tools))
	for _, t := range tools {
		schema := strings.TrimSpace(t.SchemaJSON)
		if schema != "" && !json.Valid([]byte(schema)) {
			return nil, fmt.Errorf("tool %s has a malformed JSON schema", t.Name)
		}
		tool := outTool{Type: "function", Function: outFunction{Name: t.Name, Description: t.Description}}
		if schema != "" {
			tool.Function.Parameters = json.RawMessage(schema)
		}
		out = append(out, tool)
	}
	return out, nil
}

type inFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type inToolCall struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Function inFunctionCall `json:"function"`
}

// inMessage and friends list only the fields this adapter reads. What a provider sends beyond them
// is dropped on decode, which keeps the list a record of what a turn actually depends on.
//
// reasoning_content is the community-wide key for a reasoner's deliberation (DeepSeek-R1, Qwen and
// most gateways); reasoning is the Kimi-family spelling. Neither is ever part of content: the two
// render as different rows and replay only content.
type inMessage struct {
	Content          string       `json:"content"`
	ReasoningContent string       `json:"reasoning_content"`
	Reasoning        string       `json:"reasoning"`
	ToolCalls        []inToolCall `json:"tool_calls"`
}

type inChoice struct {
	Message      inMessage `json:"message"`
	FinishReason string    `json:"finish_reason"`
}

type inResponse struct {
	Choices []inChoice `json:"choices"`
}

// deltaToolCall is one fragment of a streamed call. Only the first fragment for an index carries the
// id and name, and the arguments arrive split wherever the provider chose.
type deltaToolCall struct {
	Index    int            `json:"index"`
	ID       string         `json:"id"`
	Function inFunctionCall `json:"function"`
}

type delta struct {
	Content          string          `json:"content"`
	ReasoningContent string          `json:"reasoning_content"`
	Reasoning        string          `json:"reasoning"`
	ToolCalls        []deltaToolCall `json:"tool_calls"`
}

type chunkChoice struct {
	Delta        delta  `json:"delta"`
	FinishReason string `json:"finish_reason"`
}

type chunk struct {
	Choices []chunkChoice `json:"choices"`
}

// Turn runs one model turn. The dialect is chosen by New, so creds.Dialect is not re-checked here;
// the fields that actually address the endpoint are.
func (c *openAIChat) Turn(ctx context.Context, req domain.AITurnRequest) (domain.AITurnResult, error) {
	tools, err := portTools(req.Tools)
	if err != nil {
		return domain.AITurnResult{}, err
	}
	payload := outRequest{
		Model:    req.Creds.Model,
		Messages: portMessages(req.Messages),
		Tools:    tools,
		// Either live callback asks for the event stream: a caller that only
		// wants thinking still needs it as it arrives, and a non-streamed
		// answer would deliver the reasoning all at once at the end.
		Stream: req.OnDelta != nil || req.OnThinking != nil,
	}
	httpReq, err := c.tr.newRequest(ctx, joinEndpoint(req.Creds.BaseURL, chatCompletionsPath), payload, bearerAuth(req.Creds.APIKey))
	if err != nil {
		return domain.AITurnResult{}, err
	}
	// This dialect sends no thinking knob and no max_tokens, so there is nothing to degrade:
	// the 400 classification is only asked to say that, and the request is refused with the
	// shared sentinel. A gateway that rejects reasoning output has no request knob here to name;
	// the turn simply fails, and the service surfaces it.
	resp, _, err := c.tr.sendClassified(httpReq, false, false)
	if err != nil {
		var status ErrStatus
		if errors.As(err, &status) && int(status) == http.StatusBadRequest {
			return domain.AITurnResult{}, fmt.Errorf("%w: %w", domain.ErrAIRequestRejected, err)
		}
		return domain.AITurnResult{}, err
	}
	defer resp.Body.Close()

	if req.OnDelta == nil && req.OnThinking == nil {
		raw, err := readCapped(resp.Body, maxResponseBytes)
		if err != nil {
			return domain.AITurnResult{}, err
		}
		return parseCompletion(raw)
	}
	return c.stream(ctx, resp.Body, req.OnDelta, req.OnThinking)
}

func (c *openAIChat) stream(ctx context.Context, body io.Reader, onDelta, onThinking func(string)) (domain.AITurnResult, error) {
	state := newStreamState()
	if err := scanSSE(ctx, body, func(payload []byte) error {
		var next chunk
		if err := json.Unmarshal(payload, &next); err != nil {
			return fmt.Errorf("decode AI stream event: %w", err)
		}
		absorbChunk(state, next, onDelta, onThinking)
		return state.checkSize()
	}); err != nil {
		return domain.AITurnResult{}, err
	}
	return state.result(), nil
}

func absorbChunk(state *streamState, next chunk, onDelta, onThinking func(string)) {
	for _, choice := range next.Choices {
		if choice.Delta.Content != "" {
			state.text.WriteString(choice.Delta.Content)
			if onDelta != nil {
				onDelta(choice.Delta.Content)
			}
		}
		reasoning := choice.Delta.ReasoningContent
		if reasoning == "" {
			reasoning = choice.Delta.Reasoning
		}
		if reasoning != "" {
			state.thinking.WriteString(reasoning)
			if onThinking != nil {
				onThinking(reasoning)
			}
		}
		if choice.FinishReason == finishLength {
			state.truncated = true
		}
		for _, call := range choice.Delta.ToolCalls {
			state.calls.note(call.Index, call.ID, call.Function.Name)
			state.calls.appendArgs(call.Index, call.Function.Arguments)
		}
	}
}

// parseCompletion reads a whole non-streamed answer. finish_reason is consulted only for length:
// the calls this turn wants already travel in message.tool_calls, and a turn carrying both prose
// and calls is normal, so no other value of the field adds anything the result does not say.
// length is the exception — an answer cut at the output cap is otherwise indistinguishable from a
// complete one.
func parseCompletion(raw []byte) (domain.AITurnResult, error) {
	var parsed inResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.AITurnResult{}, fmt.Errorf("decode AI response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return domain.AITurnResult{}, fmt.Errorf("AI provider returned no choices")
	}
	choice := parsed.Choices[0]
	message := choice.Message
	res := domain.AITurnResult{Text: message.Content, Truncated: choice.FinishReason == finishLength}
	reasoning := message.ReasoningContent
	if reasoning == "" {
		reasoning = message.Reasoning
	}
	if reasoning != "" {
		res.Thinking = []domain.AIThinkingBlock{{Type: "thinking", Text: reasoning}}
	}
	for _, call := range message.ToolCalls {
		res.Calls = append(res.Calls, domain.AIToolCall{
			ID:       call.ID,
			Name:     call.Function.Name,
			ArgsJSON: argsOrEmpty(call.Function.Arguments),
		})
	}
	return res, nil
}
