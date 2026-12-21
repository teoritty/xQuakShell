package usecase

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"xquakshell/internal/domain"
)

type AuditService struct {
	repo             domain.AuditLogRepository
	settingsSvc      *SettingsService
	sessions         SessionInfoProvider
	connRepo         domain.ConnectionRepository
	sanitizers       map[string]domain.AuditInputSanitizer
	sanitizersMu     sync.Mutex
	sanitizerFactory domain.AuditInputSanitizerFactory
	trackerFactory   domain.CommandLineTrackerFactory
	lineTrackers     map[string]domain.CommandLineTracker
	lineTrackersMu   sync.Mutex

	sessionLogSecrets bool
	secretsMu         sync.RWMutex
}

type SessionInfoProvider interface {
	GetState(sessionID string) (domain.ConnectionSession, error)
}

func NewAuditService(
	repo domain.AuditLogRepository,
	settingsSvc *SettingsService,
	sessions SessionInfoProvider,
	connRepo domain.ConnectionRepository,
	trackerFactory domain.CommandLineTrackerFactory,
	sanitizerFactory domain.AuditInputSanitizerFactory,
) *AuditService {
	return &AuditService{
		repo:             repo,
		settingsSvc:      settingsSvc,
		sessions:         sessions,
		connRepo:         connRepo,
		sanitizers:       make(map[string]domain.AuditInputSanitizer),
		trackerFactory:   trackerFactory,
		lineTrackers:     make(map[string]domain.CommandLineTracker),
		sanitizerFactory: sanitizerFactory,
	}
}

func (s *AuditService) auditSettings() domain.AuditLogSettings {
	if s.settingsSvc == nil {
		return domain.DefaultAuditLogSettings()
	}
	settings, err := s.settingsSvc.GetSettings()
	if err != nil {
		return domain.DefaultAuditLogSettings()
	}
	return settings.AuditLog
}

func (s *AuditService) IsEnabled() bool {
	return s.auditSettings().Enabled
}

func (s *AuditService) SessionLogSecretsEnabled() bool {
	s.secretsMu.RLock()
	defer s.secretsMu.RUnlock()
	return s.sessionLogSecrets
}

func (s *AuditService) EnableSessionSecretLogging() {
	s.secretsMu.Lock()
	s.sessionLogSecrets = true
	s.secretsMu.Unlock()
}

func (s *AuditService) DisableSessionSecretLogging() {
	s.secretsMu.Lock()
	s.sessionLogSecrets = false
	s.secretsMu.Unlock()
}

func (s *AuditService) OnVaultLocked() {
	s.DisableSessionSecretLogging()
}

func (s *AuditService) getSanitizer(sessionID string) domain.AuditInputSanitizer {
	if s.sanitizerFactory == nil {
		return nil
	}
	s.sanitizersMu.Lock()
	defer s.sanitizersMu.Unlock()
	san, ok := s.sanitizers[sessionID]
	if !ok {
		san = s.sanitizerFactory()
		s.sanitizers[sessionID] = san
	}
	return san
}

func (s *AuditService) FeedOutput(sessionID, output string) {
	if san := s.getSanitizer(sessionID); san != nil {
		san.FeedOutput(output)
	}
}

func (s *AuditService) RemoveSession(sessionID string) {
	s.sanitizersMu.Lock()
	delete(s.sanitizers, sessionID)
	s.sanitizersMu.Unlock()

	s.lineTrackersMu.Lock()
	delete(s.lineTrackers, sessionID)
	s.lineTrackersMu.Unlock()
}

func (s *AuditService) ResolveCommandLine(sessionID, data, commandLine string) (string, bool) {
	if commandLine != "" {
		if tracker := s.getLineTracker(sessionID); tracker != nil {
			_, _ = tracker.Feed(data)
		}
		return commandLine, true
	}
	tracker := s.getLineTracker(sessionID)
	submitted, ok := tracker.Feed(data)
	if !ok || submitted == "" {
		return "", false
	}
	return submitted, true
}

func (s *AuditService) getLineTracker(sessionID string) domain.CommandLineTracker {
	if s.trackerFactory == nil {
		return nil
	}
	s.lineTrackersMu.Lock()
	defer s.lineTrackersMu.Unlock()
	tracker, ok := s.lineTrackers[sessionID]
	if !ok {
		tracker = s.trackerFactory()
		s.lineTrackers[sessionID] = tracker
	}
	return tracker
}

