package domain

import "context"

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
}

// AITurnResult is what the model answered: its prose, and the calls it wants executed. A turn with
// both is normal — the agent loop runs the calls and feeds the results back in.
type AITurnResult struct {
	Text  string
	Calls []AIToolCall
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
