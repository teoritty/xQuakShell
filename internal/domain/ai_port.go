package domain

import (
	"context"
	"encoding/json"
	"errors"
)

// ErrAIRequestRejected reports that the provider refused the request shape itself (HTTP 400 /
// invalid_request), as opposed to a credential, rate or server failure. It is what lets the chat
// service decide to degrade a request knob once and remember, without matching transport details.
var ErrAIRequestRejected = errors.New("AI provider rejected the request shape")

// AICreds is one turn's worth of endpoint configuration, including the key that authorizes it. It is
// assembled inside infra from the vault, and it never travels back out: the only direction this data
// moves is toward the provider, so no DTO, event or audit record has a field that could carry it.
type AICreds struct {
	Dialect string
	BaseURL string
	APIKey  string
	Model   string
}

// AIMessage is one line of the conversation. ToolCallID and ToolName are set only on a tool result,
// which is what binds an answer to the call it answers — a provider that cannot match them rejects the
// turn rather than guessing which call a result belongs to. ToolCalls is the other half of that
// pairing, on the assistant's side: a tool result replayed without the assistant turn that asked for
// the call is an orphan every provider refuses, so an asking turn has to be storable and replayable
// exactly as it happened, prose and calls together.
type AIMessage struct {
	Role       string // system | user | assistant | tool
	Content    string
	ToolCallID string
	ToolName   string
	ToolCalls  []AIToolCall
	// ThinkingBlocks carries the reasoning blocks the model produced for this
	// assistant turn. Anthropic requires them replayed byte-identical when the
	// turn's tool results come back; the transcript persists no copy, so these
	// live only for the in-memory conversation of one send.
	ThinkingBlocks []AIThinkingBlock
}

// AIThinkingBlock is one reasoning block as the provider produced it. Text is
// displayable content only: Anthropic never returns raw chain-of-thought, it
// returns a summary or nothing, so this is a summary and the UI must not
// claim otherwise. Raw is the block exactly as it came off the wire, and
// replay uses Raw rather than the parsed fields — a signature is an opaque
// encrypted blob, and rebuilding the object from fields would let Go's key
// ordering disagree with the bytes the provider signed.
type AIThinkingBlock struct {
	Type      string // thinking | redacted_thinking
	Text      string
	Signature string
	Raw       json.RawMessage
}

// AIToolDef advertises one broker tool to the model. SchemaJSON is the provider-neutral JSON schema
// string; each dialect adapter reshapes it into whatever its wire format wants.
//
// The json tags exist for the MCP door: it marshals AIToolDefs() straight onto the wire so a
// harness is offered exactly the tool list the chat door is offered. The dialect adapters read the
// fields in Go and build their own wire shapes, so the tags cannot leak into a provider payload.
type AIToolDef struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	SchemaJSON  string `json:"schema"`
}

// AIToolCall is a tool the model asked for. ArgsJSON is carried as text rather than decoded here:
// argument validation belongs to the broker tool that owns the semantics, and a domain package
// parsing provider-specific argument shapes would be business rules in the wrong layer.
type AIToolCall struct {
	ID       string
	Name     string
	ArgsJSON string
}

// AITurnRequest is everything one model turn needs. OnDelta, when non-nil, receives streamed text as
// it arrives and is the only outbound channel during the turn; a nil one means the caller wants the
// completed text only.
type AITurnRequest struct {
	Creds    AICreds
	Messages []AIMessage
	Tools    []AIToolDef
	OnDelta  func(string)
	// OnThinking, when non-nil, receives displayable thinking text as it
	// arrives (a provider summary for Anthropic, the reasoning field for
	// OpenAI-compatible reasoners). It is separate from OnDelta because the
	// two render as different rows and a consumer that wants one must not be
	// forced to filter the other out of a single stream.
	OnThinking func(string)
	// DisableThinking asks the adapter to send the pre-thinking request shape
	// outright. The agent loop sets it once a gateway has refused thinking
	// for this endpoint and model, so the refusal round-trip is paid once per
	// conversation rather than once per send.
	DisableThinking bool
	// DisableRaisedCap asks the adapter to keep thinking but stop raising the
	// output cap for it: a gateway that accepted thinking yet refused the
	// raised cap memoizes that here, so each later model call does not re-take
	// the refused request the way DisableThinking's memo stopped the thinking
	// refusal.
	DisableRaisedCap bool
}

// AITurnResult is what the model answered: its prose, and the calls it wants executed. A turn with
// both is normal — the agent loop runs the calls and feeds the results back in.
type AITurnResult struct {
	Text  string
	Calls []AIToolCall
	// Thinking is every reasoning block the turn produced, in order, for
	// replay and for the transcript.
	Thinking []AIThinkingBlock
	// Truncated is set when the provider stopped on its output limit
	// (stop/finish reason max_tokens). Thinking counts against that limit, so
	// an answer can end mid-sentence with no error anywhere; the loop turns
	// this into a visible cut rather than a silently shortened reply.
	Truncated bool
	// Degraded names the request knob the provider refused before accepting an older shape -
	// "" | "thinking" | "max_tokens" - and is set only when the adapter retried at that older
	// shape inside one Turn. It is a fact about the endpoint, not the answer, so the chat
	// service memoizes it per dialect+baseURL+model and stops paying the refusal round-trip.
	Degraded string
}

// AIClient is the port for one provider turn, the seam between the agent loop in usecase and the
// wire dialects in infra. Signatures stay in stdlib types so no provider SDK type reaches a layer
// that is not allowed to import it, and a new provider is an adapter rather than a change here.
//
// Turn must return when ctx is cancelled: the model's endpoint is the slowest thing in an AI
// operation, and cancelling a chat turn that never stops generating is a leaked request and a bill.
type AIClient interface {
	Turn(ctx context.Context, req AITurnRequest) (AITurnResult, error)
}
