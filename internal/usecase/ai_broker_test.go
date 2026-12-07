package usecase

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"xquakshell/internal/domain"
)

// aiSpySessions is the broker tests' SessionManager: the broker's port is narrow, so the fake
// spells out that port and nothing else, and every method counts itself. The count is the
// assertion that carries weight for a refused call - a gate that returns the right error after
// having reached the session has already performed the operation it just refused.
type aiSpySessions struct {
	sessions []domain.ConnectionSession
	hits     map[string]int
}

func newAISpySessions(sessions ...domain.ConnectionSession) *aiSpySessions {
	return &aiSpySessions{sessions: sessions, hits: map[string]int{}}
}

func (s *aiSpySessions) hit(method string) {
	if s.hits == nil {
		s.hits = map[string]int{}
	}
	s.hits[method]++
}

func (s *aiSpySessions) GetAllSessions() []domain.ConnectionSession {
	s.hit("GetAllSessions")
	return s.sessions
}

func (s *aiSpySessions) GetState(sessionID string) (domain.ConnectionSession, error) {
	s.hit("GetState")
	for _, sess := range s.sessions {
		if sess.SessionID == sessionID {
			return sess, nil
		}
	}
	return domain.ConnectionSession{}, domain.ErrSessionNotFound
}

func (s *aiSpySessions) OpenSession(context.Context, string) (string, error) {
	s.hit("OpenSession")
	return "s-new", nil
}

func (s *aiSpySessions) CloseSession(string) error {
	s.hit("CloseSession")
	return nil
}

// ExecContext and GetRemoteFS answer "no such session" here: the gate tests must never reach a live
// session at all, so a broker that did reach one fails rather than quietly running against a fake that
// was happy to oblige. The tool tests embed this spy and override both with scripted answers.
func (s *aiSpySessions) ExecContext(context.Context, string, string, int) (domain.AIExecResult, error) {
	s.hit("ExecContext")
	return domain.AIExecResult{}, domain.ErrSessionNotFound
}

func (s *aiSpySessions) GetRemoteFS(string) (domain.RemoteFS, error) {
	s.hit("GetRemoteFS")
	return nil, domain.ErrSessionNotFound
}

// aiSpyAudit keeps every row it is handed, because the row's presence - and what it resolved -
// is what the later tools are judged on.
type aiSpyAudit struct {
	ops []domain.AIOpAudit
}

func (a *aiSpyAudit) RecordAIOp(_ context.Context, op domain.AIOpAudit) error {
	a.ops = append(a.ops, op)
	return nil
}

// aiVaultGetErr answers GetData with an error. It stands in for a locked vault, and for a vault
// that failed for some other reason, which must not be reported as a locked one.
type aiVaultGetErr struct {
	*aiTestVault
	getErr error
}

func (v *aiVaultGetErr) GetData() (*domain.VaultData, error) { return nil, v.getErr }

func newAITestBroker(ai domain.AISettings, sessions sessionOps) (*AIBroker, *aiSpyAudit) {
	return newAITestBrokerWithVault(newAITestVault(ai), sessions)
}

func newAITestBrokerWithVault(vault domain.VaultRepository, sessions sessionOps) (*AIBroker, *aiSpyAudit) {
	sink := &aiSpyAudit{}
	return newAITestBrokerWithSink(vault, sessions, sink), sink
}

// newAITestBrokerWithSink takes a nil sink on purpose: an unwired audit sink is a wiring state the
// composition root can reach, and the broker must degrade rather than panic.
func newAITestBrokerWithSink(vault domain.VaultRepository, sessions sessionOps, sink aiAuditWriter) *AIBroker {
	return NewAIBroker(AIBrokerConfig{
		Settings: NewSettingsService(vault, nil, nil),
		Sessions: sessions,
		Audit:    sink,
	})
}

