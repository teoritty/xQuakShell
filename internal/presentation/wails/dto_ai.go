package wails

import (
	"time"

	"xquakshell/internal/domain"
)

// AISettingsDTO is the AI section as the settings dialog sees and owns it.
//
// There is no field here for the endpoint key and there must never be one: AppSettings crosses the
// bridge inside a DTO, so a credential field in this shape would be a credential handed to the
// webview. The dialog learns only that a key exists and which tail distinguishes it, through
// AppSettingsDTO's aiKeySet/aiKeyHint, and it writes a new one through SetAIKey alone.
//
// Validation is not this mapping's job. AISettings.Normalized runs in the service that persists
// the section, so a caller that never went through a DTO - the MCP door, a future import - gets
// the same defaults rather than a second, weaker rule.
type AISettingsDTO struct {
	Enabled               bool     `json:"enabled"`
	Dialect               string   `json:"dialect"`
	ConfirmationMode      string   `json:"confirmationMode"`
	ChatScope             string   `json:"chatScope"`
	AllowNewConnections   bool     `json:"allowNewConnections"`
	MCPRootEnabled        bool     `json:"mcpRootEnabled"`
	BaseURL               string   `json:"baseUrl"`
	Model                 string   `json:"model"`
	GuardModel            string   `json:"guardModel"`
	HistoryRetentionDays  int      `json:"historyRetentionDays"`
	SystemPrompt          string   `json:"systemPrompt"`
	AlwaysConfirmCommands []string `json:"alwaysConfirmCommands"`
}

// AIPairingDTO is the local-harness pairing block as the settings dialog shows it.
//
// Unlike the endpoint key, the pairing token does cross the bridge, and that is deliberate: the
// block exists to hand the user a snippet to paste into a harness, and the token only reaches a
// loopback port that exists only while the user switched it on - one click away from rotating it
// if the paste went somewhere unwanted. The endpoint key authorizes a paid account across the
// network and has no such on-screen delivery, which is why only that one stays out of a DTO.
type AIPairingDTO struct {
	McpRootEnabled bool   `json:"mcpRootEnabled"`
	EndpointFile   string `json:"endpointFile"`
	Token          string `json:"token"`
	Snippet        string `json:"snippet"`
}

func DTOToAISettings(dto AISettingsDTO) domain.AISettings {
	return domain.AISettings{
		Enabled:               dto.Enabled,
		Dialect:               dto.Dialect,
		ConfirmationMode:      dto.ConfirmationMode,
		ChatScope:             dto.ChatScope,
		AllowNewConnections:   dto.AllowNewConnections,
		MCPRootEnabled:        dto.MCPRootEnabled,
		BaseURL:               dto.BaseURL,
		Model:                 dto.Model,
		GuardModel:            dto.GuardModel,
		HistoryRetentionDays:  dto.HistoryRetentionDays,
		SystemPrompt:          dto.SystemPrompt,
		AlwaysConfirmCommands: dto.AlwaysConfirmCommands,
	}
}

// AIChatSummaryDTO is one row of the saved-conversation history dialog. It carries a preview, not
// the transcript: the dialog lists conversations to pick one, and shipping every saved message to
// list them would put the whole history file in front of the webview for a screen that shows a
// line each. UpdatedAt is RFC3339 so the frontend can render "today" versus an absolute date
// without parsing two shapes.
type AIChatSummaryDTO struct {
	ChatID         string `json:"chatId"`
	SessionID      string `json:"sessionId"`
	ConnectionName string `json:"connectionName,omitempty"`
	UpdatedAt      string `json:"updatedAt"`
	Preview        string `json:"preview"`
	MessageCount   int    `json:"messageCount"`
}

// aiHistoryPreviewRunes bounds the preview: long enough to recognise a conversation by its first
// line, short enough that the row stays a row.
const aiHistoryPreviewRunes = 120

