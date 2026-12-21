package domain

import (
	"context"
	"errors"
	"time"
)

// Chat history: conversations kept on disk so a closed or restarted panel can be picked up again.
//
// The storage is a plain file next to audit.db, and that is a stated compromise, not an oversight:
// a transcript carries whatever the remote machines printed, so it is more sensitive than the audit
// log it sits beside, and the product owner chose the simple file over vault encryption with the
// retention window as the cleanup lever (30/90/180 days, or never prune). Anyone revisiting this
// decision should treat this paragraph as the threat-model note, not as permission to add secrets
// to a chat.
//
// The persisted message shape is deliberately its own type rather than AIMessage: the provider
// structs are an in-process contract and their field names must not become a file format.

// AIChatToolCall is one persisted asking-turn call.
type AIChatToolCall struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ArgsJSON string `json:"argsJson,omitempty"`
}

// AIChatMessage is one persisted transcript line. ToolCallID and ToolCalls travel because a
// restored conversation must stay replayable: both providers reject an assistant tool_calls turn
// whose results are missing, so dropping the pairing would poison the chat on restore.
type AIChatMessage struct {
	Role       string           `json:"role"`
	Content    string           `json:"content"`
	ToolCallID string           `json:"toolCallId,omitempty"`
	ToolName   string           `json:"toolName,omitempty"`
	ToolCalls  []AIChatToolCall `json:"toolCalls,omitempty"`
}

// AIChatRecord is one saved conversation. UpdatedAt is what the retention window and the history
// list both sort and prune by.
type AIChatRecord struct {
	ChatID         string          `json:"chatId"`
	SessionID      string          `json:"sessionId"`
	ConnectionName string          `json:"connectionName,omitempty"`
	UpdatedAt      time.Time       `json:"updatedAt"`
	Messages       []AIChatMessage `json:"messages"`
}

// ErrAIChatNotFound answers a restore that names no saved conversation. One sentence for "gone"
// and "never existed" keeps an old chat id from being probed through the difference.
var ErrAIChatNotFound = errors.New("saved AI chat not found")

// AIChatHistoryStore is the persistence port for saved conversations. The contexts are named _
// because the file implementation reads and writes synchronously with no cancellable step to
// hand a context to; the signatures exist so a future SQLite implementation can honour them
// without touching callers.
type AIChatHistoryStore interface {
	// SaveChat upserts one conversation by ChatID.
	SaveChat(_ context.Context, record AIChatRecord) error
	// ListChats returns every saved conversation, newest first.
	ListChats(_ context.Context) ([]AIChatRecord, error)
	// LoadChat returns one conversation, or ErrAIChatNotFound.
	LoadChat(_ context.Context, chatID string) (*AIChatRecord, error)
	// PruneOlderThan deletes conversations last touched before cutoff and reports how many went.
	PruneOlderThan(_ context.Context, cutoff time.Time) (int, error)
}
