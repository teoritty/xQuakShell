package usecase

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"xquakshell/internal/domain"
)

// aiWriteSessions is the write-tool tests' SessionManager: the read and exec answers are scripted and
// every call records what it was given, because for a refused call the assertion that carries weight
// is that the session was never reached at all.
type aiWriteSessions struct {
	*aiSpySessions
	fs        domain.RemoteFS
	execRes   domain.AIExecResult
	execErr   error
	execCmd   string
	execLimit int
	execCalls int
}

func (s *aiWriteSessions) ExecContext(_ context.Context, _, cmd string, maxOutput int) (domain.AIExecResult, error) {
	s.hit("ExecContext")
	s.execCalls++
	s.execCmd, s.execLimit = cmd, maxOutput
	return s.execRes, s.execErr
}

func (s *aiWriteSessions) GetRemoteFS(string) (domain.RemoteFS, error) {
	s.hit("GetRemoteFS")
	if s.fs == nil {
		return nil, domain.ErrSessionNotFound
	}
	return s.fs, nil
}

// aiSpyRemoteFS stands in for the SFTP channel. Only the two methods the read tools can reach are
// real; the embedded port makes any other call a nil-pointer failure, which is the assertion that the
// broker did not reach past the two it is allowed.
type aiSpyRemoteFS struct {
	domain.RemoteFS
	nodes     []domain.RemoteNode
	data      []byte
	err       error
	listPath  string
	readPath  string
	readLimit int64
	calls     int
}

func (f *aiSpyRemoteFS) List(_ context.Context, path string) ([]domain.RemoteNode, error) {
	f.calls++
	f.listPath = path
	return f.nodes, f.err
}

func (f *aiSpyRemoteFS) ReadSmallFile(_ context.Context, path string, maxBytes int64) ([]byte, error) {
	f.calls++
	f.readPath, f.readLimit = path, maxBytes
	return f.data, f.err
}

// aiSpyTransfers records the one entry point each tool may use, including the local directory the
// broker chose for a download: which directory a model's download landed in is the fact a user
// checks afterwards, and the model never chose it.
type aiSpyTransfers struct {
	uploadCalls   int
	downloadCalls int
	uploadSession string
	uploadLocal   string
	uploadRemote  string
	downloadDir   string
	downloadPath  string
	uploadErr     error
	downloadErr   error
}

func (tr *aiSpyTransfers) Upload(_ context.Context, sessionID, localPath, remotePath string, _ TransferProgressFunc) error {
	tr.uploadCalls++
	tr.uploadSession, tr.uploadLocal, tr.uploadRemote = sessionID, localPath, remotePath
	return tr.uploadErr
}

func (tr *aiSpyTransfers) Download(_ context.Context, _ string, remotePath, localDir string, _ TransferProgressFunc) error {
	tr.downloadCalls++
	tr.downloadDir, tr.downloadPath = localDir, remotePath
	return tr.downloadErr
}

// aiWriteHarness is a broker with every part it needs wired, so a test states only the policy and the
// user's answer. The origin it hands out stands on a real temporary directory: a local-path tool with
// no root of its own has nothing legitimate to write into, and a test that passed an empty root would
// be asserting behaviour the root check is going to refuse.
type aiWriteHarness struct {
	broker      *AIBroker
	settings    *SettingsService
	sessions    *aiWriteSessions
	fs          *aiSpyRemoteFS
	transfers   *aiSpyTransfers
	audit       *aiSpyAudit
	ui          *aiSpyConfirmUI
	confirm     *AIConfirmPrompts
	hosts       *aiSpyKnownHosts
	peer        *aiSpyPeerTrust
	connections *aiSpyConnections
	staging     *aiSpyStaging
	vault       *aiTestVault
	root        string
	dataDir     string
}

