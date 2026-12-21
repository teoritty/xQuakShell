package usecase

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"xquakshell/internal/domain"
)

// aiSpyKnownHosts is the known_hosts question the open gate asks: has a normal session already
// verified this host? An error is a store failure rather than a verdict, and both answer without the
// session layer being touched.
type aiSpyKnownHosts struct {
	known map[string]bool
	err   error
	asked []string
}

func (k *aiSpyKnownHosts) HasKnownHost(host string) (bool, error) {
	k.asked = append(k.asked, host)
	if k.err != nil {
		return false, k.err
	}
	return k.known[host], nil
}

// aiSpyConnections answers the one read the open gate needs: the address on file for a connection id.
type aiSpyConnections struct {
	conns map[string]*domain.Connection
	err   error
	calls int
}

func (c *aiSpyConnections) GetConnection(_ context.Context, id string) (*domain.Connection, error) {
	c.calls++
	if c.err != nil {
		return nil, c.err
	}
	conn, ok := c.conns[id]
	if !ok {
		return nil, domain.ErrConnectionNotFound
	}
	return conn, nil
}

func (c *aiSpyConnections) GetAllConnections(_ context.Context) ([]domain.Connection, error) {
	c.calls++
	if c.err != nil {
		return nil, c.err
	}
	out := make([]domain.Connection, 0, len(c.conns))
	for _, conn := range c.conns {
		out = append(out, *conn)
	}
	return out, nil
}

// aiSpyStaging stands in for the store that creates the broker's local staging directories. It records
// the directory it was asked to create, which is the assertion that the directory came from the broker
// and not from anything the model named.
type aiSpyStaging struct {
	dirs []string
	err  error
}

func (s *aiSpyStaging) CreateStagingDir(dirPath string) error {
	s.dirs = append(s.dirs, dirPath)
	return s.err
}

// openableConnection is the target every open test names: a connection the user saved earlier, whose
// host key the fake known_hosts store has an entry for.
func openableConnection() *domain.Connection {
	return &domain.Connection{ID: "c-9", Name: "db-01", Host: "db.example.com", Port: 22}
}

// withAISettings changes the posture the broker reads and rebuilds it, so a test states the setting it
// cares about and nothing else. The settings are re-read from the vault on every call, so the rebuild
// only has to carry the new ports.
func (h *aiWriteHarness) withAISettings(mutate func(*domain.AISettings)) *AIBroker {
	ai := h.vault.data.Settings.AI
	mutate(&ai)
	h.vault.data.Settings.AI = ai
	return h.build(h.confirm, h.ui)
}

// New connections are off by default, and the refusal has to be the whole answer on its own: the
// model is told that opening connections is disabled, the session layer is never reached, and no
// dialog spends a human decision on an action the settings already refused.
func TestOpenSessionIsRefusedWhileNewConnectionsAreDisabled(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)

	_, err := h.broker.OpenSession(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "c-9")
	if !errors.Is(err, domain.ErrAINewConnectionsDisabled) {
		t.Fatalf("open with new connections disabled = %v, want domain.ErrAINewConnectionsDisabled", err)
	}
	if h.sessions.hits["OpenSession"] != 0 {
		t.Errorf("OpenSession ran %d times while the setting refused it", h.sessions.hits["OpenSession"])
	}
	if shown, _ := h.ui.counts(); shown != 0 {
		t.Errorf("dialogs shown = %d, want none: the settings had already refused this", shown)
	}
	row := h.onlyRow(t)
	if row.Tool != aiToolOpenSession || !row.Denied || row.ConnectionID != "c-9" {
		t.Errorf("audit row = %+v, want a denied open_session carrying the connection it named", row)
	}
}

