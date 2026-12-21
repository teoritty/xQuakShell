package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"xquakshell/internal/domain"
)

// Chat history side of AIChatService: transcripts are kept on disk so a panel that closed - or an
// app that restarted - can be picked up again. See domain.AIChatRecord for why the storage is a
// plain file and what that costs; the retention window is the cleanup lever, and this file is where
// the window is read and enforced.

// ErrAIHistoryUnavailable answers history calls when no store was wired. Surfacing it rather than
// an empty list keeps a broken data directory from reading like "you have no saved chats".
var ErrAIHistoryUnavailable = errors.New("AI chat history storage is not available")

// RestoreChat replaces one open chat's transcript with a saved conversation, so the panel can go on
// from where the saved chat stopped. The pairing fields are carried across deliberately: a restored
// transcript is fed straight back to the provider, and an assistant tool_calls turn whose results
// lost their tool_call_id is a request the provider rejects - restore would poison the chat.
//
// A chat with a Send in flight is refused rather than overwritten mid-turn; the busy guard is the
// same map the second Send is refused on, so the answer cannot drift from what Cancel can reach.
func (s *AIChatService) RestoreChat(ctx context.Context, chatID, savedChatID string) error {
	if chatID == "" || savedChatID == "" {
		return errors.New("AI chat restore: both the open chat and the saved chat must be named")
	}
	if s.history == nil {
		return ErrAIHistoryUnavailable
	}
	if s.chatBusy(chatID) {
		return ErrAIChatBusy
	}
	record, err := s.history.LoadChat(ctx, savedChatID)
	if err != nil {
		return fmt.Errorf("restore chat %s: %w", savedChatID, err)
	}
	s.mu.Lock()
	s.histories[chatID] = messagesFromHistory(record.Messages)
	s.mu.Unlock()
	return nil
}

// ChatHistoryRecords lists saved conversations, newest first, for the history dialog.
func (s *AIChatService) ChatHistoryRecords(ctx context.Context) ([]domain.AIChatRecord, error) {
	if s.history == nil {
		return nil, ErrAIHistoryUnavailable
	}
	return s.history.ListChats(ctx)
}

// PruneExpiredHistory deletes saved conversations outside the retention window the user chose.
// "Never" answers 0 without touching the file: the store treats a zero cutoff as delete-nothing
// too, so the setting is enforced twice on purpose - a caller that forgot to read it cannot empty
// the history either.
func (s *AIChatService) PruneExpiredHistory(ctx context.Context) (int, error) {
	if s.history == nil {
		return 0, nil
	}
	settings, err := s.settings.GetSettings()
	if err != nil {
		return 0, fmt.Errorf("read AI history retention: %w", err)
	}
	days := settings.AI.HistoryRetentionDays
	if days <= 0 {
		return 0, nil
	}
	cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
	return s.history.PruneOlderThan(ctx, cutoff)
}

// persistChat writes the conversation of one finished send to the store. It runs whatever ended the
// loop - a finished answer, a provider failure, a Stop press - because "what was I doing in that
// tab" is exactly what the history is for, and a cancelled send still carries everything up to the
// stop.
func (s *AIChatService) persistChat(chatID string, o domain.AIOrigin) {
	if s.history == nil {
		return
	}
	messages := s.History(chatID)
	if len(messages) == 0 {
		return
	}
	record := domain.AIChatRecord{
		ChatID:         chatID,
		SessionID:      o.SessionID,
		ConnectionName: s.sessionLabel(o.SessionID),
		UpdatedAt:      time.Now().UTC(),
		Messages:       messagesToHistory(messages),
	}
	// Detached on purpose: this runs on the path a cancelled send returns through, and writing
	// the record of a stopped conversation through the cancelled context would fail in exactly
	// the case where keeping it matters most.
	if err := s.history.SaveChat(context.Background(), record); err != nil {
		slog.Warn("save AI chat history", "chat", chatID, "err", err)
	}
}

// sessionLabel is the saved connection's display name for the history row. An unknown or already
// closed session answers empty: the label decorates the row, and history has to stay readable
// after the tab it was written from is gone.
func (s *AIChatService) sessionLabel(sessionID string) string {
	if s.broker == nil {
		return ""
	}
	return s.broker.SessionLabel(sessionID)
}

func (s *AIChatService) chatBusy(chatID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cancels[chatID] != nil
}

// messagesToHistory and messagesFromHistory are the seam between the provider-facing AIMessage and
// the file-format AIChatMessage (§comment on domain.AIChatRecord): the struct names the model
// traffic uses must not become the names on disk.
func messagesToHistory(messages []domain.AIMessage) []domain.AIChatMessage {
	out := make([]domain.AIChatMessage, 0, len(messages))
	for _, m := range messages {
		entry := domain.AIChatMessage{
			Role:       m.Role,
			Content:    m.Content,
			ToolCallID: m.ToolCallID,
			ToolName:   m.ToolName,
		}
		for _, tc := range m.ToolCalls {
			entry.ToolCalls = append(entry.ToolCalls, domain.AIChatToolCall{ID: tc.ID, Name: tc.Name, ArgsJSON: tc.ArgsJSON})
		}
		out = append(out, entry)
	}
	return out
}

func messagesFromHistory(messages []domain.AIChatMessage) []domain.AIMessage {
	out := make([]domain.AIMessage, 0, len(messages))
	for _, m := range messages {
		entry := domain.AIMessage{
			Role:       m.Role,
			Content:    m.Content,
			ToolCallID: m.ToolCallID,
			ToolName:   m.ToolName,
		}
		for _, tc := range m.ToolCalls {
			entry.ToolCalls = append(entry.ToolCalls, domain.AIToolCall{ID: tc.ID, Name: tc.Name, ArgsJSON: tc.ArgsJSON})
		}
		out = append(out, entry)
	}
	return out
}