func newAIWriteHarness(t *testing.T, mode string) *aiWriteHarness {
	t.Helper()
	h := &aiWriteHarness{
		fs:        &aiSpyRemoteFS{nodes: []domain.RemoteNode{{Path: "/srv/app.log", Name: "app.log"}}},
		transfers: &aiSpyTransfers{},
		audit:     &aiSpyAudit{},
		ui:        &aiSpyConfirmUI{},
		confirm:   &AIConfirmPrompts{Timeout: 5 * time.Second},
		// Port 22 is stored and looked up as the bare host (infra/ssh normalizeHostPort), so the
		// fake store keys it that way - keying it "host:22" is the spelling bug this harness used
		// to hide.
		hosts: &aiSpyKnownHosts{known: map[string]bool{"db.example.com": true}},
		// The connector-protocol half of the identity gate, keyed by host: the RDP-class
		// connections in the tests below get their trust row here, not in hosts.
		peer:        &aiSpyPeerTrust{trusted: map[string]bool{}},
		connections: &aiSpyConnections{conns: map[string]*domain.Connection{"c-9": openableConnection()}},
		staging:     &aiSpyStaging{},
		root:        t.TempDir(),
		dataDir:     t.TempDir(),
	}
	h.sessions = &aiWriteSessions{
		aiSpySessions: newAISpySessions(domain.ConnectionSession{
			SessionID: "s-1", ConnectionID: "c-1", ConnectionName: "web-01", State: domain.SessionReady,
		}),
		fs: h.fs,
	}
	// The MCP root is on here because the harness is the wired state: a test that wants it off says so
	// itself, and a test that wants the root check to bite has a root to bite against.
	h.vault = newAITestVault(domain.AISettings{
		Enabled: true, ConfirmationMode: mode, ChatScope: domain.AIChatScopeAll, MCPRootEnabled: true,
	})
	h.settings = NewSettingsService(h.vault, nil, nil)
	h.broker = h.build(h.confirm, h.ui)
	return h
}

// build produces a broker with the confirmation path chosen by the test, including the unwired one:
// a broker whose dialog is missing is a wiring state the composition root can reach, and the tools
// have to refuse rather than run unconfirmed.
func (h *aiWriteHarness) build(confirm *AIConfirmPrompts, ui AIConfirmUI) *AIBroker {
	cfg := AIBrokerConfig{
		Settings:    h.settings,
		Sessions:    h.sessions,
		Audit:       h.audit,
		Transfers:   h.transfers,
		Confirm:     confirm,
		ConfirmUI:   ui,
		KnownHosts:  h.hosts,
		Connections: h.connections,
		Staging:     h.staging,
		DataDir:     h.dataDir,
	}
	// The same typed-nil discipline as the composition root: a nil spy in the interface field would
	// pass the broker's presence check and panic, and the unwired state is a case tests assert.
	if h.peer != nil {
		cfg.PeerTrust = h.peer
	}
	return NewAIBroker(cfg)
}

// addConnectorSession puts a live RDP session in front of the broker: a desktop tab with no shell
// and no SFTP behind it, which is what the connector tools must refuse honestly.
func (h *aiWriteHarness) addConnectorSession() {
	h.sessions.sessions = append(h.sessions.sessions, domain.ConnectionSession{
		SessionID: "s-rdp", ConnectionID: "c-rdp", ConnectionName: "TestRDP", Protocol: "rdp", State: domain.SessionReady,
	})
}

// The session layer calls a missing channel "session not found". For a live desktop tab that is a
// lie, and the model that believes it closes the session, reopens it and fails again - the retry
// loop the honest refusal exists to stop. The refusal comes before the dialog: a confirmation would
// promise an action the protocol cannot perform.
func TestChannelToolsRefuseASessionWhoseProtocolHasNoChannel(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.addConnectorSession()
	origin := h.origin(domain.AIDoorMCP, "s-rdp")

	if _, err := h.broker.Exec(context.Background(), origin, "s-rdp", "whoami"); !errors.Is(err, domain.ErrAIChannelUnavailable) {
		t.Errorf("exec over an RDP session = %v, want domain.ErrAIChannelUnavailable", err)
	}
	if _, err := h.broker.RemoteList(context.Background(), origin, "s-rdp", "/"); !errors.Is(err, domain.ErrAIChannelUnavailable) {
		t.Errorf("remote_list over an RDP session = %v, want domain.ErrAIChannelUnavailable", err)
	}
	if h.sessions.execCalls != 0 {
		t.Errorf("the executor ran %d times for a protocol that has no exec channel", h.sessions.execCalls)
	}
	if shown, _ := h.ui.counts(); shown != 0 {
		t.Errorf("dialogs shown = %d, want none: the protocol refusal comes before the user is asked", shown)
	}
}

