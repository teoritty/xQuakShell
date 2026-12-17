package wails

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"xquakshell/internal/domain"
)

// History handler coverage per §2.4: happy list, invalid input, unknown saved chat, feature not
// wired, plus the DTO contract (preview bound, no credential material crossing the bridge).
//
// The store here is an in-memory double: the presentation layer may not import infra even in a
// test (unlike usecase), and the file store has its own suite in its own package. What these
// handlers need from the port is ordering, the not-found sentinel and pruning - all three pinned
// below.

type aiHistoryStubStore struct {
	mu    sync.Mutex
	chats map[string]domain.AIChatRecord
}

func newAIHistoryStubStore() *aiHistoryStubStore {
	return &aiHistoryStubStore{chats: map[string]domain.AIChatRecord{}}
}

func (s *aiHistoryStubStore) SaveChat(_ context.Context, rec domain.AIChatRecord) error {
	if rec.ChatID == "" {
		return errors.New("stub: a record needs a chat id")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chats[rec.ChatID] = rec
	return nil
}

func (s *aiHistoryStubStore) ListChats(_ context.Context) ([]domain.AIChatRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.AIChatRecord, 0, len(s.chats))
	for _, r := range s.chats {
		out = append(out, r)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].UpdatedAt.After(out[b].UpdatedAt) })
	return out, nil
}

func (s *aiHistoryStubStore) LoadChat(_ context.Context, chatID string) (*domain.AIChatRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.chats[chatID]
	if !ok {
		return nil, fmt.Errorf("load chat %q: %w", chatID, domain.ErrAIChatNotFound)
	}
	return &rec, nil
}

