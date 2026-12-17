package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"xquakshell/internal/domain"
)

// FileAIChatHistoryStore keeps saved AI conversations in one JSON file inside the data directory,
// beside audit.db and the vault.
//
// A plain file is the product owner's explicit compromise (see the note on domain.AIChatRecord):
// the shape follows FileGitHubRepositoryStorage, with one upgrade - writes go through a temporary
// file and a rename, so a crash mid-save cannot leave a half-written transcript file behind. The
// file may contain whatever the user's remote machines printed; that is the accepted trade, and
// the retention window is its lever.
type FileAIChatHistoryStore struct {
	mu       sync.Mutex
	filePath string
}

// NewFileAIChatHistoryStore opens the store over dataDir, creating it owner-only.
func NewFileAIChatHistoryStore(dataDir string) (*FileAIChatHistoryStore, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create the chat history directory: %w", err)
	}
	return &FileAIChatHistoryStore{filePath: filepath.Join(dataDir, "ai-chats.json")}, nil
}

type aiChatFile struct {
	Chats []domain.AIChatRecord `json:"chats"`
}

// SaveChat upserts one conversation by ChatID. An empty transcript is not worth a record: the
// panel can open without ever sending, and history should show conversations, not blank slates.
func (s *FileAIChatHistoryStore) SaveChat(_ context.Context, record domain.AIChatRecord) error {
	if record.ChatID == "" {
		return errors.New("save chat history: a record needs a chat id")
	}
	if len(record.Messages) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	chats, err := s.loadLocked()
	if err != nil {
		return err
	}
	replaced := false
	for i := range chats {
		if chats[i].ChatID == record.ChatID {
			chats[i] = record
			replaced = true
			break
		}
	}
	if !replaced {
		chats = append(chats, record)
	}
	return s.saveLocked(chats)
}

// ListChats returns every saved conversation, newest first.
func (s *FileAIChatHistoryStore) ListChats(_ context.Context) ([]domain.AIChatRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	chats, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	sort.Slice(chats, func(a, b int) bool { return chats[a].UpdatedAt.After(chats[b].UpdatedAt) })
	return chats, nil
}

// LoadChat returns one conversation by id.
func (s *FileAIChatHistoryStore) LoadChat(_ context.Context, chatID string) (*domain.AIChatRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	chats, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	for i := range chats {
		if chats[i].ChatID == chatID {
			rec := chats[i]
			return &rec, nil
		}
	}
	return nil, fmt.Errorf("load chat %q: %w", chatID, domain.ErrAIChatNotFound)
}

// PruneOlderThan drops conversations last touched before cutoff. A zero cutoff deletes nothing:
// "never" is a real setting, and a caller that passes the zero time by accident must not be able
// to empty the history.
func (s *FileAIChatHistoryStore) PruneOlderThan(_ context.Context, cutoff time.Time) (int, error) {
	if cutoff.IsZero() {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	chats, err := s.loadLocked()
	if err != nil {
		return 0, err
	}
	kept := make([]domain.AIChatRecord, 0, len(chats))
	removed := 0
	for _, c := range chats {
		if c.UpdatedAt.Before(cutoff) {
			removed++
			continue
		}
		kept = append(kept, c)
	}
	if removed == 0 {
		return 0, nil
	}
	if err := s.saveLocked(kept); err != nil {
		return 0, err
	}
	return removed, nil
}

func (s *FileAIChatHistoryStore) loadLocked() ([]domain.AIChatRecord, error) {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return []domain.AIChatRecord{}, nil
		}
		return nil, fmt.Errorf("read the chat history file: %w", err)
	}
	var file aiChatFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("the chat history file is unreadable: %w", err)
	}
	if file.Chats == nil {
		file.Chats = []domain.AIChatRecord{}
	}
	return file.Chats, nil
}

// saveLocked writes through a sibling temporary file and renames over the target. Rename within a
// directory is atomic on every platform this application ships on, so a reader - including this
// process after a crash - sees either the old file or the new one, never a truncated middle.
func (s *FileAIChatHistoryStore) saveLocked(chats []domain.AIChatRecord) error {
	data, err := json.MarshalIndent(aiChatFile{Chats: chats}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the chat history: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.filePath), "ai-chats-*.tmp")
	if err != nil {
		return fmt.Errorf("open the chat history temp file: %w", err)
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set the chat history file mode: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write the chat history: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close the chat history temp file: %w", err)
	}
	if err := os.Rename(name, s.filePath); err != nil {
		return fmt.Errorf("replace the chat history file: %w", err)
	}
	return nil
}

var _ domain.AIChatHistoryStore = (*FileAIChatHistoryStore)(nil)