// Ending a connector session is not a channel operation - the tab exists whatever protocol owns it.
func TestCloseSessionStillWorksOnAConnectorSession(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.answerWith(t, true)
	h.addConnectorSession()

	if err := h.broker.CloseSession(context.Background(), h.origin(domain.AIDoorMCP, "s-rdp"), "s-rdp"); err != nil {
		t.Fatalf("close of an RDP session: %v", err)
	}
	if h.sessions.hits["CloseSession"] != 1 {
		t.Errorf("CloseSession ran %d times, want once", h.sessions.hits["CloseSession"])
	}
}

// aiSpyPeerTrust stands for the vault's peer trust store as a connector protocol sees it: a row
// exists for the host or it does not. It records the connection it was asked about, because the
// claim under test is which identity the gate checks - and that it never asks known_hosts about a
// protocol known_hosts cannot answer for.
type aiSpyPeerTrust struct {
	trusted map[string]bool
	asked   []string
	err     error
}

func (p *aiSpyPeerTrust) HasTrustedPeer(conn *domain.Connection) (bool, error) {
	p.asked = append(p.asked, conn.Host)
	if p.err != nil {
		return false, p.err
	}
	return p.trusted[conn.Host], nil
}

// answerWith stands in for the user replying as soon as the dialog appears.
func (h *aiWriteHarness) answerWith(t *testing.T, allow bool) {
	t.Helper()
	h.ui.answer = func(id string, q AIConfirmQuestion) {
		if err := h.confirm.Resolve(q.SessionID, id, allow); err != nil {
			t.Errorf("deliver the user's %v: %v", allow, err)
		}
	}
}

func (h *aiWriteHarness) origin(door domain.AIDoor, sessionID string) domain.AIOrigin {
	return domain.AIOrigin{Door: door, SessionID: sessionID, LocalRoot: h.root}
}

func (h *aiWriteHarness) rows() []domain.AIOpAudit { return h.audit.ops }

// onlyRow fails the test unless exactly one audit row was written, and returns it. One row per call
// is the invariant: a call that wrote none left no evidence, and two means the same decision was
// recorded twice with different content.
func (h *aiWriteHarness) onlyRow(t *testing.T) domain.AIOpAudit {
	t.Helper()
	if len(h.audit.ops) != 1 {
		t.Fatalf("audit rows = %d (%+v), want exactly 1", len(h.audit.ops), h.audit.ops)
	}
	return h.audit.ops[0]
}

