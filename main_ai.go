package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"xquakshell/internal/domain"
	infrai "xquakshell/internal/infra/ai"
	"xquakshell/internal/infra/persistence"
	presentation "xquakshell/internal/presentation/wails"
	"xquakshell/internal/usecase"
)

// composeAI wires the AI feature: the operations broker, the agent loop, the confirmation prompts
// and the adapters for the ports the broker declares but cannot implement itself.
//
// It runs after the presentation object exists because the broker is built over services that are
// constructed inside it - the session manager, the transfers, the settings, the audit log - and
// handing those to NewAppAPI would mean building them outside the graph that needs them.
//
// The adapters are the security-relevant part of this file. KnownHosts is an optional port, and a
// broker without one refuses an AI-originated connect outright because failing open there would be
// auto-trust reached through a missing wire rather than through a setting; the adapter is what
// makes the refusal correct instead of merely safe, by answering for the hosts the user has
// already verified in a normal session.
func composeAI(api *presentation.AppAPI, knownHosts domain.KnownHostsRepository, peerTrust *aiPeerTrust, auditLog domain.AuditLogRepository, vaultDir string) {
	confirm := &usecase.AIConfirmPrompts{}
	cfg := usecase.AIBrokerConfig{
		Settings:  api.SettingsService(),
		Sessions:  aiSessionOps{door: api, reader: api.Sessions()},
		Audit:     api.Audit(),
		Transfers: api.Transfers(),
		Confirm:   confirm,
		ConfirmUI: api.AIConfirmUI(),
		KnownHosts: aiKnownHosts{
			repo: knownHosts,
		},
		Connections: api.Vault(),
		Staging:     aiStagingDirs{},
		// The staging tree sits with the vault rather than with the user's project: it is
		// application-owned state an agent produced, and vaultDir - the caller passes
		// paths.VaultDir() - is the directory this installation is allowed to call its own.
		DataDir: vaultDir,
	}
	// Assigned only when wired: a nil *aiPeerTrust in the interface field would pass the broker's
	// "is the store present" check and panic on the nil receiver, which is the same typed-nil trap
	// the chat history store above is guarded against. An unwired gate refuses a non-SSH AI open -
	// no connector plugin installed means there is nothing whose trust could be on file.
	if peerTrust != nil {
		cfg.PeerTrust = peerTrust
	}
	broker := usecase.NewAIBroker(cfg)
	// Saved conversations live in one plain file in the same application-owned directory as the
	// staging tree - the product owner's chosen compromise over the vault (see domain.AIChatRecord).
	// The declared interface, not the concrete pointer, is what gets passed down: a store that
	// failed to open must land as a nil interface, not a typed nil, or the service's "is history
	// wired" check passes and every save panics on the nil receiver.
	var chatHistory domain.AIChatHistoryStore
	if store, err := persistence.NewFileAIChatHistoryStore(vaultDir); err != nil {
		slog.Warn("open the AI chat history store; conversations will not survive a restart", "err", err)
	} else {
		chatHistory = store
	}
	chat := usecase.NewAIChatService(usecase.AIChatServiceConfig{
		Broker:   broker,
		Settings: api.SettingsService(),
		// The dialect decides which adapter dials, and the endpoint key is assembled from the
		// vault per turn by the settings service. Neither crosses the bridge in either
		// direction: the chat panel sees events, never the configuration that produced them.
		NewClient: infrai.New,
		Emit:      api.EmitAIChat,
		History:   chatHistory,
	})
	api.SetAIServices(chat, confirm, usecase.NewAIAuditRecorder(auditLog))
	// Pruning runs here rather than waiting for a settings save or a chat send: a chat that aged
	// out while the application was closed still has to go the moment it opens, and the user may
	// never touch either of the other two paths. Detached context - composition root, and this
	// runs before any request exists to take one from.
	if _, err := chat.PruneExpiredHistory(context.Background()); err != nil {
		slog.Warn("prune AI chat history at start", "err", err)
	}

	// The MCP door shares the broker above rather than getting its own: the whole point of one
	// broker for both doors is that scope, confirmation policy, path roots and audit are decided
	// identically no matter which door the request entered through.
	bridge := newAIBridge(api.SettingsService(), vaultDir)
	bridge.door = usecase.NewAIMCP(usecase.AIMCPConfig{
		Broker:   broker,
		Settings: api.SettingsService(),
		Token:    bridge.currentToken,
		// The bridge binary and the application are released together (same tag, stamped into
		// both at build time). Naming this version here is what lets a stale xqmcpbridge next
		// to a fresh application fail at the pairing with a sentence instead of half-running.
		AppVersion: presentation.AppVersion,
	})
	api.SetAIBridge(bridge)
	// A no-op while the vault is locked - the settings cannot be read, and a pairing that cannot
	// be confirmed is not started. afterVaultOpened re-runs the sync once they can, and
	// SaveAISettings follows every later change to the section.
	api.SyncAIBridge()
}

// aiSessionDoor is the half of the presentation API that opens and closes a session. An AI open
// must run through it rather than through the session manager directly: AppAPI.OpenSession does
// more than start the transport - it initializes the PTY and SFTP and streams their output to the
// frontend - and a broker wired to the manager alone produced sessions that were open in every
// backend listing yet showed an empty terminal and swallowed the user's keystrokes, because the
// PTY was never created. Closing through the door matters for the same reason: it clears the audit
// session and the remote-FS cache and tells the frontend the tab is gone.
type aiSessionDoor interface {
	OpenSession(connectionID string) (string, error)
	CloseSession(sessionID string) error
}