// An open is the one tool that reaches a machine the user is not already looking at, so in strict mode
// the person is asked first and the session layer sees the call only after that answer.
func TestOpenSessionAsksTheUserBeforeOpeningTheConnection(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.answerWith(t, true)
	broker := h.withAISettings(func(ai *domain.AISettings) { ai.AllowNewConnections = true })

	sessionID, err := broker.OpenSession(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "c-9")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if sessionID != "s-new" {
		t.Errorf("open returned session %q, want the id the session layer handed back", sessionID)
	}
	if h.sessions.hits["OpenSession"] != 1 {
		t.Errorf("OpenSession ran %d times, want once after the user allowed it", h.sessions.hits["OpenSession"])
	}
	if shown, _ := h.ui.counts(); shown != 1 {
		t.Errorf("dialogs shown = %d, want one before the connection was opened", shown)
	}
	if h.ui.question.TargetLabel != "db-01" {
		t.Errorf("dialog named the target %q, want the connection's own name: it is the connection that does not exist yet", h.ui.question.TargetLabel)
	}
	row := h.onlyRow(t)
	if row.Tool != aiToolOpenSession || row.Denied || row.Verdict != domain.AIVerdictManual || row.ConnectionID != "c-9" {
		t.Errorf("audit row = %+v, want an allowed manual open_session for c-9", row)
	}
}

func TestOpenSessionIsRefusedWhenTheUserDeclines(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.answerWith(t, false)
	broker := h.withAISettings(func(ai *domain.AISettings) { ai.AllowNewConnections = true })

	if _, err := broker.OpenSession(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "c-9"); !errors.Is(err, domain.ErrAIConfirmDenied) {
		t.Fatalf("open after a refusal = %v, want ErrAIConfirmDenied", err)
	}
	if h.sessions.hits["OpenSession"] != 0 {
		t.Errorf("OpenSession ran %d times after the user refused", h.sessions.hits["OpenSession"])
	}
	if !h.onlyRow(t).Denied {
		t.Error("a refused open was not audited as denied")
	}
}

// A host whose key is not in known_hosts is refused outright: auto-trust is never available, and an
// interactive host-key prompt with an agent at the keyboard is a parked tab rather than a boundary.
// The assertion that carries the weight is that the session layer never saw the call, so no
// hostkey-required session is left waiting for somebody who was never asked.
func TestOpenSessionNeverDialsAHostWhoseKeyIsUnknown(t *testing.T) {
	// Strict mode, so the absence of a dialog means something: in bypass mode a reordered guard that
	// asked the user first would still show nothing, and the ordering is the claim being made here.
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.hosts = &aiSpyKnownHosts{known: map[string]bool{"other.example.com:22": true}}
	broker := h.withAISettings(func(ai *domain.AISettings) { ai.AllowNewConnections = true })

	_, err := broker.OpenSession(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "c-9")
	if !errors.Is(err, domain.ErrAIHostKeyUnknown) {
		t.Fatalf("open to an unknown host key = %v, want domain.ErrAIHostKeyUnknown", err)
	}
	if h.sessions.hits["OpenSession"] != 0 {
		t.Errorf("OpenSession ran %d times for an unverified host key", h.sessions.hits["OpenSession"])
	}
	if shown, _ := h.ui.counts(); shown != 0 {
		t.Errorf("dialogs shown = %d, want none: a confirmation is not host verification, and asking about a connect that will be refused teaches the user to click through both", shown)
	}
	if strings.Join(h.hosts.asked, ",") != "db.example.com" {
		t.Errorf("known_hosts was asked for %v, want the connection's host:port as a dialer would spell it", h.hosts.asked)
	}
	if !h.onlyRow(t).Denied {
		t.Error("an open refused for an unknown host key was not audited as denied")
	}
}

