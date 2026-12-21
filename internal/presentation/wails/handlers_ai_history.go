package wails

import (
	"errors"
	"log/slog"

	"xquakshell/internal/domain"
	"xquakshell/internal/usecase"
)

// Chat-history handlers: the list the history dialog shows and the restore that puts a saved
// conversation back into the open panel. They sit in their own file because handlers_ai.go carries
// the chat, settings, confirmation and pairing surface already, and these two RPCs are a dialog of
// their own.

// AIChatHistoryList answers the history dialog with one summary per saved conversation, newest
// first. Summaries, not transcripts: the dialog picks a row, and the transcript of the row it
// picks is what the restore carries back.
func (a *AppAPI) AIChatHistoryList() ([]AIChatSummaryDTO, error) {
	if a.aiChat == nil {
		return nil, errAIUnavailable
	}
	records, err := a.aiChat.ChatHistoryRecords(a.reqCtx())
	if err != nil {
		// An unwired store is a wiring fact, not user input to reland; the sentence says the
		// feature is off without quoting the data directory the store failed to open.
		if errors.Is(err, usecase.ErrAIHistoryUnavailable) {
			return nil, errAIUnavailable
		}
		slog.Warn("list AI chat history", "err", err)
		return nil, errAIOperation
	}
	return aiChatRecordsToSummaries(records), nil
}

// AIRestoreChat replaces the open chat's transcript with a saved conversation. The chat keeps its
// own id: the saved id names where the messages came from, and after this call the panel is one
// ordinary conversation - the history it was restored from is not re-bound to it.
func (a *AppAPI) AIRestoreChat(chatID, savedChatID string) error {
	if a.aiChat == nil {
		return errAIUnavailable
	}
	if chatID == "" || savedChatID == "" {
		return errAIChatNeedsID
	}
	if err := a.aiChat.RestoreChat(a.reqCtx(), chatID, savedChatID); err != nil {
		switch {
		case errors.Is(err, usecase.ErrAIChatBusy):
			return errAIChatBusyUI
		case errors.Is(err, domain.ErrAIChatNotFound):
			return errAIHistoryGone
		case errors.Is(err, usecase.ErrAIHistoryUnavailable):
			return errAIUnavailable
		default:
			slog.Warn("restore AI chat", "err", err)
			return errAIOperation
		}
	}
	return nil
}