// A write the user refused must reach the model as a refusal, must never have touched the session,
// and must still be in the audit log - the refusal is the entry an investigation reads.
func TestStrictModeRefusesAWriteTheUserDeclined(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.answerWith(t, false)

	got, err := h.broker.Exec(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1", "rm -rf /srv/app.log")
	if !errors.Is(err, domain.ErrAIConfirmDenied) {
		t.Fatalf("exec after a refusal = %v, want ErrAIConfirmDenied", err)
	}
	if got != (domain.AIExecResult{}) {
		t.Errorf("exec result = %+v after a refusal, want the zero value", got)
	}
	if h.sessions.execCalls != 0 {
		t.Errorf("exec reached the session %d times after the user refused", h.sessions.execCalls)
	}
	row := h.onlyRow(t)
	if !row.Denied {
		t.Error("audit row Denied = false, want true: a refusal recorded as a success is worse than no row")
	}
	if row.Verdict != domain.AIVerdictManual {
		t.Errorf("audit verdict = %q, want %q - the policy asked the user, and that is what the row has to say", row.Verdict, domain.AIVerdictManual)
	}
	if row.Tool != "exec" || row.Class != domain.AIOpWrite || row.SessionID != "s-1" || row.ConnectionID != "c-1" {
		t.Errorf("audit row = %+v, want tool exec, class write, session s-1 resolved to connection c-1", row)
	}
	if row.Origin.Door != domain.AIDoorMCP {
		t.Errorf("audit origin door = %q, want %q: which door asked is the first fact in the row", row.Origin.Door, domain.AIDoorMCP)
	}
}

func TestStrictModeRunsAWriteTheUserAllowed(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.answerWith(t, true)
	h.sessions.execRes = domain.AIExecResult{Output: "removed"}

	got, err := h.broker.Exec(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1", "rm -rf /srv/app.log")
	if err != nil {
		t.Fatalf("exec after an allow: %v", err)
	}
	if got.Output != "removed" {
		t.Errorf("exec output = %q, want the command's own output", got.Output)
	}
	if h.sessions.execCalls != 1 {
		t.Fatalf("exec ran %d times, want exactly once", h.sessions.execCalls)
	}
	if h.sessions.execCmd != "rm -rf /srv/app.log" {
		t.Errorf("exec ran %q, want the command the tool was given", h.sessions.execCmd)
	}
	if h.sessions.execLimit != domain.AIExecOutputLimit {
		t.Errorf("exec output cap = %d, want the single domain limit %d: a cap chosen per tool is a cap an injected instruction can shop for", h.sessions.execLimit, domain.AIExecOutputLimit)
	}
	row := h.onlyRow(t)
	if row.Verdict != domain.AIVerdictManual || row.Denied {
		t.Errorf("audit row verdict %q denied %v, want verdict manual and Denied false once the user allowed it", row.Verdict, row.Denied)
	}
	if shown, _ := h.ui.counts(); shown != 1 {
		t.Errorf("dialogs shown = %d, want the one the user answered", shown)
	}
}

// The dialog is what the user reads before deciding, so the text the broker hands it is part of the
// decision: the arguments verbatim, the target by name, and the door that asked.
func TestConfirmationDialogNamesTheToolTheArgumentsAndTheTarget(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.answerWith(t, true)

	if _, err := h.broker.Exec(context.Background(), h.origin(domain.AIDoorChat, "s-1"), "s-1", "tail -n 5 /srv/app.log"); err != nil {
		t.Fatalf("exec: %v", err)
	}
	q := h.ui.lastQuestion()
	if q.ArgsText != "tail -n 5 /srv/app.log" {
		t.Errorf("dialog arguments = %q, want the full command text - a summarised prompt is a question the user cannot check", q.ArgsText)
	}
	if q.Tool != "exec" {
		t.Errorf("dialog tool = %q, want exec", q.Tool)
	}
	if q.TargetLabel != "web-01" {
		t.Errorf("dialog target = %q, want the connection name the user sees in the tab bar", q.TargetLabel)
	}
	if q.Origin != domain.AIDoorChat {
		t.Errorf("dialog door = %q, want %q: a chat panel and an external harness are different requesters and must read differently", q.Origin, domain.AIDoorChat)
	}
	if q.SessionID != "s-1" {
		t.Errorf("dialog session = %q, want s-1: the answer is only accepted for the session that was asked", q.SessionID)
	}
}

// Bypass is a mode the user paid the master password for, and it still gets no dialog: the whole
// point of the mode is that nobody is asked. It is not exempt from the audit row.
func TestBypassModeRunsWritesWithoutAsking(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	h.sessions.execRes = domain.AIExecResult{Output: "done"}

	if _, err := h.broker.Exec(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1", "uptime"); err != nil {
		t.Fatalf("exec in bypass mode: %v", err)
	}
	if shown, _ := h.ui.counts(); shown != 0 {
		t.Errorf("dialogs shown = %d in bypass mode, want none", shown)
	}
	if h.sessions.execCalls != 1 {
		t.Errorf("exec ran %d times, want once", h.sessions.execCalls)
	}
	row := h.onlyRow(t)
	if row.Verdict != domain.AIVerdictAllow || row.Denied {
		t.Errorf("audit row verdict %q denied %v, want an audited allow", row.Verdict, row.Denied)
	}
}

// A command that exits non-zero is an answer, not a failure. If the broker turns it into an error,
// the model is told the command produced nothing and the user watches it retry the same failing
// command with no idea why.
func TestFailingCommandReachesTheModelWithItsOutputAndExitCode(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.answerWith(t, true)
	h.sessions.execRes = domain.AIExecResult{Output: "boom", ExitCode: 3, Truncated: true}

	got, err := h.broker.Exec(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1", "false")
	if err != nil {
		t.Fatalf("exec returned %v for a command that ran and failed, want nil: the failure is the result", err)
	}
	if got.Output != "boom" || got.ExitCode != 3 || !got.Truncated {
		t.Errorf("exec result = %+v, want the command's own output, exit code and truncation flag intact", got)
	}
	if h.onlyRow(t).Denied {
		t.Error("a command that ran and exited non-zero was audited as denied")
	}
}

// An unanswered confirmation is a denial the model can report, and the session must never have been
// touched. The wait is bounded by the prompts' own deadline, so this returns instead of hanging.
func TestUnansweredConfirmationNeverReachesTheSession(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.confirm.Timeout = 10 * time.Millisecond

	_, err := h.broker.Exec(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1", "rm -rf /srv")
	if !errors.Is(err, domain.ErrAIConfirmTimeout) {
		t.Fatalf("exec after an unanswered prompt = %v, want ErrAIConfirmTimeout, distinct from a refusal", err)
	}
	if h.sessions.execCalls != 0 {
		t.Errorf("exec reached the session %d times with nobody having consented", h.sessions.execCalls)
	}
	row := h.onlyRow(t)
	if !row.Denied || row.Verdict != domain.AIVerdictManual {
		t.Errorf("audit row verdict %q denied %v, want a manual denial: absence of an answer is not consent", row.Verdict, row.Denied)
	}
	if row.Detail == "" {
		t.Error("audit row carries no reason: a timeout and a refusal have to be told apart afterwards")
	}
}

// A manual verdict with no dialog wired is a wiring bug, and it fails closed. It must not be reported
// as ErrAIConfirmDenied either: telling the model "the user declined" when nobody was asked sends the
// user to blame themselves for a decision they never saw.
func TestManualVerdictWithoutADialogIsRefusedApartFromAUserDeclining(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.broker = h.build(h.confirm, nil)

	_, err := h.broker.Exec(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1", "uptime")
	if err == nil {
		t.Fatal("exec ran with no dialog wired, want a refusal")
	}
	if errors.Is(err, domain.ErrAIConfirmDenied) {
		t.Errorf("unwired dialog reported %v, want a wiring error: an unwired dialog is not a user's refusal", err)
	}
	if h.sessions.execCalls != 0 {
		t.Errorf("exec reached the session %d times with no consent path configured", h.sessions.execCalls)
	}
	if !h.onlyRow(t).Denied {
		t.Error("audit row Denied = false for a call refused by a missing dialog")
	}
}

// Reads are the model's way of finding out what is there. Gating them costs a dialog per turn without
// protecting anything, since the damage goes through the write tools.
func TestReadToolsRunInStrictModeWithoutADialog(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.fs.data = []byte("the log line")

	nodes, err := h.broker.RemoteList(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1", "/srv")
	if err != nil {
		t.Fatalf("remote list: %v", err)
	}
	if len(nodes) != 1 || nodes[0].Name != "app.log" {
		t.Errorf("remote list = %+v, want the directory's own entries", nodes)
	}
	if h.fs.listPath != "/srv" {
		t.Errorf("remote list read %q, want the directory the tool named", h.fs.listPath)
	}

	data, err := h.broker.RemoteRead(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1", "/srv/app.log")
	if err != nil {
		t.Fatalf("remote read: %v", err)
	}
	if string(data) != "the log line" {
		t.Errorf("remote read = %q, want the file's contents", data)
	}
	if h.fs.readLimit != aiMaxReadBytes {
		t.Errorf("read cap = %d, want %d: an unbounded read puts a whole filesystem into a model's context", h.fs.readLimit, aiMaxReadBytes)
	}
	if shown, _ := h.ui.counts(); shown != 0 {
		t.Errorf("dialogs shown = %d for two reads, want none: a read is not a decision the user has to make", shown)
	}

	rows := h.rows()
	if len(rows) != 2 {
		t.Fatalf("audit rows = %d, want one per read call - a model's reconnaissance is worth reading afterwards", len(rows))
	}
	for _, row := range rows {
		if row.Class != domain.AIOpRead || row.Verdict != domain.AIVerdictAllow || row.Denied {
			t.Errorf("audit row = %+v, want class read, verdict allow, not denied", row)
		}
	}
}

// Scope is decided before any dialog: a chat panel bound to one tab reaching another tab is the IDOR
// this broker exists to stop, and it must be refused without showing the user a question about a
// session they never asked about.
func TestScopedRefusalHappensBeforeAnyDialogOrSessionContact(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.settings = NewSettingsService(newAITestVault(domain.AISettings{
		Enabled: true, ConfirmationMode: domain.AIConfirmStrict, ChatScope: domain.AIChatScopeCurrent,
	}), nil, nil)
	h.broker = h.build(h.confirm, h.ui)
	chat := domain.AIOrigin{Door: domain.AIDoorChat, SessionID: "s-1", LocalRoot: h.root}

	if _, err := h.broker.Exec(context.Background(), chat, "s-2", "uptime"); !errors.Is(err, domain.ErrAITargetNotAllowed) {
		t.Fatalf("exec against another session = %v, want ErrAITargetNotAllowed", err)
	}
	if shown, _ := h.ui.counts(); shown != 0 {
		t.Errorf("dialogs shown = %d for a call outside the door's scope, want none", shown)
	}
	if h.sessions.execCalls != 0 {
		t.Errorf("exec reached the session %d times after a scope refusal", h.sessions.execCalls)
	}
	row := h.onlyRow(t)
	if !row.Denied || row.Verdict != domain.AIVerdictDeny {
		t.Errorf("audit row verdict %q denied %v, want a refusal audited even though no policy dialog ran", row.Verdict, row.Denied)
	}
}

// An upload goes through the same transfer service the user's own file pane uses, with the paths the
// tool named, and it is a write: in strict mode it is confirmed first.
func TestUploadGoesThroughTheTransferServiceAfterConfirmation(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.answerWith(t, true)
	local := filepath.Join(h.root, "notes.txt")

	if err := h.broker.Upload(context.Background(), h.origin(domain.AIDoorChat, "s-1"), "s-1", local, "/srv/notes.txt"); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if h.transfers.uploadCalls != 1 {
		t.Fatalf("upload ran %d times, want once", h.transfers.uploadCalls)
	}
	// The local path is the one the tool named, in the spelling the root check resolved it to: the
	// audit row and the dialog describe the file that was actually sent, not one spelling of it.
	wantLocal := filepath.Join(canonicalRoot(t, h.root), "notes.txt")
	if h.transfers.uploadSession != "s-1" || h.transfers.uploadLocal != wantLocal || h.transfers.uploadRemote != "/srv/notes.txt" {
		t.Errorf("upload ran session %q local %q remote %q, want the resolved local path and the remote path the tool named",
			h.transfers.uploadSession, h.transfers.uploadLocal, h.transfers.uploadRemote)
	}
	if shown, _ := h.ui.counts(); shown != 1 {
		t.Errorf("dialogs shown = %d, want one: an upload writes the remote host and must be confirmed in strict mode", shown)
	}
	if h.onlyRow(t).Tool != "upload" {
		t.Errorf("audit tool = %q, want upload", h.rows()[0].Tool)
	}
}

func TestUploadIsRefusedWhenTheUserDeclines(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.answerWith(t, false)

	err := h.broker.Upload(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1", filepath.Join(h.root, "x"), "/srv/x")
	if !errors.Is(err, domain.ErrAIConfirmDenied) {
		t.Fatalf("upload after a refusal = %v, want ErrAIConfirmDenied", err)
	}
	if h.transfers.uploadCalls != 0 {
		t.Errorf("upload ran %d times after the user refused", h.transfers.uploadCalls)
	}
	if !h.onlyRow(t).Denied {
		t.Error("a refused upload was not audited as denied")
	}
}

// A download writes locally, so it is a write-class action and the model does not choose where. The
// path handed back is inside the directory the transfer service was given, which is the directory the
// asking door stands on.
func TestDownloadReturnsAPathInsideTheDirectoryItWroteTo(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.answerWith(t, true)

	got, err := h.broker.Download(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1", "/srv/app.log")
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	if h.transfers.downloadCalls != 1 || h.transfers.downloadPath != "/srv/app.log" {
		t.Fatalf("download ran %d times for %q, want once for the remote path the tool named", h.transfers.downloadCalls, h.transfers.downloadPath)
	}
	if h.transfers.downloadDir == "" {
		t.Fatal("download was given no local directory")
	}
	if filepath.Dir(got) != h.transfers.downloadDir {
		t.Errorf("returned path %q is not inside the directory the transfer wrote to (%q): the model is told where the file is", got, h.transfers.downloadDir)
	}
	if filepath.Base(got) != filepath.Base("/srv/app.log") {
		t.Errorf("returned path %q does not carry the remote file's name", got)
	}
	if shown, _ := h.ui.counts(); shown != 1 {
		t.Errorf("dialogs shown = %d, want one: a download writes local state the harness directs", shown)
	}
	row := h.onlyRow(t)
	if row.Class != domain.AIOpWrite || row.Tool != "download" {
		t.Errorf("audit row = %+v, want a write-class download", row)
	}
}

// A door that stands on no local directory has no directory the user agreed to let the model reach.
// Both local tools refuse before the dialog, so the user is never asked to approve a write whose
// destination nobody chose.
func TestLocalToolsRefuseADoorWithNoLocalRoot(t *testing.T) {
	// Strict mode on purpose: in bypass the absence of a dialog would prove nothing, and the order of
	// the two checks is the assertion - a user must never be asked to approve a write whose
	// destination nobody chose.
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	noRoot := domain.AIOrigin{Door: domain.AIDoorMCP, SessionID: "s-1"}

	if err := h.broker.Upload(context.Background(), noRoot, "s-1", "notes.txt", "/srv/notes.txt"); !errors.Is(err, domain.ErrAIPathOutsideRoot) {
		t.Errorf("upload with no root = %v, want ErrAIPathOutsideRoot", err)
	}
	if _, err := h.broker.Download(context.Background(), noRoot, "s-1", "/srv/app.log"); !errors.Is(err, domain.ErrAIPathOutsideRoot) {
		t.Errorf("download with no root = %v, want ErrAIPathOutsideRoot", err)
	}
	if h.transfers.uploadCalls != 0 || h.transfers.downloadCalls != 0 {
		t.Errorf("transfers ran %d uploads / %d downloads with no root chosen", h.transfers.uploadCalls, h.transfers.downloadCalls)
	}
	if shown, _ := h.ui.counts(); shown != 0 {
		t.Errorf("dialogs shown = %d, want none: the destination was never choosable", shown)
	}
	rows := h.rows()
	if len(rows) != 2 {
		t.Fatalf("audit rows = %d, want one per refused local call", len(rows))
	}
	for _, row := range rows {
		if !row.Denied {
			t.Errorf("audit row = %+v, want Denied true", row)
		}
	}
}

// A transfer failure is the transfer service's answer and travels back wrapped, with its own cause
// intact for the presentation layer to map - and the row still says the call was attempted.
func TestTransferFailureTravelsBackWithItsCause(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	h.transfers.uploadErr = errors.New("permission denied")

	err := h.broker.Upload(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1", filepath.Join(h.root, "x"), "/srv/x")
	if err == nil {
		t.Fatal("upload returned nil, want the transfer failure reported")
	}
	if !errors.Is(err, h.transfers.uploadErr) {
		t.Errorf("upload error = %v, want the transfer failure wrapped and still matchable", err)
	}
	row := h.onlyRow(t)
	if row.Denied {
		t.Error("a transfer that ran and failed was audited as denied: Denied means refused, not failed")
	}
}