// aiSessionOps satisfies the broker's session port by splitting it the way the application is
// actually shaped: open and close belong to the presentation door every user click goes through,
// and the read/execute surface belongs to the session manager. Wiring either half to the wrong
// object silently loses half of the open or the close, so each half names its own port.
type aiSessionOps struct {
	door   aiSessionDoor
	reader aiSessionReader
}

// aiSessionReader is the broker's read and exec surface, satisfied by the session manager.
type aiSessionReader interface {
	GetAllSessions() []domain.ConnectionSession
	GetState(sessionID string) (domain.ConnectionSession, error)
	ExecContext(ctx context.Context, sessionID, cmd string, maxOutput int) (domain.AIExecResult, error)
	GetRemoteFS(sessionID string) (domain.RemoteFS, error)
}

func (o aiSessionOps) OpenSession(_ context.Context, connectionID string) (string, error) {
	// The context is dropped because the door it goes through is the Wails handler, which takes
	// the request context from the app itself; the broker's cancellation does not reach a session
	// that is meant to outlive the chat turn that opened it.
	return o.door.OpenSession(connectionID)
}

func (o aiSessionOps) CloseSession(sessionID string) error { return o.door.CloseSession(sessionID) }

func (o aiSessionOps) GetAllSessions() []domain.ConnectionSession { return o.reader.GetAllSessions() }

func (o aiSessionOps) GetState(sessionID string) (domain.ConnectionSession, error) {
	return o.reader.GetState(sessionID)
}

func (o aiSessionOps) ExecContext(ctx context.Context, sessionID, cmd string, maxOutput int) (domain.AIExecResult, error) {
	return o.reader.ExecContext(ctx, sessionID, cmd, maxOutput)
}

func (o aiSessionOps) GetRemoteFS(sessionID string) (domain.RemoteFS, error) {
	return o.reader.GetRemoteFS(sessionID)
}

// aiProtocolScopes is the two registry facts the peer trust store is keyed by: which plugin owns a
// connection protocol (the trust scope, the same one the capability gate records under), and what
// port that protocol defaults to when the saved connection leaves it unset. The plugin registry
// satisfies it; the AI gate reads it and writes nothing, so the broker still reaches no plugin.
type aiProtocolScopes interface {
	PluginIDForProtocol(protocol string) (string, error)
	DefaultPortForProtocol(protocol string) (int, bool)
}

// aiPeerTrust answers the broker's non-SSH half of "has the user verified this peer before": an RDP
// connector never writes an OpenSSH known_hosts line, so the SSH lookup reports a machine the user
// connects to weekly as never verified. The entry the human's own connect stored - through the
// trust dialog the connector raises - is what this answers with: scope is the owning connector
// plugin, subject is the host:port usecase.PeerTrustSubject derives, i.e. exactly the pair the
// connector checked, so the AI asks about the same identity the user confirmed and no other.
type aiPeerTrust struct {
	repo   domain.PeerTrustRepository
	scopes aiProtocolScopes
}

func (p aiPeerTrust) HasTrustedPeer(conn *domain.Connection) (bool, error) {
	scope, err := p.scopes.PluginIDForProtocol(conn.GetProtocol())
	if err != nil {
		return false, fmt.Errorf("resolve the connector that owns %q: %w", conn.GetProtocol(), err)
	}
	subject, err := usecase.PeerTrustSubject(conn, p.scopes)
	if err != nil {
		return false, err
	}
	entry, err := p.repo.Find(scope, subject)
	if err != nil {
		return false, fmt.Errorf("read the peer trust store: %w", err)
	}
	// An entry with no material cannot match anything a connector presents, and treating its
	// presence as trust would let a broken row open a door.
	return entry != nil && len(entry.Material) > 0, nil
}

// aiKnownHosts answers the broker's one question - has this host's key been verified before - out
// of the vault's known_hosts list.
//
// The comparison is domain.KnownHostMatches and not a string equality, because OpenSSH writes
// hashed host fields when HashKnownHosts is on and a hashed field can never textually equal the
// host it designates. An equality check would report every host in such a file as unknown and
// refuse the connect of a machine the user has already trusted, which reads to the user as the
// application losing knowledge they never removed.
type aiKnownHosts struct {
	repo domain.KnownHostsRepository
}

func (k aiKnownHosts) HasKnownHost(hostPort string) (bool, error) {
	entries, err := k.repo.List()
	if err != nil {
		return false, fmt.Errorf("read the known host list: %w", err)
	}
	for _, entry := range entries {
		if domain.KnownHostMatches(entry.Host, hostPort) {
			return true, nil
		}
	}
	return false, nil
}

// aiStagingDirs creates the directory one session's downloads land in.
//
// The mode is this adapter's promise, not the broker's: internal/usecase may not create anything
// on disk (ADR-007), and the host-filesystem port the file manager uses creates directories at
// 0755 because that is the mode a person browsing their own disk expects. A staging directory
// holds what an agent pulled off a remote machine into this user's profile without anybody naming
// the file, so it stays readable by its owner alone.
type aiStagingDirs struct{}

func (aiStagingDirs) CreateStagingDir(dirPath string) error {
	return os.MkdirAll(dirPath, 0o700)
}
