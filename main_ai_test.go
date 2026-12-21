package main

import (
	"context"
	"crypto/hmac"
	// #nosec G505 -- the known_hosts hashed-host format is defined as HMAC-SHA1; see
	// aiHashedHostField for why nothing here depends on SHA-1 being collision resistant.
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"xquakshell/internal/domain"
	"xquakshell/internal/infra/keys"
	"xquakshell/internal/infra/loghub"
	"xquakshell/internal/infra/persistence"
	infrapinger "xquakshell/internal/infra/pinger"
	"xquakshell/internal/pkg/conlimit"
	presentation "xquakshell/internal/presentation/wails"
	"xquakshell/internal/usecase"
)

// aiStubHosts serves one fixed known_hosts list, and the failure a vault in no state to answer
// would produce.
type aiStubHosts struct {
	domain.KnownHostsRepository
	entries []domain.KnownHostEntry
	err     error
}

func (h aiStubHosts) List() ([]domain.KnownHostEntry, error) { return h.entries, h.err }

func TestAIKnownHostsAnswersAHostTheUserVerified(t *testing.T) {
	adapter := aiKnownHosts{repo: aiStubHosts{entries: []domain.KnownHostEntry{
		{Host: "other.example:22"},
		{Host: "git.example:2222"},
	}}}
	known, err := adapter.HasKnownHost("git.example:2222")
	if err != nil {
		t.Fatalf("HasKnownHost failed: %v", err)
	}
	if !known {
		t.Error("a host with a stored entry must answer as known")
	}
}