func aiChatRecordsToSummaries(records []domain.AIChatRecord) []AIChatSummaryDTO {
	out := make([]AIChatSummaryDTO, 0, len(records))
	for _, rec := range records {
		out = append(out, AIChatSummaryDTO{
			ChatID:         rec.ChatID,
			SessionID:      rec.SessionID,
			ConnectionName: rec.ConnectionName,
			UpdatedAt:      rec.UpdatedAt.Format(time.RFC3339),
			Preview:        aiHistoryPreview(rec),
			MessageCount:   len(rec.Messages),
		})
	}
	return out
}

// aiHistoryPreview is the first user line, cut on runes so the cut cannot split a multibyte
// character the way aiEventDetail's bound exists to prevent.
func aiHistoryPreview(rec domain.AIChatRecord) string {
	for _, m := range rec.Messages {
		if m.Role != "user" {
			continue
		}
		runes := []rune(m.Content)
		if len(runes) <= aiHistoryPreviewRunes {
			return m.Content
		}
		return string(runes[:aiHistoryPreviewRunes])
	}
	return ""
}

// AIToolCallDTO is one call the model asked for, replayed back so the panel can show what an
// assistant turn wanted before the user was asked to approve it.
type AIToolCallDTO struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ArgsJSON string `json:"argsJson"`
}

// MessageDTO is one line of a chat transcript. The pairing fields matter as much as the text:
// a tool result without the id of the call it answers renders as an orphan, and an assistant
// turn without its calls cannot be shown as the turn that asked for them.
type MessageDTO struct {
	Role       string          `json:"role"`
	Content    string          `json:"content"`
	ToolCallID string          `json:"toolCallId,omitempty"`
	ToolName   string          `json:"toolName,omitempty"`
	ToolCalls  []AIToolCallDTO `json:"toolCalls,omitempty"`
}

func aiMessagesToDTO(messages []domain.AIMessage) []MessageDTO {
	out := make([]MessageDTO, 0, len(messages))
	for _, m := range messages {
		out = append(out, MessageDTO{
			Role:       m.Role,
			Content:    m.Content,
			ToolCallID: m.ToolCallID,
			ToolName:   m.ToolName,
			ToolCalls:  aiToolCallsToDTO(m.ToolCalls),
		})
	}
	return out
}

func aiToolCallsToDTO(calls []domain.AIToolCall) []AIToolCallDTO {
	if len(calls) == 0 {
		return nil
	}
	out := make([]AIToolCallDTO, 0, len(calls))
	for _, c := range calls {
		out = append(out, AIToolCallDTO{ID: c.ID, Name: c.Name, ArgsJSON: c.ArgsJSON})
	}
	return out
}

// AIChatEventDTO is one step of the agent loop as the chat panel receives it. Message is set only
// on the steps that add a turn, which is what lets a renderer show the transcript from the event
// stream without asking for a second source.
type AIChatEventDTO struct {
	ChatID  string      `json:"chatId"`
	Kind    string      `json:"kind"`
	Tool    string      `json:"tool,omitempty"`
	Detail  string      `json:"detail,omitempty"`
	Message *MessageDTO `json:"message,omitempty"`
}

func aiChatEventToDTO(ev domain.AIEvent) AIChatEventDTO {
	dto := AIChatEventDTO{ChatID: ev.ChatID, Kind: ev.Kind, Tool: ev.Tool, Detail: ev.Detail}
	if ev.Message != nil {
		msg := aiMessagesToDTO([]domain.AIMessage{*ev.Message})[0]
		dto.Message = &msg
	}
	return dto
}

// AIConfirmQuestionDTO is one broker call put in front of the user.
//
// The argument text travels in full: a summarised prompt is a question the user cannot check, and
// the value of the strict mode is that the person at the keyboard decides. RequestID is what the
// answer has to name, and SessionID is the window the question was asked in - an answer naming a
// different session is refused, which is why the dialog has to be able to say which is which.
type AIConfirmQuestionDTO struct {
	RequestID   string `json:"requestId"`
	Door        string `json:"door"`
	Tool        string `json:"tool"`
	ArgsText    string `json:"argsText"`
	TargetLabel string `json:"targetLabel,omitempty"`
	SessionID   string `json:"sessionId"`
}