// A known_hosts store that cannot be read answers like a host that is not in it, never like a host
// that is: failing open here is the auto-trust the rule forbids, reached through an error instead of
// through a setting.
func TestOpenSessionFailsClosedWhenTheKnownHostsLookupFails(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	h.hosts = &aiSpyKnownHosts{err: errors.New("vault read failed")}
	broker := h.withAISettings(func(ai *domain.AISettings) { ai.AllowNewConnections = true })

	_, err := broker.OpenSession(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "c-9")
	if err == nil {
		t.Fatal("open returned nil while the known_hosts store was unreadable, want a refusal")
	}
	if !errors.Is(err, h.hosts.err) {
		t.Errorf("open error = %v, want the store failure still matchable", err)
	}
	if h.sessions.hits["OpenSession"] != 0 {
		t.Errorf("OpenSession ran %d times while the host could not be verified", h.sessions.hits["OpenSession"])
	}
	if !h.onlyRow(t).Denied {
		t.Error("an open refused by an unreadable known_hosts store was not audited as denied")
	}
}

// An unwired known-hosts port is a wiring state, and the answer must not read as a user's decision or
// as a host-key verdict: the first blames somebody for a choice they never made, the second sends them
// to connect manually to fix a build.
func TestOpenSessionRefusesWhileTheKnownHostsPortIsUnwired(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	broker := h.withAISettings(func(ai *domain.AISettings) { ai.AllowNewConnections = true })
	broker.knownHosts = nil

	_, err := broker.OpenSession(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "c-9")
	if err == nil {
		t.Fatal("open returned nil with no way to verify the host key, want a refusal")
	}
	if errors.Is(err, domain.ErrAIHostKeyUnknown) || errors.Is(err, domain.ErrAIConfirmDenied) {
		t.Errorf("open error = %v, want a wiring refusal, not a host-key or user-decision one", err)
	}
	if h.sessions.hits["OpenSession"] != 0 {
		t.Errorf("OpenSession ran %d times with no host-key verification available", h.sessions.hits["OpenSession"])
	}
}

// A connection id that is not on file answers like a target that is outside the door's reach: the id
// is refused before the session layer is asked to dial anything.
func TestOpenSessionRefusesAConnectionThatIsNotOnFile(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	broker := h.withAISettings(func(ai *domain.AISettings) { ai.AllowNewConnections = true })

	_, err := broker.OpenSession(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "c-404")
	if !errors.Is(err, domain.ErrConnectionNotFound) {
		t.Fatalf("open for an unknown connection = %v, want the not-found cause kept", err)
	}
	if h.sessions.hits["OpenSession"] != 0 {
		t.Errorf("OpenSession ran %d times for a connection that does not exist", h.sessions.hits["OpenSession"])
	}
	if len(h.hosts.asked) != 0 {
		t.Errorf("known_hosts was asked %v for a connection that was never resolved", h.hosts.asked)
	}
	if !h.onlyRow(t).Denied {
		t.Error("an open for an unknown connection was not audited as denied")
	}
}

// An open creates a session rather than acting on one, so it is not governed by session scope: a
// chat door standing with no tab of its own (the window-less dock, sessionId "") may start a saved
// connection. What authorises it is the same chain every open uses - allowNewConnections, the
// known-host gate, the confirmation and the audit row - and none of those is skipped for an
// unbound door. The confirmation answers under sessionId "", the one id the home panel answers
// for; a bound session panel never carries it. ChatScope Current does not block this, because the
// setting is about acting on existing sessions, and there is none yet.
func TestOpenSessionFromAnUnboundChatPanelOpens(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.answerWith(t, true)
	h.settings = NewSettingsService(newAITestVault(domain.AISettings{
		Enabled: true, ConfirmationMode: domain.AIConfirmStrict, ChatScope: domain.AIChatScopeCurrent, AllowNewConnections: true,
	}), nil, nil)
	broker := h.build(h.confirm, h.ui)

	sessionID, err := broker.OpenSession(context.Background(), domain.AIOrigin{Door: domain.AIDoorChat}, "c-9")
	if err != nil {
		t.Fatalf("open from an unbound chat panel = %v, want it allowed once the user confirmed", err)
	}
	if sessionID != "s-new" {
		t.Errorf("open returned %q, want the id the session layer handed back", sessionID)
	}
	if h.sessions.hits["OpenSession"] != 1 {
		t.Errorf("OpenSession ran %d times, want once after the user allowed it", h.sessions.hits["OpenSession"])
	}
	if shown, _ := h.ui.counts(); shown != 1 {
		t.Errorf("dialogs shown = %d, want one: the window-less dock still asks before dialing out", shown)
	}
	if len(h.hosts.asked) == 0 {
		t.Error("the known-host gate was skipped for an unbound open")
	}
	row := h.onlyRow(t)
	if row.Tool != aiToolOpenSession || row.Denied || row.ConnectionID != "c-9" {
		t.Errorf("audit row = %+v, want an allowed open_session for c-9", row)
	}
}