// aiHashedHostField writes one host field in the hashed form OpenSSH produces when
// HashKnownHosts is on, so the adapter is tested against the bytes a real known_hosts file
// carries. The digest is built here rather than taken from the code under test: what is under
// test is whether the adapter compares entries with the rule the rest of the application uses,
// and a fixture that reproduced that rule by hand would pass even if the adapter stopped
// honouring it.
func aiHashedHostField(t *testing.T, host string) string {
	t.Helper()
	salt := []byte("0123456789abcdef")
	// #nosec G401 -- HMAC-SHA1 is what the OpenSSH known_hosts format specifies; this builds
	// test data in the shape the application has to read, and authenticates nothing.
	mac := hmac.New(sha1.New, salt)
	if _, err := mac.Write([]byte(host)); err != nil {
		t.Fatalf("build the hashed host field: %v", err)
	}
	return "|1|" + base64.StdEncoding.EncodeToString(salt) + "|" +
		base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func TestAIKnownHostsAnswersAHashedEntry(t *testing.T) {
	const hostPort = "deploy.example:22"
	adapter := aiKnownHosts{repo: aiStubHosts{entries: []domain.KnownHostEntry{
		{Host: aiHashedHostField(t, hostPort)},
	}}}
	known, err := adapter.HasKnownHost(hostPort)
	if err != nil {
		t.Fatalf("HasKnownHost failed: %v", err)
	}
	if !known {
		t.Errorf("a hashed entry for %s must answer as known; comparing host fields as text answers "+
			"unknown for every host in a file OpenSSH wrote with hashing on", hostPort)
	}
	if other, err := adapter.HasKnownHost("someone-elses.host:22"); err != nil || other {
		t.Errorf("a hashed entry answered for a host it does not designate: known=%v err=%v", other, err)
	}
}

func TestAIKnownHostsReportsAnUnknownHost(t *testing.T) {
	adapter := aiKnownHosts{repo: aiStubHosts{entries: []domain.KnownHostEntry{{Host: "known.host:22"}}}}
	known, err := adapter.HasKnownHost("never.verified.host:22")
	if err != nil {
		t.Fatalf("HasKnownHost failed: %v", err)
	}
	if known {
		t.Error("a host with no entry must answer as unknown, so an AI connect to it is refused")
	}
}

// A store that cannot answer must reach the broker as an error, not as "no entry": the broker
// fails closed on an error, and returning (false, nil) here would make a locked vault read as a
// host nobody has ever verified - which is the wrong answer, and a different refusal reason.
func TestAIKnownHostsPropagatesAStoreFailure(t *testing.T) {
	storeErr := errors.New("known hosts list: vault is locked")
	adapter := aiKnownHosts{repo: aiStubHosts{err: storeErr}}
	known, err := adapter.HasKnownHost("any.host:22")
	if err == nil {
		t.Fatal("a list that could not be read must be reported as a failure")
	}
	if known {
		t.Error("a failed lookup must not answer that the host is known")
	}
	if !errors.Is(err, storeErr) {
		t.Errorf("the cause was dropped while wrapping: %v", err)
	}
}

func TestAIStagingDirIsCreatedForOneSession(t *testing.T) {
	// Two levels deep: the broker hands over <staging root>/<session id>, so the adapter has to
	// create the parent as well or every first download of a session fails.
	dir := filepath.Join(t.TempDir(), "ai-staging", "session-1")
	if err := (aiStagingDirs{}).CreateStagingDir(dir); err != nil {
		t.Fatalf("CreateStagingDir failed: %v", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("the staging directory was not created: %v", err)
	}
	if !info.IsDir() {
		t.Fatal("the staging path is not a directory")
	}
	if runtime.GOOS == "windows" {
		// The mode promise is a POSIX one: Windows keeps permissions in an ACL and Go reports
		// synthetic mode bits, so asserting 0700 here would test Go's translation rather than
		// this adapter. The mode is asserted on the platforms that have it.
		t.Skip("the 0700 promise is only checkable where the filesystem has mode bits")
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf("staging directory mode = %o, want 0700: a download an agent pulled off a remote "+
			"machine must not be readable by every account on this box", perm)
	}
}

// composeAIRuntime builds the same pair composeApp builds - a real AppAPI over a real vault
// repository on disk - and returns it unwired, so a test can observe both sides of composeAI.
// Everything below the composition root is unit-tested with fakes, and all of it stays dead in
// production if composeAI stops connecting it: the chat handlers would answer "unavailable",
// the settings dialog's AI section would never persist, and no lower test would notice.
func composeAIRuntime(t *testing.T) (*presentation.AppAPI, *persistence.VaultRepo) {
	t.Helper()
	vaultRepo := persistence.NewVaultRepo(t.TempDir())
	api := presentation.NewAppAPI(
		vaultRepo, persistence.NewConnectionRepo(vaultRepo),
		persistence.NewIdentityRepo(vaultRepo, keys.NewCodec(), keys.NewDataKey),
		persistence.NewPasswordRepo(vaultRepo), persistence.NewKnownHostsRepo(vaultRepo),
		nil, usecase.SSHSessionDeps{}, nil,
		nil, nil, nil, nil, nil, nil,
		nil, nil, nil, nil,
		nil, nil, nil, nil,
		loghub.Default(), nil,
		conlimit.New(4), conlimit.New(4),
		func() domain.ConcurrencyLimiter { return conlimit.New(4) },
		infrapinger.NewTCPPinger(time.Second), nil, nil,
	)
	return api, vaultRepo
}

func TestComposeAIConnectsTheChatDoorToTheRealVault(t *testing.T) {
	ctx := context.Background()
	api, vaultRepo := composeAIRuntime(t)

	// Unwired, the handlers refuse rather than reaching a nil service: if this already worked, the
	// assertions after the wiring call would prove nothing.
	if err := api.AISendMessage("chat-1", "", "hello", ""); err == nil ||
		!strings.Contains(err.Error(), "AI operations unavailable") {
		t.Fatalf("an unwired chat must refuse, got %v", err)
	}

	composeAI(api, persistence.NewKnownHostsRepo(vaultRepo), nil, nil, t.TempDir())

	// A vault file that exists but was never opened: the refusal has to come from the real vault
	// through the broker's gate, which is what proves the settings and session wires landed.
	if err := vaultRepo.Create(ctx, "a master passphrase"); err != nil {
		t.Fatalf("create the vault: %v", err)
	}
	if vaultRepo.IsUnlocked() {
		vaultRepo.Lock()
	}
	err := api.AISendMessage("chat-1", "", "hello", "")
	if err == nil || !strings.Contains(err.Error(), "unlock the vault") {
		t.Fatalf("a locked vault must refuse through the wired chain, got %v", err)
	}

	// The settings dialog's write reaching the vault on disk and back is the other half of the
	// same wiring: it goes through the settings service the broker was given.
	if !vaultRepo.IsUnlocked() {
		if err := vaultRepo.Unlock(ctx, "a master passphrase"); err != nil {
			t.Fatalf("unlock the vault: %v", err)
		}
	}
	settings := presentation.AISettingsDTO{
		Enabled: true, Dialect: domain.AIDialectOpenAI, Model: "answer-model",
		ConfirmationMode: domain.AIConfirmStrict, ChatScope: domain.AIChatScopeCurrent,
	}
	if err := api.SaveAISettings(settings, ""); err != nil {
		t.Fatalf("SaveAISettings through the wired API failed: %v", err)
	}
	dto, err := api.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if !dto.AIEnabled || dto.AIModel != "answer-model" || dto.AIConfirmationMode != domain.AIConfirmStrict {
		t.Errorf("the AI section never reached the vault: %+v", dto)
	}

	// With the policy on and no credential stored, a send has to stop at the key rather than at
	// the vault or at an unwired service: that is the chat chain running end to end up to the
	// provider factory.
	if err := api.AISendMessage("chat-1", "", "hello", ""); err == nil ||
		!strings.Contains(err.Error(), "API key") {
		t.Fatalf("a configured AI without a key must report the missing key, got %v", err)
	}
}

// The endpoint file exists exactly while the setting says pairing is on: it is the only thing a
// harness reads, and one left behind after the user switched pairing off would be a bridge
// dialing a port the application believes it closed. The test runs the real vault, the real
// settings service and a real loopback bind, because every fake at those boundaries would prove
// only that the fake agrees with itself.
func TestAIBridgeEndpointFileFollowsThePairingSetting(t *testing.T) {
	ctx := context.Background()
	_, vaultRepo := composeAIRuntime(t)
	if err := vaultRepo.Create(ctx, "a master passphrase"); err != nil {
		t.Fatalf("create the vault: %v", err)
	}
	vaultDir := t.TempDir()
	settings := usecase.NewSettingsService(vaultRepo, nil, nil)
	bridge := newAIBridge(settings, vaultDir)
	t.Cleanup(bridge.Stop)

	// Off is the starting state: sync must not create the file, not even empty.
	if err := bridge.SyncFromSettings(); err != nil {
		t.Fatalf("sync with pairing off: %v", err)
	}
	if _, err := os.Stat(bridge.endpoint); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the endpoint file exists with pairing off (%v); it must appear only when pairing is on", err)
	}

	on := domain.AISettings{
		Enabled: true, MCPRootEnabled: true,
		Dialect: domain.AIDialectOpenAI, Model: "answer-model", ConfirmationMode: domain.AIConfirmStrict,
	}
	if err := settings.SaveAISettings(ctx, on, ""); err != nil {
		t.Fatalf("enable pairing in settings: %v", err)
	}
	if err := bridge.SyncFromSettings(); err != nil {
		t.Fatalf("sync with pairing on: %v", err)
	}
	first := readEndpointFile(t, bridge.endpoint)
	if first.Port <= 0 || first.Token == "" || first.TokenFile != bridge.endpoint {
		t.Fatalf("endpoint file = %+v, want a dialable port, a token and its own path", first)
	}
	if conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", first.Port), 3*time.Second); err != nil {
		t.Errorf("the recorded port %d does not answer: %v", first.Port, err)
	} else {
		conn.Close()
	}
	if info, err := os.Stat(bridge.endpoint); err == nil && runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("endpoint file mode = %o, want 0600 on a POSIX host", info.Mode().Perm())
	}

	// Rotation replaces the bytes on disk; the old snippet's token must not survive it.
	if err := bridge.RotateToken(); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if second := readEndpointFile(t, bridge.endpoint); second.Token == first.Token || second.Token == "" {
		t.Errorf("after rotation the file still carries the old token (or none): %+v", second)
	}

	// Turning the section off removes the file and releases the port.
	off := on
	off.MCPRootEnabled = false
	if err := settings.SaveAISettings(ctx, off, ""); err != nil {
		t.Fatalf("disable pairing in settings: %v", err)
	}
	if err := bridge.SyncFromSettings(); err != nil {
		t.Fatalf("sync after disabling: %v", err)
	}
	if _, err := os.Stat(bridge.endpoint); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the endpoint file outlived the pairing setting: %v", err)
	}
	if conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", first.Port), 2*time.Second); err == nil {
		conn.Close()
		t.Errorf("port %d still answers after the setting went off", first.Port)
	}
}

