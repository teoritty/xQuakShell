package persistence

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"xquakshell/internal/domain"
)

func newChatStore(t *testing.T) *FileAIChatHistoryStore {
	t.Helper()
	store, err := NewFileAIChatHistoryStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	return store
}

func chatRecord(id string, updated time.Time) domain.AIChatRecord {
	return domain.AIChatRecord{
		ChatID:         id,
		SessionID:      "s-1",
		ConnectionName: "web",
		UpdatedAt:      updated,
		Messages: []domain.AIChatMessage{
			{Role: "user", Content: "list files"},
			{Role: "assistant", Content: "afile", ToolCalls: []domain.AIChatToolCall{{ID: "c1", Name: "exec", ArgsJSON: `{"command":"ls"}`}}},
			{Role: "tool", Content: "afile", ToolCallID: "c1", ToolName: "exec"},
		},
	}
}

func TestChatStoreRoundTripsAPairingCompleteTranscript(t *testing.T) {
	store := newChatStore(t)
	now := time.Now().UTC().Truncate(time.Second)
	if err := store.SaveChat(context.Background(), chatRecord("ai-s1-a", now)); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := store.LoadChat(context.Background(), "ai-s1-a")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got.ConnectionName != "web" || len(got.Messages) != 3 {
		t.Fatalf("loaded record = %+v, want the record that was saved", got)
	}
	// The pairing fields surviving is the restore being replayable: an assistant tool_calls turn
	// whose tool result lost its ToolCallID is a provider-rejected conversation.
	if got.Messages[1].ToolCalls[0].ID != "c1" || got.Messages[2].ToolCallID != "c1" {
		t.Errorf("tool pairing lost: %+v; restore would poison the next request", got.Messages)
	}
}

func TestChatStoreUpsertKeepsOneRecordPerChatID(t *testing.T) {
	store := newChatStore(t)
	base := context.Background()
	if err := store.SaveChat(base, chatRecord("ai-s1-a", time.Now())); err != nil {
		t.Fatalf("first save: %v", err)
	}
	updated := chatRecord("ai-s1-a", time.Now().Add(time.Hour))
	updated.Messages = append(updated.Messages, domain.AIChatMessage{Role: "user", Content: "again"})
	if err := store.SaveChat(base, updated); err != nil {
		t.Fatalf("second save: %v", err)
	}
	chats, err := store.ListChats(base)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(chats) != 1 {
		t.Fatalf("ListChats returned %d records for one chat id, want 1 (upsert, not append)", len(chats))
	}
	if len(chats[0].Messages) != 4 {
		t.Errorf("record holds %d messages, want the 4 of the newest save", len(chats[0].Messages))
	}
}

func TestChatStoreListOrdersNewestFirst(t *testing.T) {
	store := newChatStore(t)
	base := context.Background()
	old := time.Now().Add(-24 * time.Hour)
	for _, r := range []domain.AIChatRecord{chatRecord("old", old), chatRecord("new", time.Now())} {
		if err := store.SaveChat(base, r); err != nil {
			t.Fatalf("save %s: %v", r.ChatID, err)
		}
	}
	chats, err := store.ListChats(base)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(chats) != 2 || chats[0].ChatID != "new" {
		t.Errorf("list order = %+v, want newest first", chats)
	}
}

func TestChatStoreLoadUnknownChatIsTheSentinel(t *testing.T) {
	store := newChatStore(t)
	_, err := store.LoadChat(context.Background(), "ai-nope")
	if !errors.Is(err, domain.ErrAIChatNotFound) {
		t.Errorf("LoadChat unknown = %v, want domain.ErrAIChatNotFound", err)
	}
}

func TestChatStoreEmptyTranscriptIsNotRecorded(t *testing.T) {
	store := newChatStore(t)
	err := store.SaveChat(context.Background(), domain.AIChatRecord{ChatID: "ai-empty", UpdatedAt: time.Now()})
	if err != nil {
		t.Fatalf("saving an empty transcript: %v", err)
	}
	chats, err := store.ListChats(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(chats) != 0 {
		t.Errorf("history holds %d records after an empty save, want 0", len(chats))
	}
}

func TestChatStorePruneCutsStrictlyOlderAndKeepsTheBoundary(t *testing.T) {
	store := newChatStore(t)
	base := context.Background()
	cutoff := time.Now().UTC()
	if err := store.SaveChat(base, chatRecord("gone", cutoff.Add(-time.Second))); err != nil {
		t.Fatalf("save gone: %v", err)
	}
	if err := store.SaveChat(base, chatRecord("kept", cutoff)); err != nil {
		t.Fatalf("save kept: %v", err)
	}
	removed, err := store.PruneOlderThan(base, cutoff)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if removed != 1 {
		t.Errorf("prune removed %d, want 1; exactly-at-cutoff stays, strictly older goes", removed)
	}
	chats, _ := store.ListChats(base)
	if len(chats) != 1 || chats[0].ChatID != "kept" {
		t.Errorf("after prune history = %+v, want only the at-cutoff record", chats)
	}
}

func TestChatStorePruneWithZeroCutoffDeletesNothing(t *testing.T) {
	store := newChatStore(t)
	base := context.Background()
	if err := store.SaveChat(base, chatRecord("old", time.Now().Add(-1000*24*time.Hour))); err != nil {
		t.Fatalf("save: %v", err)
	}
	removed, err := store.PruneOlderThan(base, time.Time{})
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if removed != 0 {
		t.Errorf("zero-cutoff prune removed %d records; never-prune must not be reachable through the zero time", removed)
	}
}

func TestChatStoreFileIsOwnerOnlyAndCarriesNoTempLeaves(t *testing.T) {
	store := newChatStore(t)
	if err := store.SaveChat(context.Background(), chatRecord("ai-s1-a", time.Now())); err != nil {
		t.Fatalf("save: %v", err)
	}
	if runtime.GOOS == "windows" {
		// NTFS reports synthetic POSIX bits to Stat; the mode assertion below is only meaningful
		// on the platforms where Chmod sets the bits it reads back.
		t.Skip("permission bits are not representable on Windows")
	}
	info, err := os.Stat(store.filePath)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		t.Errorf("history file mode = %o, want no group/other bits (transcripts can carry remote output)", perm)
	}
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(store.filePath), "ai-chats-*.tmp"))
	if len(leftovers) != 0 {
		t.Errorf("%d temp files left behind after save: %v", len(leftovers), leftovers)
	}
}

func TestChatStoreCorruptFileSurfacesInsteadOfSilentlyEmptying(t *testing.T) {
	store := newChatStore(t)
	if err := os.WriteFile(store.filePath, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("seed corrupt file: %v", err)
	}
	_, err := store.ListChats(context.Background())
	if err == nil {
		t.Fatal("a corrupt history file read as empty; it would be overwritten and the history lost on the next save")
	}
	if err := os.WriteFile(store.filePath, []byte(`{"chats":[]}`), 0o600); err != nil {
		t.Fatalf("seed empty file: %v", err)
	}
	if chats, err := store.ListChats(context.Background()); err != nil || len(chats) != 0 {
		t.Errorf("valid empty file: chats=%v err=%v, want empty and no error", chats, err)
	}
}