// Opening is what an unbound door may do; acting on a session it does not own is a different door
// question entirely, and the window-less dock stays shut out of other people's tabs: close of a
// named session runs the ordinary scope check, which an empty binding cannot pass.
func TestUnboundChatPanelCannotActOnAnExistingSession(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	h.settings = NewSettingsService(newAITestVault(domain.AISettings{
		Enabled: true, ConfirmationMode: domain.AIConfirmBypass, ChatScope: domain.AIChatScopeCurrent, AllowNewConnections: true,
	}), nil, nil)
	broker := h.build(h.confirm, h.ui)

	err := broker.CloseSession(context.Background(), domain.AIOrigin{Door: domain.AIDoorChat}, "s-1")
	if !errors.Is(err, domain.ErrAITargetNotAllowed) {
		t.Fatalf("close of an existing session from an unbound door = %v, want domain.ErrAITargetNotAllowed", err)
	}
	if h.sessions.hits["CloseSession"] != 0 {
		t.Errorf("CloseSession ran %d times for a session this door may not reach", h.sessions.hits["CloseSession"])
	}
}

// Closing a tab is a write against something the user is looking at, so it goes through the same
// scope, policy and audit pipeline as every other tool.
func TestCloseSessionIsAConfirmedWrite(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.answerWith(t, true)

	if err := h.broker.CloseSession(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1"); err != nil {
		t.Fatalf("close: %v", err)
	}
	if h.sessions.hits["CloseSession"] != 1 {
		t.Errorf("CloseSession ran %d times, want once after the user allowed it", h.sessions.hits["CloseSession"])
	}
	if shown, _ := h.ui.counts(); shown != 1 {
		t.Errorf("dialogs shown = %d, want one: an agent ending somebody's session is worth a question", shown)
	}
	row := h.onlyRow(t)
	if row.Tool != aiToolCloseSession || row.Class != domain.AIOpWrite || row.Denied {
		t.Errorf("audit row = %+v, want an allowed write-class close_session", row)
	}
}