// aiStubPeerRepo and aiStubScopes stand for the vault's peer trust store and the protocol registry,
// keyed exactly the way the connector's own trust check keys it: scope is the owning plugin, subject
// is host:port.
type aiStubPeerRepo struct {
	entries map[string]*domain.PeerTrustEntry
	err     error
}

func (r aiStubPeerRepo) Find(scope, subject string) (*domain.PeerTrustEntry, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.entries[scope+"|"+subject], nil
}

// The AI gate only ever reads; the rest of the port exists to complete the interface.
func (r aiStubPeerRepo) Put(context.Context, domain.PeerTrustEntry) error { return nil }
func (r aiStubPeerRepo) List() ([]domain.PeerTrustEntry, error)           { return nil, nil }
func (r aiStubPeerRepo) Remove(context.Context, string, string) error     { return nil }

type aiStubScopes map[string]struct {
	plugin string
	port   int
}

func (s aiStubScopes) PluginIDForProtocol(protocol string) (string, error) {
	row, ok := s[protocol]
	if !ok {
		return "", fmt.Errorf("no connector owns %q", protocol)
	}
	return row.plugin, nil
}

func (s aiStubScopes) DefaultPortForProtocol(protocol string) (int, bool) {
	row, ok := s[protocol]
	return row.port, ok
}

