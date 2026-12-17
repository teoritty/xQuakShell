package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"xquakshell/internal/domain"
	"xquakshell/internal/infra/persistence"
)

// The history tests run against the real file store over a temp dir, not a mock: the invariant is
// that a conversation survives the round trip through disk, and a fake store would test the
// service's calls to a fake instead of the pairing actually coming back.

func newChatHistoryStore(t *testing.T) domain.AIChatHistoryStore {
	t.Helper()
	store, err := persistence.NewFileAIChatHistoryStore(t.TempDir())
	if err != nil {
		t.Fatalf("open history store: %v", err)
	}
	return store
}

// The transcript has to be on disk once the loop ends, carrying the pairing fields: history's
// whole promise is that a restored chat can go on, and both providers reject a replayed
// assistant tool_calls turn whose tool result lost its call id.
func TestSendPersistsTheFinishedConversation(t *testing.T) {
	store := newChatHistoryStore(t)
	h := newAIChatHarnessStore(enabledChatSettings(), store)
	h.client.answers = []domain.AITurnResult{
		{Calls: []domain.AIToolCall{{ID: "id_a", Name: aiToolExec, ArgsJSON: `{"command":"ls"}`}}},
		{Text: "one file"},
	}
	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "list files"); err != nil {
		t.Fatalf("Send: %v", err)
	}

	rec, err := store.LoadChat(context.Background(), "c1")
	if err != nil {
		t.Fatalf("LoadChat after Send: %v", err)
	}
	if rec.SessionID != "s-1" || rec.ConnectionName != "web" {
		t.Errorf("record names session %q / connection %q, want the sending session and its label", rec.SessionID, rec.ConnectionName)
	}
	if len(rec.Messages) != 4 {
		t.Fatalf("record holds %d messages, want user + asking turn + tool result + answer", len(rec.Messages))
	}
	var asking, result *domain.AIChatMessage
	for i := range rec.Messages {
		if len(rec.Messages[i].ToolCalls) > 0 {
			asking = &rec.Messages[i]
		}
		if rec.Messages[i].Role == "tool" {
			result = &rec.Messages[i]
		}
	}
	if asking == nil || result == nil || asking.ToolCalls[0].ID != "id_a" || result.ToolCallID != "id_a" {
		t.Errorf("tool pairing lost on disk: %+v; a restore of this chat would be a provider 400", rec.Messages)
	}
}

// A stopped send still has a conversation worth keeping - "what was I doing in that tab" is
// exactly what the history is for - so the write follows the loop whatever ended it.
func TestSendPersistsACancelledConversationToo(t *testing.T) {
	store := newChatHistoryStore(t)
	h := newAIChatHarnessStore(enabledChatSettings(), store)
	h.sessions.onExec = func() { h.svc.Cancel("c1") }
	h.client.answers = []domain.AITurnResult{
		{Calls: []domain.AIToolCall{{ID: "id_a", Name: aiToolExec, ArgsJSON: `{"command":"one"}`}}},
		{Text: "will not arrive before the stop lands"},
	}
	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "run something"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Send error = %v, want context.Canceled", err)
	}
	rec, err := store.LoadChat(context.Background(), "c1")
	if err != nil {
		t.Fatalf("LoadChat after a cancelled Send: %v", err)
	}
	if len(rec.Messages) < 3 {
		t.Errorf("cancelled conversation holds %d messages, want the user line and the completed tool pair", len(rec.Messages))
	}
}

// Restoring puts the saved conversation into the open chat and straight into the next request:
// the provider must see the restored turns, pairing intact, as if they had never left memory.
func TestRestoreChatFeedsTheSavedConversationBackIntoTheLoop(t *testing.T) {
	store := newChatHistoryStore(t)
	saved := domain.AIChatRecord{
		ChatID: "old-chat", SessionID: "s-1", UpdatedAt: time.Now().UTC(),
		Messages: []domain.AIChatMessage{
			{Role: "user", Content: "list files"},
			{Role: "assistant", Content: "", ToolCalls: []domain.AIChatToolCall{{ID: "id_a", Name: aiToolExec, ArgsJSON: `{"command":"ls"}`}}},
			{Role: "tool", Content: "afile", ToolCallID: "id_a", ToolName: aiToolExec},
			{Role: "assistant", Content: "one file"},
		},
	}
	if err := store.SaveChat(context.Background(), saved); err != nil {
		t.Fatalf("seed: %v", err)
	}
	h := newAIChatHarnessStore(enabledChatSettings(), store)
	if err := h.svc.RestoreChat(context.Background(), "c1", "old-chat"); err != nil {
		t.Fatalf("RestoreChat: %v", err)
	}
	if got := h.svc.History("c1"); len(got) != 4 || got[0].Content != "list files" {
		t.Fatalf("open chat after restore = %+v, want the four saved messages", got)
	}

	h.client.answers = []domain.AITurnResult{{Text: "still one file"}}
	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "and now?"); err != nil {
		t.Fatalf("Send after restore: %v", err)
	}
	assertNoOrphanAskingTurns(t, h.client.request(0))
	req := h.client.request(0)
	var sawToolResult bool
	for _, m := range req.Messages {
		if m.Role == "tool" && m.ToolCallID == "id_a" {
			sawToolResult = true
		}
	}
	if !sawToolResult {
		t.Error("the request does not replay the restored tool result; restore would poison the conversation")
	}
}