func (s *AuditService) RecordCommand(ctx context.Context, sessionID, line string) error {
	if s.repo == nil {
		return nil
	}
	line = trimCommandLine(line)
	if line == "" {
		return nil
	}
	if !s.IsEnabled() {
		return nil
	}

	settings := s.auditSettings()
	sanitizer := s.getSanitizer(sessionID)

	input := line
	redacted := false
	if !s.SessionLogSecretsEnabled() && sanitizer != nil {
		input, redacted = sanitizer.SanitizeInput(line)
	}

	info, err := s.sessions.GetState(sessionID)
	if err != nil {
		return err
	}

	conn, _ := s.connRepo.GetByID(ctx, info.ConnectionID)
	username := ""
	connectionName := ""
	host := ""
	if conn != nil {
		if settings.ShowUsername {
			username = conn.EffectiveUsername()
		}
		if settings.ShowConnection {
			connectionName = conn.Name
			h := conn.EffectiveHost()
			p := conn.EffectivePort(nil)
			if h != "" {
				if p > 0 {
					host = domain.HostPort(h, p)
				} else {
					host = h
				}
			}
		}
	}

	entry := domain.AuditEntry{
		Timestamp:      time.Now(),
		Category:       domain.AuditCategoryCommand,
		SessionID:      sessionID,
		ConnectionID:   info.ConnectionID,
		ConnectionName: connectionName,
		Host:           host,
		Username:       username,
		Input:          input,
		Redacted:       redacted,
	}
	if err := s.repo.Append(ctx, entry); err != nil {
		slog.Error("audit append failed", "err", err)
		return domain.ErrAuditLogWrite
	}
	// Debug "chirp" so command activity is visible in the debug log. The input
	// is already secret-sanitized above (same value persisted to the audit DB).
	slog.Debug("command recorded", "component", "audit", "sessionId", sessionID, "redacted", redacted, "command", input)
	return s.EnforceRetention(ctx)
}

// RecordAIOp writes one operations-broker decision into the same log the typed commands go to, so an
// incident review reads the agent's action next to the human's in one timeline. The category is what
// keeps them separable in the audit view; the shape of the line is the same key=value form the
// plugin security events use, so one reader parses both.
func (s *AuditService) RecordAIOp(ctx context.Context, op domain.AIOpAudit) error {
	if s.repo == nil || !s.IsEnabled() {
		return nil
	}
	// A tool argument is model-authored text describing work done on someone else's machine, so it
	// gets the same secret treatment as a command typed at a terminal: the per-session sanitizer
	// knows what a prompted password looked like in that session's output, and the caller opted into
	// session secret logging or did not.
	detail := op.Detail
	redacted := false
	if op.SessionID != "" && !s.SessionLogSecretsEnabled() {
		if san := s.getSanitizer(op.SessionID); san != nil {
			detail, redacted = san.SanitizeInput(detail)
		}
	}
	entry := domain.AuditEntry{
		Timestamp:      time.Now(),
		Category:       domain.AuditCategoryAI,
		SessionID:      op.SessionID,
		ConnectionID:   op.ConnectionID,
		Input:          formatAIOpAuditLine(op, detail),
		Redacted:       redacted,
	}
	if err := s.repo.Append(ctx, entry); err != nil {
		slog.Error("audit append failed", "err", err)
		return domain.ErrAuditLogWrite
	}
	return s.EnforceRetention(ctx)
}

// formatAIOpAuditLine names the fields an investigation filters on: who asked, what was asked for,
// how it was classified, what the policy decided and whether it went ahead.
//
// Only the tool name and the detail go through safeAuditValue, and those are exactly the two that
// did not originate in this process: the tool name arrives from the model, and the detail carries
// whatever a remote host or a refused dialog said. Both are therefore able to arrive carrying a
// space or an '=', which in an unfiltered line would be a second field - including a second result=.
func formatAIOpAuditLine(op domain.AIOpAudit, detail string) string {
	result := "allowed"
	if op.Denied {
		result = "denied"
	}
	line := "[ai] door=" + string(op.Origin.Door) +
		" tool=" + safeAuditValue(op.Tool) +
		" class=" + string(op.Class) +
		" verdict=" + string(op.Verdict) +
		" result=" + result
	if op.SessionID != "" {
		line += " session=" + op.SessionID
	}
	if op.ConnectionID != "" {
		line += " connection=" + op.ConnectionID
	}
	if detail != "" {
		line += " detail=" + safeAuditValue(detail)
	}
	return line
}

func (s *AuditService) Search(ctx context.Context, query string, filter domain.AuditSearchFilter) ([]domain.AuditEntry, error) {
	if s.repo == nil {
		return nil, fmt.Errorf("audit log not available")
	}
	return s.repo.Search(ctx, query, filter)
}

func (s *AuditService) DeleteByID(ctx context.Context, id int64) error {
	if s.repo == nil {
		return fmt.Errorf("audit log not available")
	}
	return s.repo.DeleteByID(ctx, id)
}

func (s *AuditService) ClearAll(ctx context.Context, category string) error {
	if s.repo == nil {
		return fmt.Errorf("audit log not available")
	}
	return s.repo.ClearAll(ctx, category)
}

func (s *AuditService) Close() {
	if s.repo != nil {
		s.repo.Close()
	}
}

func trimCommandLine(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}
	return s
}

func (s *AuditService) EnforceRetention(ctx context.Context) error {
	if s.repo == nil || !s.IsEnabled() {
		return nil
	}
	settings := s.auditSettings()
	switch settings.RetentionMode {
	case domain.AuditRetentionByCount:
		if settings.RetentionCount <= 0 {
			return nil
		}
		return s.repo.TrimToCount(ctx, settings.RetentionCount)
	default:
		if settings.RetentionDays <= 0 {
			return nil
		}
		cutoff := time.Now().Add(-time.Duration(settings.RetentionDays) * 24 * time.Hour)
		return s.repo.PurgeOlderThan(ctx, cutoff)
	}
}