// The row a user's own RDP connect stored has to be the answer an AI open gets. Missing it is the
// false "host key is not known yet" over the peer trust store: the human connects weekly, the AI
// is refused.
func TestAIPeerTrustAnswersWithTheRowTheConnectorStored(t *testing.T) {
	gate := aiPeerTrust{
		repo: aiStubPeerRepo{entries: map[string]*domain.PeerTrustEntry{
			"com.freerdp|192.168.31.38:3389": {Scope: "com.freerdp", Subject: "192.168.31.38:3389", Material: []byte{1, 2, 3}},
		}},
		scopes: aiStubScopes{"rdp": {plugin: "com.freerdp", port: 3389}},
	}
	// The saved connection leaves Port unset: the default has to come from the same registry the
	// connector dials with, or the subject is a different address than the row.
	conn := &domain.Connection{ID: "c-rdp", Host: "192.168.31.38", Protocol: "rdp"}

	ok, err := gate.HasTrustedPeer(conn)
	if err != nil || !ok {
		t.Fatalf("HasTrustedPeer = (%v, %v), want the row the user's connect stored", ok, err)
	}
}

func TestAIPeerTrustRefusesWithoutARowAndOverEmptyMaterial(t *testing.T) {
	gate := aiPeerTrust{
		repo: aiStubPeerRepo{entries: map[string]*domain.PeerTrustEntry{
			// A row that holds nothing cannot match what a connector presents; treating its
			// presence as trust opens the door on a broken record.
			"com.freerdp|10.0.0.9:3389": {Scope: "com.freerdp", Subject: "10.0.0.9:3389"},
		}},
		scopes: aiStubScopes{"rdp": {plugin: "com.freerdp", port: 3389}},
	}
	if ok, err := gate.HasTrustedPeer(&domain.Connection{Host: "192.168.31.38", Port: 3389, Protocol: "rdp"}); ok || err != nil {
		t.Errorf("unknown peer = (%v, %v), want a clean refusal", ok, err)
	}
	if ok, err := gate.HasTrustedPeer(&domain.Connection{Host: "10.0.0.9", Port: 3389, Protocol: "rdp"}); ok || err != nil {
		t.Errorf("empty-material row = (%v, %v), want a refusal", ok, err)
	}
	// No connector owns the protocol: no scope, no answer, and the broker fails closed on the error.
	if _, err := gate.HasTrustedPeer(&domain.Connection{Host: "h", Port: 1, Protocol: "vnc"}); err == nil {
		t.Error("a protocol no connector owns must answer with an error, not a guess")
	}
}