func TestRestoreChatUnknownSavedChatAnswersTheSentinel(t *testing.T) {
	h := newAIChatHarnessStore(enabledChatSettings(), newChatHistoryStore(t))
	if err := h.svc.RestoreChat(context.Background(), "c1", "no-such-chat"); !errors.Is(err, domain.ErrAIChatNotFound) {
		t.Errorf("RestoreChat unknown = %v, want domain.ErrAIChatNotFound", err)
	}
}

// A restore mid-send would swap the transcript under a loop that is still appending to it and
// orphan the running send's cancel slot - the same corruption a second concurrent Send is
// refused for, answered with the same sentinel.
func TestRestoreChatRefusedWhileASendIsInFlight(t *testing.T) {
	store := newChatHistoryStore(t)
	if err := store.SaveChat(context.Background(), domain.AIChatRecord{
		ChatID: "old-chat", UpdatedAt: time.Now().UTC(),
		Messages: []domain.AIChatMessage{{Role: "user", Content: "x"}},
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	vault := newAITestVault(enabledChatSettings())
	vault.data.AIKey = []byte("sk-test")
	settings := NewSettingsService(vault, nil, nil)
	broker := NewAIBroker(AIBrokerConfig{Settings: settings, Sessions: newAISpySessions(domain.ConnectionSession{SessionID: "s-1", State: domain.SessionReady})})
	blocker := &aiBlockingChatClient{entered: make(chan struct{})}
	svc := NewAIChatService(AIChatServiceConfig{
		Broker:    broker,
		Settings:  settings,
		NewClient: func(string) (domain.AIClient, error) { return blocker, nil },
		History:   store,
	})
	sendErr := make(chan error, 1)
	go func() { sendErr <- svc.Send(context.Background(), "c1", chatOrigin(), "hello") }()
	<-blocker.entered

	if err := svc.RestoreChat(context.Background(), "c1", "old-chat"); !errors.Is(err, ErrAIChatBusy) {
		t.Errorf("RestoreChat during a send = %v, want ErrAIChatBusy", err)
	}
	svc.Cancel("c1")
	<-sendErr
}

func TestRestoreChatNeedsBothChatIDs(t *testing.T) {
	h := newAIChatHarnessStore(enabledChatSettings(), newChatHistoryStore(t))
	if err := h.svc.RestoreChat(context.Background(), "c1", ""); err == nil {
		t.Error("RestoreChat with no saved chat id returned nil; the call cannot name what to restore")
	}
	if err := h.svc.RestoreChat(context.Background(), "", "old"); err == nil {
		t.Error("RestoreChat with no open chat id returned nil; the call cannot name where to put it")
	}
}

func TestChatHistoryUnavailableWhenNoStoreIsWired(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	if _, err := h.svc.ChatHistoryRecords(context.Background()); !errors.Is(err, ErrAIHistoryUnavailable) {
		t.Errorf("list without a store = %v, want ErrAIHistoryUnavailable", err)
	}
	if err := h.svc.RestoreChat(context.Background(), "c1", "x"); !errors.Is(err, ErrAIHistoryUnavailable) {
		t.Errorf("restore without a store = %v, want ErrAIHistoryUnavailable", err)
	}
}

// The retention window is the whole cleanup story for a plaintext history file, so "never" and
// the day windows have to be enforced here, not left to whatever the store's caller remembers.
func TestPruneExpiredHistoryHonoursTheRetentionSetting(t *testing.T) {
	cases := []struct {
		name      string
		retention int
		wantGone  bool
	}{
		{"a 30-day window deletes last month's chat", 30, true},
		{"never keeps it", domain.AIHistoryNever, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ai := enabledChatSettings()
			ai.HistoryRetentionDays = tc.retention
			store := newChatHistoryStore(t)
			old := domain.AIChatRecord{
				ChatID: "old-chat", UpdatedAt: time.Now().UTC().Add(-45 * 24 * time.Hour),
				Messages: []domain.AIChatMessage{{Role: "user", Content: "x"}},
			}
			if err := store.SaveChat(context.Background(), old); err != nil {
				t.Fatalf("seed: %v", err)
			}
			h := newAIChatHarnessStore(ai, store)
			// The vault carries the settings the harness read for ai, so the service sees the window.
			removed, err := h.svc.PruneExpiredHistory(context.Background())
			if err != nil {
				t.Fatalf("prune: %v", err)
			}
			_, loadErr := store.LoadChat(context.Background(), "old-chat")
			gone := errors.Is(loadErr, domain.ErrAIChatNotFound)
			if gone != tc.wantGone {
				t.Errorf("after prune (retention %d): gone = %v, removed = %d, want gone = %v", tc.retention, gone, removed, tc.wantGone)
			}
			if tc.wantGone && removed != 1 {
				t.Errorf("prune reported %d removed, want 1", removed)
			}
		})
	}
}

// SessionLabel decorates the history row; a closed or unknown session must answer empty rather
// than an error, because the conversation outlives the tab it was written in.
func TestBrokerSessionLabelAnswersEmptyForUnknownSessions(t *testing.T) {
	broker := NewAIBroker(AIBrokerConfig{Sessions: newAISpySessions(domain.ConnectionSession{SessionID: "s-1", ConnectionName: "web", State: domain.SessionReady})})
	if got := broker.SessionLabel("s-1"); got != "web" {
		t.Errorf("label = %q, want the session's connection name", got)
	}
	if got := broker.SessionLabel("gone"); got != "" {
		t.Errorf("label for a closed session = %q, want empty", got)
	}
	unwired := NewAIBroker(AIBrokerConfig{})
	if got := unwired.SessionLabel("s-1"); got != "" {
		t.Errorf("label without sessions wiring = %q, want empty", got)
	}
}