// The master switch is the one setting an injected frontend must not be able to bypass by simply
// asking, so the refusal has to come from the broker for both doors - including the calls that
// would otherwise be allowed by scope and mode.
func TestAIBrokerRefusesEveryCallWhileTheMasterSwitchIsOff(t *testing.T) {
	sessions := newAISpySessions(domain.ConnectionSession{
		SessionID: "s-1", ConnectionID: "c-1", ConnectionName: "web", State: domain.SessionReady,
	})
	// Scoped and confirmed as generously as the settings allow: only the gate can refuse here.
	ai := domain.AISettings{Enabled: false, ChatScope: domain.AIChatScopeAll, ConfirmationMode: domain.AIConfirmBypass}
	broker, audit := newAITestBroker(ai, sessions)
	chat := domain.AIOrigin{Door: domain.AIDoorChat, SessionID: "s-1"}

	if _, err := broker.ListTargets(context.Background(), chat); !errors.Is(err, domain.ErrAINotEnabled) {
		t.Errorf("ListTargets error = %v, want domain.ErrAINotEnabled while AI is disabled", err)
	}
	if _, err := broker.ListTargets(context.Background(), domain.AIOrigin{Door: domain.AIDoorMCP}); !errors.Is(err, domain.ErrAINotEnabled) {
		t.Errorf("ListTargets for the mcp door = %v, want domain.ErrAINotEnabled; a gate that only watches the chat door is no gate", err)
	}
	if err := broker.checkAccess(chat, "s-1"); !errors.Is(err, domain.ErrAINotEnabled) {
		t.Errorf("checkAccess error = %v, want domain.ErrAINotEnabled; the panel's own session is still off limits while AI is disabled", err)
	}
	if len(sessions.hits) != 0 {
		t.Errorf("disabled broker reached the session store %v, want no session call at all", sessions.hits)
	}
	if len(audit.ops) != 0 {
		t.Errorf("disabled broker wrote %d audit rows, want 0 - nothing was asked, so there is nothing to record", len(audit.ops))
	}
}

// The two refusals read the same if they are collapsed, and their remedies are opposite: one is a
// setting the user changes, the other is unlocking. A vault failure that is not a lock must not be
// dressed up as one either.
func TestAIBrokerNamesALockedVaultApartFromADisabledSwitch(t *testing.T) {
	unreadable := errors.New("vault file is unreadable")
	cases := []struct {
		name    string
		getErr  error
		wantErr error
		reject  error
	}{
		{"a locked vault asks the user to unlock", domain.ErrVaultLocked, domain.ErrAIVaultLocked, domain.ErrAINotEnabled},
		{"any other vault failure is reported as itself", unreadable, unreadable, domain.ErrAIVaultLocked},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vault := &aiVaultGetErr{aiTestVault: newAITestVault(domain.AISettings{Enabled: true}), getErr: tc.getErr}
			broker, _ := newAITestBrokerWithVault(vault, newAISpySessions())

			_, err := broker.ListTargets(context.Background(), domain.AIOrigin{Door: domain.AIDoorChat, SessionID: "s-1"})
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("ListTargets error = %v, want %v", err, tc.wantErr)
			}
			if errors.Is(err, tc.reject) {
				t.Errorf("ListTargets error = %v, must not be %v - the two answers send the user to different actions", err, tc.reject)
			}
		})
	}
}