// aiFakeDoor and aiFakeReader split the broker's session port the way aiSessionOps splits it, so a
// verb wired to the wrong half is visible as a call count on the other half.
type aiFakeDoor struct {
	opened []string
	closed []string
}

func (d *aiFakeDoor) OpenSession(connectionID string) (string, error) {
	d.opened = append(d.opened, connectionID)
	return "s-new", nil
}

func (d *aiFakeDoor) CloseSession(sessionID string) error {
	d.closed = append(d.closed, sessionID)
	return nil
}

type aiFakeReader struct {
	getStateID string
	execID     string
	fsID       string
	allCount   int
}

func (r *aiFakeReader) GetAllSessions() []domain.ConnectionSession {
	r.allCount++
	return nil
}

func (r *aiFakeReader) GetState(sessionID string) (domain.ConnectionSession, error) {
	r.getStateID = sessionID
	return domain.ConnectionSession{SessionID: sessionID}, nil
}

func (r *aiFakeReader) ExecContext(_ context.Context, sessionID, _ string, _ int) (domain.AIExecResult, error) {
	r.execID = sessionID
	return domain.AIExecResult{ExitCode: 0}, nil
}

func (r *aiFakeReader) GetRemoteFS(sessionID string) (domain.RemoteFS, error) {
	r.fsID = sessionID
	return nil, nil
}

// An AI open has to run through the presentation door, the way a user's click does: the door is
// what initializes the PTY and SFTP and streams their output to the frontend. Wired to the session
// manager alone, the open produced a session that every backend listing called open while its tab
// showed an empty terminal and swallowed keystrokes - the PTY never existed.
func TestAISessionOpsOpensAndClosesThroughThePresentationDoor(t *testing.T) {
	door := &aiFakeDoor{}
	ops := aiSessionOps{door: door, reader: &aiFakeReader{}}

	id, err := ops.OpenSession(context.Background(), "c-1")
	if err != nil || id != "s-new" {
		t.Fatalf("open = (%q, %v), want the id the door returned", id, err)
	}
	if len(door.opened) != 1 || door.opened[0] != "c-1" {
		t.Errorf("door saw opens %v, want exactly [c-1]; an open that skips the door never creates a PTY", door.opened)
	}
	if err := ops.CloseSession("s-new"); err != nil {
		t.Fatalf("close: %v", err)
	}
	if len(door.closed) != 1 || door.closed[0] != "s-new" {
		t.Errorf("door saw closes %v, want exactly [s-new]; a close that skips the door leaves the audit session and the tab behind", door.closed)
	}
}

// The read and exec surface stays on the session manager: routing it through the door would make
// the broker answer its own scope checks through a layer that only exists to serve the UI.
func TestAISessionOpsReadsStayOnTheSessionManager(t *testing.T) {
	reader := &aiFakeReader{}
	ops := aiSessionOps{door: &aiFakeDoor{}, reader: reader}

	ops.GetAllSessions()
	if _, err := ops.GetState("s-1"); err != nil {
		t.Fatalf("GetState: %v", err)
	}
	if _, err := ops.ExecContext(context.Background(), "s-2", "ls", 100); err != nil {
		t.Fatalf("ExecContext: %v", err)
	}
	if _, err := ops.GetRemoteFS("s-3"); err != nil {
		t.Fatalf("GetRemoteFS: %v", err)
	}
	if reader.allCount != 1 || reader.getStateID != "s-1" || reader.execID != "s-2" || reader.fsID != "s-3" {
		t.Errorf("reader got all=%d state=%q exec=%q fs=%q, want each call to pass through to the manager once",
			reader.allCount, reader.getStateID, reader.execID, reader.fsID)
	}
}

func readEndpointFile(t *testing.T, path string) struct {
	Port      int    `json:"port"`
	Token     string `json:"token"`
	TokenFile string `json:"tokenFile"`
} {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the endpoint file: %v", err)
	}
	var ep struct {
		Port      int    `json:"port"`
		Token     string `json:"token"`
		TokenFile string `json:"tokenFile"`
	}
	if err := json.Unmarshal(raw, &ep); err != nil {
		t.Fatalf("endpoint file is not the promised shape: %v (%q)", err, raw)
	}
	return ep
}