func (s *aiHistoryStubStore) PruneOlderThan(_ context.Context, cutoff time.Time) (int, error) {
	if cutoff.IsZero() {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for id, r := range s.chats {
		if r.UpdatedAt.Before(cutoff) {
			delete(s.chats, id)
			removed++
		}
	}
	return removed, nil
}

func newAIHistoryHarness(t *testing.T) (*aiHarness, domain.AIChatHistoryStore) {
	t.Helper()
	store := newAIHistoryStubStore()
	return newAIHarnessStore(t, aiVaultWithAI(), aiNoClient, store), store
}

func seedChat(store domain.AIChatHistoryStore, id string, updated time.Time, firstUser string) error {
	return store.SaveChat(context.Background(), domain.AIChatRecord{
		ChatID: id, SessionID: "s-1", ConnectionName: "web", UpdatedAt: updated,
		Messages: []domain.AIChatMessage{
			{Role: "user", Content: firstUser},
			{Role: "assistant", Content: "done"},
		},
	})
}

func TestAIChatHistoryListReturnsNewestFirstSummaries(t *testing.T) {
	h, store := newAIHistoryHarness(t)
	now := time.Now().UTC().Truncate(time.Second)
	if err := seedChat(store, "old", now.Add(-time.Hour), "older question"); err != nil {
		t.Fatalf("seed old: %v", err)
	}
	if err := seedChat(store, "fresh", now, "fresh question"); err != nil {
		t.Fatalf("seed fresh: %v", err)
	}

	got, err := h.api.AIChatHistoryList()
	if err != nil {
		t.Fatalf("AIChatHistoryList: %v", err)
	}
	if len(got) != 2 || got[0].ChatID != "fresh" || got[1].ChatID != "old" {
		t.Fatalf("list = %+v, want two rows newest first", got)
	}
	if got[0].Preview != "fresh question" || got[0].MessageCount != 2 || got[0].ConnectionName != "web" {
		t.Errorf("row = %+v, want the first user line, the message count and the connection label", got[0])
	}
	if _, parseErr := time.Parse(time.RFC3339, got[0].UpdatedAt); parseErr != nil {
		t.Errorf("updatedAt = %q, want RFC3339 the frontend can format", got[0].UpdatedAt)
	}
	// A summary row is the whole payload: no transcript rides along, and nothing that could
	// quote the planted endpoint key may cross the bridge in either direction.
	raw, marshalErr := json.Marshal(got)
	if marshalErr != nil {
		t.Fatalf("marshal summaries: %v", marshalErr)
	}
	if strings.Contains(string(raw), aiPlantedKey) {
		t.Errorf("history payload carries the endpoint key: %s", raw)
	}
}

func TestAIChatHistoryListPreviewsAreBoundedAndSkipNonUserLines(t *testing.T) {
	h, store := newAIHistoryHarness(t)
	long := strings.Repeat("я", 300)
	if err := store.SaveChat(context.Background(), domain.AIChatRecord{
		ChatID: "long", SessionID: "s-1", UpdatedAt: time.Now().UTC(),
		Messages: []domain.AIChatMessage{
			{Role: "assistant", Content: "an answer arrives before any question"},
			{Role: "user", Content: long},
		},
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	got, err := h.api.AIChatHistoryList()
	if err != nil {
		t.Fatalf("AIChatHistoryList: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("list = %+v, want one row", got)
	}
	// The preview skips the assistant line and cuts the user line on runes: 120 runes of a
	// multibyte character, not 120 bytes splitting one in half.
	if len([]rune(got[0].Preview)) != aiHistoryPreviewRunes {
		t.Errorf("preview length = %d runes, want the bound %d; a long first line must stay a row", len([]rune(got[0].Preview)), aiHistoryPreviewRunes)
	}
	if strings.ContainsRune(got[0].Preview, 0xFFFD) {
		t.Error("preview cut split a multibyte character")
	}
}

func TestAIChatHistoryHandlersRefuseWhenTheFeatureIsNotWired(t *testing.T) {
	api := &AppAPI{}
	if _, err := api.AIChatHistoryList(); !errors.Is(err, errAIUnavailable) {
		t.Errorf("list without wiring = %v, want errAIUnavailable", err)
	}
	if err := api.AIRestoreChat("c1", "old"); !errors.Is(err, errAIUnavailable) {
		t.Errorf("restore without wiring = %v, want errAIUnavailable", err)
	}
}

func TestAIChatHistoryListAnswersUnavailableWhenNoStoreIsWired(t *testing.T) {
	h := newAIHarness(t, aiVaultWithAI(), aiNoClient)
	if _, err := h.api.AIChatHistoryList(); !errors.Is(err, errAIUnavailable) {
		t.Errorf("list without a store = %v, want errAIUnavailable, not a silently empty history", err)
	}
}

func TestAIRestoreChatRefusesEmptyIDsBeforeAnythingElse(t *testing.T) {
	h, store := newAIHistoryHarness(t)
	if err := seedChat(store, "old", time.Now(), "x"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := h.api.AIRestoreChat("", "old"); !errors.Is(err, errAIChatNeedsID) {
		t.Errorf("empty open chat = %v, want errAIChatNeedsID", err)
	}
	if err := h.api.AIRestoreChat("c1", ""); !errors.Is(err, errAIChatNeedsID) {
		t.Errorf("empty saved chat = %v, want errAIChatNeedsID", err)
	}
}

func TestAIRestoreChatUnknownSavedChatGetsItsOwnSentence(t *testing.T) {
	h, _ := newAIHistoryHarness(t)
	err := h.api.AIRestoreChat("c1", "no-such-chat")
	if !errors.Is(err, errAIHistoryGone) {
		t.Fatalf("restore unknown = %v, want errAIHistoryGone", err)
	}
	if strings.Contains(err.Error(), "ai-chats.json") || strings.Contains(err.Error(), "open ") {
		t.Errorf("restore error quotes the file layer to the user: %q", err.Error())
	}
}

func TestAIRestoreChatFeedsTheSavedConversationIntoTheOpenPanel(t *testing.T) {
	h, store := newAIHistoryHarness(t)
	if err := store.SaveChat(context.Background(), domain.AIChatRecord{
		ChatID: "old", SessionID: "s-1", UpdatedAt: time.Now().UTC(),
		Messages: []domain.AIChatMessage{
			{Role: "user", Content: "what files are here"},
			{Role: "tool", Content: "afile", ToolCallID: "id_a", ToolName: "exec"},
		},
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := h.api.AIRestoreChat("c1", "old"); err != nil {
		t.Fatalf("AIRestoreChat: %v", err)
	}
	got := h.api.AIChatHistory("c1")
	if len(got) != 2 || got[0].Content != "what files are here" || got[1].ToolCallID != "id_a" {
		t.Errorf("panel transcript after restore = %+v, want the saved lines with pairing intact", got)
	}
}

// Saving the AI section is when the retention window changes, so the history is cut to it there
// and then - not at some later start the user may never reach.
func TestSaveAISettingsPrunesHistoryToTheNewWindow(t *testing.T) {
	h, store := newAIHistoryHarness(t)
	if err := seedChat(store, "stale", time.Now().UTC().Add(-100*24*time.Hour), "old chat"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := h.api.SaveAISettings(AISettingsDTO{Enabled: true, Dialect: "openai", Model: "m", HistoryRetentionDays: 30}, ""); err != nil {
		t.Fatalf("SaveAISettings: %v", err)
	}
	list, err := h.api.AIChatHistoryList()
	if err != nil {
		t.Fatalf("list after save: %v", err)
	}
	if len(list) != 0 {
		t.Errorf("history after a 30-day save still holds %d rows; the window took effect without pruning", len(list))
	}
}

// "Never" is a value with teeth: a save choosing it must not empty the history, and the
// normalized zero must not either (an older dialog build that never sends the field keeps the
// default window, not a wipe).
func TestSaveAISettingsNeverRetentionKeepsHistory(t *testing.T) {
	h, store := newAIHistoryHarness(t)
	if err := seedChat(store, "ancient", time.Now().UTC().Add(-1000*24*time.Hour), "very old chat"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := h.api.SaveAISettings(AISettingsDTO{Enabled: true, Dialect: "openai", Model: "m", HistoryRetentionDays: domain.AIHistoryNever}, ""); err != nil {
		t.Fatalf("SaveAISettings: %v", err)
	}
	list, err := h.api.AIChatHistoryList()
	if err != nil {
		t.Fatalf("list after save: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("never-retention save left %d rows, want the ancient chat untouched", len(list))
	}
}