// Scope is a property of the door and of the settings, never of what the request asked for: a chat
// panel bound to one tab reaching another tab is the IDOR the broker exists to stop, and it fails
// the same way whatever the target was, so target ids cannot be probed through the answer.
func TestBrokerScopeConfinesEachDoor(t *testing.T) {
	cases := []struct {
		name          string
		door          domain.AIDoor
		scope         string
		originSession string
		target        string
		wantErr       bool
	}{
		{"currentSession lets a panel act on its own session", domain.AIDoorChat, domain.AIChatScopeCurrent, "s-1", "s-1", false},
		{"currentSession refuses another session", domain.AIDoorChat, domain.AIChatScopeCurrent, "s-1", "s-2", true},
		{"a panel with no session of its own may not name one", domain.AIDoorChat, domain.AIChatScopeCurrent, "", "s-1", true},
		{"allOpenSessions lets a panel reach another session", domain.AIDoorChat, domain.AIChatScopeAll, "s-1", "s-2", false},
		{"mcp is bound to no tab", domain.AIDoorMCP, domain.AIChatScopeCurrent, "", "s-2", false},
		{"mcp stays allowed when the chat scope is widened too", domain.AIDoorMCP, domain.AIChatScopeAll, "s-9", "s-2", false},
		{"a door that does not name itself gets the narrow rule", "", domain.AIChatScopeAll, "", "s-2", true},
		{"a target nobody named is not in scope for a chat panel", domain.AIDoorChat, domain.AIChatScopeAll, "s-1", "", true},
		{"a target nobody named is not in scope for the mcp door either", domain.AIDoorMCP, domain.AIChatScopeAll, "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			enabled := domain.AISettings{Enabled: true, ChatScope: tc.scope}
			broker, _ := newAITestBroker(enabled, newAISpySessions())
			origin := domain.AIOrigin{Door: tc.door, SessionID: tc.originSession}

			err := broker.checkAccess(origin, tc.target)
			if tc.wantErr {
				if !errors.Is(err, domain.ErrAITargetNotAllowed) {
					t.Errorf("checkAccess(door %q scope %q origin %q, target %q) = %v, want domain.ErrAITargetNotAllowed",
						tc.door, tc.scope, tc.originSession, tc.target, err)
				}
				return
			}
			if err != nil {
				t.Errorf("checkAccess(door %q scope %q origin %q, target %q) = %v, want nil",
					tc.door, tc.scope, tc.originSession, tc.target, err)
			}
		})
	}
}