func TestCloseSessionIsRefusedWhenTheUserDeclines(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.answerWith(t, false)

	err := h.broker.CloseSession(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1")
	if !errors.Is(err, domain.ErrAIConfirmDenied) {
		t.Fatalf("close after a refusal = %v, want ErrAIConfirmDenied", err)
	}
	if h.sessions.hits["CloseSession"] != 0 {
		t.Errorf("CloseSession ran %d times after the user refused", h.sessions.hits["CloseSession"])
	}
	if !h.onlyRow(t).Denied {
		t.Error("a refused close was not audited as denied")
	}
}

// The door's scope is decided before any dialog: a panel confined to its own tab closing somebody
// else's is the same IDOR the read tools are refused for, and the user is not asked about it.
func TestCloseSessionRespectsTheDoorsScope(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	h.settings = NewSettingsService(newAITestVault(domain.AISettings{
		Enabled: true, ConfirmationMode: domain.AIConfirmBypass, ChatScope: domain.AIChatScopeCurrent,
	}), nil, nil)
	broker := h.build(h.confirm, h.ui)
	origin := domain.AIOrigin{Door: domain.AIDoorChat, SessionID: "s-1", LocalRoot: h.root}

	if err := broker.CloseSession(context.Background(), origin, "s-other"); !errors.Is(err, domain.ErrAITargetNotAllowed) {
		t.Fatalf("close of another tab = %v, want domain.ErrAITargetNotAllowed", err)
	}
	if h.sessions.hits["CloseSession"] != 0 {
		t.Errorf("CloseSession ran %d times for a session outside the door's scope", h.sessions.hits["CloseSession"])
	}
	if shown, _ := h.ui.counts(); shown != 0 {
		t.Errorf("dialogs shown = %d, want none for a target this door may not name", shown)
	}
}

// An upload reads the local disk, so the door's root is the boundary: a path that climbs out of it is
// refused before anybody is asked to approve a read that is not allowed in the first place.
func TestUploadRefusesALocalPathOutsideTheDoorsRoot(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	escape := filepath.Join(h.root, "..", "secrets.env")

	err := h.broker.Upload(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1", escape, "/srv/secrets.env")
	if !errors.Is(err, domain.ErrAIPathOutsideRoot) {
		t.Fatalf("upload outside the root = %v, want domain.ErrAIPathOutsideRoot", err)
	}
	if h.transfers.uploadCalls != 0 {
		t.Errorf("upload ran %d times with a path outside the root", h.transfers.uploadCalls)
	}
	if shown, _ := h.ui.counts(); shown != 0 {
		t.Errorf("dialogs shown = %d, want none: the path was refused, so there was nothing to approve", shown)
	}
	if !h.onlyRow(t).Denied {
		t.Error("an upload outside the root was not audited as denied")
	}
}

// Inside the root the transfer service is handed the resolved path, not the string the model typed:
// the row and the dialog then describe the file that was actually sent.
func TestUploadHandsTheTransferServiceThePathResolvedInsideTheRoot(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)

	local := filepath.Join(h.root, "sub", "..", "notes.txt")
	if err := h.broker.Upload(context.Background(), h.origin(domain.AIDoorChat, "s-1"), "s-1", local, "/srv/notes.txt"); err != nil {
		t.Fatalf("upload: %v", err)
	}
	want := filepath.Join(canonicalRoot(t, h.root), "notes.txt")
	if h.transfers.uploadLocal != want {
		t.Errorf("transfer ran on %q, want the resolved path %q", h.transfers.uploadLocal, want)
	}
}

// The MCP root is the user's answer to whether an external harness may reach this machine's disk at
// all. With it off, the root the bridge declared is not a root, and both local tools refuse rather
// than reach a directory nobody enabled.
func TestMCPLocalToolsRefuseWhileTheMCPRootIsDisabled(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	broker := h.withAISettings(func(ai *domain.AISettings) { ai.MCPRootEnabled = false })
	origin := h.origin(domain.AIDoorMCP, "s-1")

	if err := broker.Upload(context.Background(), origin, "s-1", filepath.Join(h.root, "x"), "/srv/x"); !errors.Is(err, domain.ErrAIPathOutsideRoot) {
		t.Errorf("upload with the MCP root disabled = %v, want domain.ErrAIPathOutsideRoot", err)
	}
	if _, err := broker.Download(context.Background(), origin, "s-1", "/srv/app.log"); !errors.Is(err, domain.ErrAIPathOutsideRoot) {
		t.Errorf("download with the MCP root disabled = %v, want domain.ErrAIPathOutsideRoot", err)
	}
	if h.transfers.uploadCalls != 0 || h.transfers.downloadCalls != 0 {
		t.Errorf("transfers ran %d uploads / %d downloads with the MCP root disabled", h.transfers.uploadCalls, h.transfers.downloadCalls)
	}
	if shown, _ := h.ui.counts(); shown != 0 {
		t.Errorf("dialogs shown = %d, want none: the setting had already refused both", shown)
	}
	if len(h.rows()) != 2 {
		t.Errorf("audit rows = %d, want one per refused local call", len(h.rows()))
	}
}

// A download never writes where the model pointed or where the door stands: it lands in the staging
// directory of the session that asked, created by the store that owns the app's data directory.
func TestDownloadLandsInTheStagingDirectoryOfItsSession(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)

	got, err := h.broker.Download(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1", "/srv/app.log")
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	// The expected directory is resolved the way stagingDirFor resolves it, because that is the path
	// the containment check measured: checkLocalRoot returns what EvalSymlinks saw, and a temp dir
	// spelled by the OS - the GitHub Windows runner spells it with the 8.3 name, RUNNER~1 - comes
	// back expanded. The claim under test is which directory, not which spelling, so both sides of
	// the comparison reach the same normalisation from whatever spelling the OS chose.
	resolvedDataDir, err := filepath.EvalSymlinks(h.dataDir)
	if err != nil {
		t.Fatalf("resolve harness data dir: %v", err)
	}
	wantDir := filepath.Join(resolvedDataDir, aiStagingDirName, "s-1")
	if len(h.staging.dirs) != 1 || h.staging.dirs[0] != wantDir {
		t.Errorf("staging directories created = %v, want exactly %q", h.staging.dirs, wantDir)
	}
	if h.transfers.downloadDir != wantDir {
		t.Errorf("transfer wrote into %q, want the session's staging directory %q", h.transfers.downloadDir, wantDir)
	}
	if h.transfers.downloadDir == h.root {
		t.Errorf("the download landed in the directory the door stands on; a download writes app-owned state, not the user's folder")
	}
	if got != filepath.Join(wantDir, "app.log") {
		t.Errorf("returned path = %q, want %q: the model has to be able to read the file back", got, filepath.Join(wantDir, "app.log"))
	}
}

// The session id inside the staging path arrives from the door, so an id carrying separators is the
// path escape it looks like - and it is refused before any directory is created, so a refusal leaves
// nothing behind.
func TestDownloadRefusesATargetIdThatWouldEscapeTheStagingRoot(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	escape := filepath.Join("..", "..", "Users", "victim")

	_, err := h.broker.Download(context.Background(), h.origin(domain.AIDoorMCP, escape), escape, "/srv/app.log")
	if !errors.Is(err, domain.ErrAIPathOutsideRoot) {
		t.Fatalf("download for %q = %v, want domain.ErrAIPathOutsideRoot", escape, err)
	}
	if len(h.staging.dirs) != 0 {
		t.Errorf("staging directories created = %v, want none: a refusal must not leave a directory behind", h.staging.dirs)
	}
	if h.transfers.downloadCalls != 0 {
		t.Errorf("download ran %d times for a target id outside the staging root", h.transfers.downloadCalls)
	}
	if shown, _ := h.ui.counts(); shown != 0 {
		t.Errorf("dialogs shown = %d, want none", shown)
	}
	if !h.onlyRow(t).Denied {
		t.Error("a download refused by the staging root was not audited as denied")
	}
}

// A broker whose data directory or staging store is missing cannot promise an owner-only directory, so
// it refuses instead of handing the transfer service a path resolved against the working directory.
func TestDownloadRefusesWhileTheStagingStoreIsUnwired(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	broker := h.build(h.confirm, h.ui)
	broker.dataDir = ""

	if _, err := broker.Download(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1", "/srv/app.log"); err == nil {
		t.Fatal("download returned nil with no staging store wired, want a refusal")
	} else if errors.Is(err, domain.ErrAIConfirmDenied) {
		t.Errorf("download error = %v, want a wiring refusal, not a user-decision one", err)
	}
	if h.transfers.downloadCalls != 0 || len(h.staging.dirs) != 0 {
		t.Errorf("download ran %d times with %v created while the staging store was unwired", h.transfers.downloadCalls, h.staging.dirs)
	}
}

// A staging directory the store could not create is a failure of the operation, not a refusal of it,
// and the row says which.
func TestDownloadReportsAStagingDirectoryItCouldNotCreate(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	h.staging.err = errors.New("read-only data directory")

	_, err := h.broker.Download(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1", "/srv/app.log")
	if !errors.Is(err, h.staging.err) {
		t.Fatalf("download with an uncreatable staging dir = %v, want the store failure kept", err)
	}
	if h.transfers.downloadCalls != 0 {
		t.Errorf("download ran %d times into a directory that does not exist", h.transfers.downloadCalls)
	}
	if row := h.onlyRow(t); row.Denied {
		t.Error("a download that failed was audited as denied: Denied means refused, not failed")
	}
}

// The saved-connection listing is what lets a door with no session name something to open. Rows
// carry the label and address the sidebar itself draws and are sorted by name, because the model
// picks a name out of this list every turn and an unordered one points at a different machine.
func TestListConnectionsReturnsSavedConnectionsSortedByName(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	h.connections.conns["c-2"] = &domain.Connection{ID: "c-2", Name: "api", Host: "api.example.com", Port: 22, Protocol: "ssh"}

	rows, err := h.broker.ListConnections(context.Background())
	if err != nil {
		t.Fatalf("list connections: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("list returned %d rows, want both saved connections: %+v", len(rows), rows)
	}
	if rows[0].ConnectionID != "c-2" || rows[1].ConnectionID != "c-9" {
		t.Errorf("order = %v, want api before db-01: the list is picked from on every turn", rows)
	}
	if rows[1].Name != "db-01" || rows[1].Host != "db.example.com" {
		t.Errorf("row = %+v, want the connection's own label and address", rows[1])
	}
}

// The listing is metadata only, but it still runs the enabled-settings gate: an AI that is switched
// off reads nothing, and an unwired reader is the wiring bug it is rather than an empty list the
// model would be told is "no connections".
func TestListConnectionsRefusedWhenAIDisabled(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	h.settings = NewSettingsService(newAITestVault(domain.AISettings{
		Enabled: false, ConfirmationMode: domain.AIConfirmBypass,
	}), nil, nil)
	broker := h.build(h.confirm, h.ui)
	if _, err := broker.ListConnections(context.Background()); !errors.Is(err, domain.ErrAINotEnabled) {
		t.Fatalf("list with AI disabled = %v, want domain.ErrAINotEnabled", err)
	}
}

func TestListConnectionsRefusesWhenTheReaderIsUnwired(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	broker := h.build(h.confirm, h.ui)
	broker.connections = nil
	if _, err := broker.ListConnections(context.Background()); !errors.Is(err, errAIConnectionsUnwired) {
		t.Fatalf("list with no reader = %v, want errAIConnectionsUnwired, not an empty list", err)
	}
}

// A bridge always answers to a session it was paired with, so an open carrying no session id stays
// refused even after chat doors were allowed to open unbound: the empty id there is the wiring bug,
// not the window-less dock's legitimate empty binding.
func TestOpenSessionRefusesABridgeDoorWithNoSession(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	broker := h.withAISettings(func(ai *domain.AISettings) { ai.AllowNewConnections = true })
	_, err := broker.OpenSession(context.Background(), domain.AIOrigin{Door: domain.AIDoorMCP}, "c-9")
	if !errors.Is(err, domain.ErrAITargetNotAllowed) {
		t.Fatalf("MCP open with no session = %v, want domain.ErrAITargetNotAllowed", err)
	}
	if h.sessions.hits["OpenSession"] != 0 {
		t.Errorf("OpenSession ran %d times for a bridge call that named no session", h.sessions.hits["OpenSession"])
	}
}

// openableRDPConnection is a saved connection a plugin connector owns. Its protocol never writes a
// known_hosts line, so the SSH store cannot answer for it - the false refusal this covers was an AI
// open of an RDP host the user connects to by hand constantly.
func openableRDPConnection() *domain.Connection {
	return &domain.Connection{ID: "c-rdp", Name: "TestRDP", Host: "192.168.31.38", Port: 3389, Protocol: "rdp"}
}

func TestOpenSessionAcceptsAConnectorPeerTheUserAlreadyVerified(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.answerWith(t, true)
	h.connections.conns["c-rdp"] = openableRDPConnection()
	h.peer.trusted["192.168.31.38"] = true
	broker := h.withAISettings(func(ai *domain.AISettings) { ai.AllowNewConnections = true })

	sessionID, err := broker.OpenSession(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "c-rdp")
	if err != nil {
		t.Fatalf("open of a trusted connector peer: %v", err)
	}
	if sessionID != "s-new" {
		t.Errorf("sessionID = %q, want the opened session", sessionID)
	}
	if strings.Join(h.peer.asked, ",") != "192.168.31.38" {
		t.Errorf("peer trust was asked for %v, want the connection's host", h.peer.asked)
	}
	if len(h.hosts.asked) != 0 {
		t.Errorf("known_hosts was asked %v for an RDP connection; that store cannot answer for the protocol", h.hosts.asked)
	}
	if row := h.onlyRow(t); row.Tool != aiToolOpenSession || row.Denied {
		t.Errorf("audit row = %+v, want an allowed open_session row", row)
	}
}

// An unverified connector peer is refused before a human is asked, exactly like an unverified SSH
// host: the confirmation dialog is not a substitute for the identity check.
func TestOpenSessionRefusesAConnectorPeerWithNoTrustRow(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	h.connections.conns["c-rdp"] = openableRDPConnection()
	broker := h.withAISettings(func(ai *domain.AISettings) { ai.AllowNewConnections = true })

	_, err := broker.OpenSession(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "c-rdp")
	if !errors.Is(err, domain.ErrAIHostKeyUnknown) {
		t.Fatalf("open of an unverified connector peer = %v, want domain.ErrAIHostKeyUnknown", err)
	}
	if h.sessions.hits["OpenSession"] != 0 {
		t.Errorf("a connector peer nobody verified was dialed %d times", h.sessions.hits["OpenSession"])
	}
	if shown, _ := h.ui.counts(); shown != 0 {
		t.Errorf("dialogs shown = %d, want none: the identity gate refuses before a human is asked", shown)
	}
}

// An unwired peer trust store refuses as the wiring bug it is - the same discipline as an unwired
// known_hosts lookup. Reading a missing store as "not trusted" would send the user off to connect
// manually to fix a build; reading it as trusted would be auto-trust through a missing wire.
func TestOpenSessionFailsClosedWhenThePeerTrustLookupIsUnwired(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	h.connections.conns["c-rdp"] = openableRDPConnection()
	broker := h.withAISettings(func(ai *domain.AISettings) { ai.AllowNewConnections = true })
	broker.peerTrust = nil

	if _, err := broker.OpenSession(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "c-rdp"); !errors.Is(err, errAIPeerTrustUnwired) {
		t.Fatalf("open with no peer trust store = %v, want the wiring refusal", err)
	}
}

// A store that cannot answer answers with an error, not with "unknown": the user needs to know the
// vault failed, not that they never connected to a machine they use every day.
func TestOpenSessionPropagatesAPeerTrustStoreFailure(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	h.connections.conns["c-rdp"] = openableRDPConnection()
	h.peer.err = errors.New("vault read failed")
	broker := h.withAISettings(func(ai *domain.AISettings) { ai.AllowNewConnections = true })

	if _, err := broker.OpenSession(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "c-rdp"); err == nil ||
		!strings.Contains(err.Error(), "vault read failed") {
		t.Fatalf("open with a failing peer store = %v, want the store's failure kept", err)
	}
}