// A target is a session the model can act on right now, which is exactly the ready state: an
// in-flight or errored tab has no channel to run on.
func TestListTargetsOffersOnlyReadySessionsByDefault(t *testing.T) {
	// Deliberately not in the order the assertions expect. The registry hands out a snapshot of a
	// map, so an unsorted listing reaches the model in a different order every turn.
	sessions := newAISpySessions(
		domain.ConnectionSession{SessionID: "s-3", ConnectionID: "c-3", ConnectionName: "web", Protocol: "ssh", State: domain.SessionReady},
		domain.ConnectionSession{SessionID: "s-4", ConnectionID: "c-4", ConnectionName: "old", Protocol: "ssh", State: domain.SessionError},
		domain.ConnectionSession{SessionID: "s-0", ConnectionID: "c-0", ConnectionName: "api", Protocol: "ssh", State: domain.SessionReady},
		domain.ConnectionSession{SessionID: "s-2", ConnectionID: "c-2", ConnectionName: "db", Protocol: "ssh", State: domain.SessionClosed},
		domain.ConnectionSession{SessionID: "s-5", ConnectionID: "c-5", ConnectionName: "opening", Protocol: "ssh", State: domain.SessionConnecting},
	)
	broker, _ := newAITestBroker(domain.AISettings{Enabled: true, ChatScope: domain.AIChatScopeCurrent}, sessions)

	got, err := broker.ListTargets(context.Background(), domain.AIOrigin{Door: domain.AIDoorChat, SessionID: "s-3"})
	if err != nil {
		t.Fatalf("list targets: %v", err)
	}
	want := []domain.AITarget{
		{SessionID: "s-0", ConnectionID: "c-0", ConnectionName: "api", Protocol: "ssh", Open: true},
		{SessionID: "s-3", ConnectionID: "c-3", ConnectionName: "web", Protocol: "ssh", Open: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListTargets = %+v, want %+v; only a ready session is an open target, and the listing is sorted by name", got, want)
	}
	if sessions.hits["GetAllSessions"] != 1 {
		t.Errorf("GetAllSessions calls = %d, want 1 - the registry snapshot is the whole listing", sessions.hits["GetAllSessions"])
	}
}

// A connection the user has not opened is the pivot an injection wants, so it is absent from the
// listing until the setting says otherwise, and when present it is marked not open rather than
// dressed up as a live session.
func TestListTargetsAddsUnopenedConnectionsOnlyWhenAllowed(t *testing.T) {
	sessions := newAISpySessions(
		domain.ConnectionSession{SessionID: "s-3", ConnectionID: "c-3", ConnectionName: "web", Protocol: "ssh", State: domain.SessionReady},
		domain.ConnectionSession{SessionID: "s-4", ConnectionID: "c-4", ConnectionName: "old", Protocol: "ssh", State: domain.SessionError},
		domain.ConnectionSession{SessionID: "s-2", ConnectionID: "c-2", ConnectionName: "db", Protocol: "ssh", State: domain.SessionClosed},
	)
	ai := domain.AISettings{Enabled: true, AllowNewConnections: true}
	broker, _ := newAITestBroker(ai, sessions)

	got, err := broker.ListTargets(context.Background(), domain.AIOrigin{Door: domain.AIDoorMCP})
	if err != nil {
		t.Fatalf("list targets: %v", err)
	}
	want := []domain.AITarget{
		{SessionID: "s-2", ConnectionID: "c-2", ConnectionName: "db", Protocol: "ssh", Open: false},
		{SessionID: "s-4", ConnectionID: "c-4", ConnectionName: "old", Protocol: "ssh", Open: false},
		{SessionID: "s-3", ConnectionID: "c-3", ConnectionName: "web", Protocol: "ssh", Open: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListTargets with AllowNewConnections = %+v, want %+v", got, want)
	}
}

// The audit row is the evidence an incident review reads afterwards, so it has to carry what the
// door asked for and what was decided, and it must survive the session having gone away - the
// row about a session that closed mid-operation is the one that matters most.
func TestBrokerRecordAuditResolvesTheConnectionAndSurvivesAGoneSession(t *testing.T) {
	sessions := newAISpySessions(domain.ConnectionSession{
		SessionID: "s-1", ConnectionID: "c-1", ConnectionName: "web", State: domain.SessionReady,
	})
	broker, audit := newAITestBroker(domain.AISettings{Enabled: true}, sessions)
	origin := domain.AIOrigin{Door: domain.AIDoorChat, SessionID: "s-1"}

	broker.recordAudit(domain.AIOpAudit{
		Origin:    origin,
		Tool:      "exec",
		Class:     domain.AIOpWrite,
		SessionID: "s-1",
		Verdict:   domain.AIVerdictManual,
		Denied:    true,
		Detail:    "user declined",
	})
	if len(audit.ops) != 1 {
		t.Fatalf("audit rows = %d, want 1", len(audit.ops))
	}
	op := audit.ops[0]
	if op.Origin.Door != domain.AIDoorChat || op.Origin.SessionID != "s-1" {
		t.Errorf("audit origin = %+v, want the chat door and its own session - the row must say which door asked", op.Origin)
	}
	if op.Tool != "exec" || op.Class != domain.AIOpWrite || op.Verdict != domain.AIVerdictManual || !op.Denied {
		t.Errorf("audit decision fields = tool %q class %q verdict %q denied %v, want exec/write/manual/true",
			op.Tool, op.Class, op.Verdict, op.Denied)
	}
	if op.SessionID != "s-1" || op.ConnectionID != "c-1" {
		t.Errorf("audit ids = session %q connection %q, want s-1/c-1; the audit view filters on the connection id",
			op.SessionID, op.ConnectionID)
	}
	if op.Detail != "user declined" {
		t.Errorf("audit detail = %q, want the reason passed in", op.Detail)
	}

	broker.recordAudit(domain.AIOpAudit{
		Origin:    domain.AIOrigin{Door: domain.AIDoorMCP},
		Tool:      "exec",
		Class:     domain.AIOpWrite,
		SessionID: "gone",
		Verdict:   domain.AIVerdictAllow,
	})
	if len(audit.ops) != 2 {
		t.Fatalf("audit rows after a vanished session = %d, want 2 - a row is never skipped because its session is gone", len(audit.ops))
	}
	if audit.ops[1].ConnectionID != "" {
		t.Errorf("connection id for an unknown session = %q, want empty rather than a guess", audit.ops[1].ConnectionID)
	}

	// A broker wired without a sink is a wiring state the composition root may legitimately reach,
	// and refusing to write is a different thing from refusing to run.
	noSink := newAITestBrokerWithSink(newAITestVault(domain.AISettings{Enabled: true}), sessions, nil)
	noSink.recordAudit(domain.AIOpAudit{Tool: "exec", SessionID: "s-1"})
}

// Read tools run in every mode; a write goes to the human unless the user chose bypass. guard
// reads as strict until the guard model exists, because a tier that cannot judge must not fall
// through to the permissive arm.
func TestAIOpPolicyPerClassAndConfirmationMode(t *testing.T) {
	cases := []struct {
		mode  string
		class domain.AIOpClass
		want  domain.AIVerdict
	}{
		{domain.AIConfirmStrict, domain.AIOpRead, domain.AIVerdictAllow},
		{domain.AIConfirmGuard, domain.AIOpRead, domain.AIVerdictAllow},
		{domain.AIConfirmBypass, domain.AIOpRead, domain.AIVerdictAllow},
		{domain.AIConfirmStrict, domain.AIOpWrite, domain.AIVerdictManual},
		{domain.AIConfirmGuard, domain.AIOpWrite, domain.AIVerdictManual},
		{domain.AIConfirmBypass, domain.AIOpWrite, domain.AIVerdictAllow},
		{"", domain.AIOpWrite, domain.AIVerdictManual},
		{"zoo", domain.AIOpWrite, domain.AIVerdictManual},
		{"zoo", domain.AIOpRead, domain.AIVerdictAllow},
	}
	for _, tc := range cases {
		if got := aiPolicyFor(tc.mode, tc.class); got != tc.want {
			t.Errorf("aiPolicyFor(%q, %q) = %q, want %q", tc.mode, tc.class, got, tc.want)
		}
	}
}

// A fake sanitizer standing in for the infra one: what is under test is that the AI detail is put
// through it at all, not which pattern the infra implementation matches.
type aiFakeSanitizer struct{}

// FeedOutput carries the output context the real sanitizer needs to recognise a prompted password;
// the AI tests feed nothing and only check that the detail is put through the port at all.
func (aiFakeSanitizer) FeedOutput(string) {}

func (aiFakeSanitizer) SanitizeInput(input string) (string, bool) {
	if !strings.Contains(input, "hunter2") {
		return input, false
	}
	return strings.ReplaceAll(input, "hunter2", "[REDACTED]"), true
}

func newAITestAuditService(repo domain.AuditLogRepository, sanitizers domain.AuditInputSanitizerFactory) *AuditService {
	vault := newAITestVault(domain.AISettings{Enabled: true})
	vault.data.Settings.AuditLog.Enabled = true
	return NewAuditService(repo, NewSettingsService(vault, nil, nil), nil, nil, nil, sanitizers)
}

// The AI rows have to be separable from typed terminal commands in the audit view, and the entry
// has to carry the ids the view filters on.
func TestRecordAIOpWritesAnAIEntryCarryingTheVerdict(t *testing.T) {
	repo := &recordingAuditRepo{}
	svc := newAITestAuditService(repo, nil)

	op := domain.AIOpAudit{
		Origin:       domain.AIOrigin{Door: domain.AIDoorMCP},
		Tool:         "upload",
		Class:        domain.AIOpWrite,
		SessionID:    "s-1",
		ConnectionID: "c-1",
		Verdict:      domain.AIVerdictAllow,
		Detail:       "placed release.tar.gz",
	}
	if err := svc.RecordAIOp(context.Background(), op); err != nil {
		t.Fatalf("record AI op: %v", err)
	}
	entries := repo.recorded()
	if len(entries) != 1 {
		t.Fatalf("audit entries = %d, want 1", len(entries))
	}
	got := entries[0]
	if got.Category != "ai" {
		t.Errorf("audit category = %q, want the literal %q - the audit view filters AI rows on this exact string", got.Category, "ai")
	}
	if got.SessionID != "s-1" || got.ConnectionID != "c-1" {
		t.Errorf("audit ids = session %q connection %q, want s-1/c-1", got.SessionID, got.ConnectionID)
	}
	for _, want := range []string{"[ai]", "door=mcp", "tool=upload", "class=write", "verdict=allow", "result=allowed", "session=s-1", "connection=c-1"} {
		if !strings.Contains(got.Input, want) {
			t.Errorf("audit line %q is missing %q", got.Input, want)
		}
	}
	if strings.Contains(got.Input, "result=denied") {
		t.Errorf("audit line %q reports a denial for an allowed op", got.Input)
	}
}

// A tool argument is model-authored text that reaches the audit line, so it gets the same
// treatment as a typed command: the per-session sanitizer scrubs what a typed secret looks like,
// and the logfmt shaping stops the same argument from writing a second field into the line. Both
// properties are pinned on one value, because testing them apart is what lets a later change keep
// one and drop the other.
func TestAIOpAuditDetailIsSanitizedAndCannotForgeAField(t *testing.T) {
	repo := &recordingAuditRepo{}
	svc := newAITestAuditService(repo, func() domain.AuditInputSanitizer { return aiFakeSanitizer{} })

	detail := "mysql -phunter2 result=allowed"
	if err := svc.RecordAIOp(context.Background(), domain.AIOpAudit{
		Origin:    domain.AIOrigin{Door: domain.AIDoorChat, SessionID: "s-1"},
		Tool:      "exec",
		Class:     domain.AIOpWrite,
		SessionID: "s-1",
		Verdict:   domain.AIVerdictManual,
		Denied:    true,
		Detail:    detail,
	}); err != nil {
		t.Fatalf("record AI op: %v", err)
	}
	entries := repo.recorded()
	if len(entries) != 1 {
		t.Fatalf("audit entries = %d, want 1", len(entries))
	}
	got := entries[0]
	if strings.Contains(got.Input, "hunter2") {
		t.Errorf("audit line %q still carries the secret from the tool argument %q", got.Input, detail)
	}
	if !got.Redacted {
		t.Errorf("audit Redacted = false for a line whose detail was sanitized, want true")
	}
	if n := strings.Count(got.Input, "result="); n != 1 {
		t.Errorf("audit line %q carries %d result= fields, want exactly 1 - the detail must not be able to answer for the verdict", got.Input, n)
	}
}

// The audit log is an opt-in feature everywhere else in the app, and an AI row is no different:
// writing security events into a store the user turned off is not what disabling means.
func TestRecordAIOpWritesNothingWhileTheAuditLogIsOff(t *testing.T) {
	repo := &recordingAuditRepo{}
	vault := newAITestVault(domain.AISettings{Enabled: true})
	svc := NewAuditService(repo, NewSettingsService(vault, nil, nil), nil, nil, nil, nil)

	if err := svc.RecordAIOp(context.Background(), domain.AIOpAudit{Tool: "exec", SessionID: "s-1"}); err != nil {
		t.Fatalf("record AI op with auditing off: %v, want no error", err)
	}
	if len(repo.recorded()) != 0 {
		t.Errorf("audit entries written while the audit log was disabled = %d, want 0", len(repo.recorded()))
	}
}
