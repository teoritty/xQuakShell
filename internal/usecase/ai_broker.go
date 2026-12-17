package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"

	"xquakshell/internal/domain"
)

// sessionOps is the slice of the session layer the operations broker needs, declared here so the
// broker's reach is a fact a reader can see rather than a whole manager's surface it may call any
// part of. *SessionManager satisfies it.
type sessionOps interface {
	GetAllSessions() []domain.ConnectionSession
	GetState(sessionID string) (domain.ConnectionSession, error)
	OpenSession(ctx context.Context, connectionID string) (string, error)
	CloseSession(sessionID string) error
	ExecContext(ctx context.Context, sessionID, cmd string, maxOutput int) (domain.AIExecResult, error)
	GetRemoteFS(sessionID string) (domain.RemoteFS, error)
}

// aiAuditWriter is the broker's way to the audit log. Declared as a one-method port rather than a
// concrete *AuditService so the broker cannot reach the rest of that service - reading the log back
// into a model's context is not this type's job.
type aiAuditWriter interface {
	RecordAIOp(ctx context.Context, op domain.AIOpAudit) error
}

// AIBrokerConfig wires the broker. Transfers, Confirm, ConfirmUI, KnownHosts, Connections, Staging and
// DataDir are optional ports rather than required dependencies because a broker that only lists targets
// is a complete object, and a tool that finds the one it needs missing refuses rather than running
// unverified: an unwired KnownHosts is the case that matters, because failing open there is auto-trust
// reached through a missing wire instead of through a setting.
//
// KnownHosts answers whether a host key has already been verified, so that an AI-originated connect is
// never the first thing that sees a key. PeerTrust is the same question for the protocols a plugin
// connector owns (RDP and friends), whose trust lives in the vault's peer trust store rather than in
// an OpenSSH known_hosts line; an unwired one refuses a non-SSH open, because the missing wire must
// not read as a verdict either. Connections is the read of one saved connection's address -
// *VaultService satisfies it - and DataDir with Staging is where the download staging tree lives; the
// mode of that tree is the adapter's promise, not this package's.
type AIBrokerConfig struct {
	Settings    *SettingsService
	Sessions    sessionOps
	Audit       aiAuditWriter
	Transfers   transferOps
	Confirm     *AIConfirmPrompts
	ConfirmUI   AIConfirmUI
	KnownHosts  knownHostKeys
	PeerTrust   peerTrustGate
	Connections aiConnectionReader
	Staging     aiStagingStore
	DataDir     string
}

// AIBroker is the one place AI operations are decided, for both doors: the in-app chat panel and an
// external MCP harness. The doors stay thin because a second, weaker path to a session behind a
// session id is the bypass this design exists to avoid.
type AIBroker struct {
	settings    *SettingsService
	sessions    sessionOps
	audit       aiAuditWriter
	transfers   transferOps
	confirm     *AIConfirmPrompts
	confirmUI   AIConfirmUI
	knownHosts  knownHostKeys
	peerTrust   peerTrustGate
	connections aiConnectionReader
	staging     aiStagingStore
	dataDir     string
}

func NewAIBroker(cfg AIBrokerConfig) *AIBroker {
	return &AIBroker{
		settings:    cfg.Settings,
		sessions:    cfg.Sessions,
		audit:       cfg.Audit,
		transfers:   cfg.Transfers,
		confirm:     cfg.Confirm,
		confirmUI:   cfg.ConfirmUI,
		knownHosts:  cfg.KnownHosts,
		peerTrust:   cfg.PeerTrust,
		connections: cfg.Connections,
		staging:     cfg.Staging,
		dataDir:     cfg.DataDir,
	}
}

// enabledSettings is the gate every AI call runs before it looks at a target. It reads the settings
// through the vault rather than a cached flag, so a frontend that never told the user the switch was
// off still cannot get one operation through, and a vault that locked between two tool calls stops
// the next one.
//
// A locked vault answers separately from a disabled switch because the remedies are opposite: one is
// a setting the user changes, the other is unlocking. A vault failure that is not a lock is passed
// through as itself, because dressing a broken vault up as a locked one sends the user to a dialog
// that cannot fix it.
func (b *AIBroker) enabledSettings() (domain.AISettings, error) {
	st, err := b.settings.GetSettings()
	if err != nil {
		if errors.Is(err, domain.ErrVaultLocked) {
			return domain.AISettings{}, domain.ErrAIVaultLocked
		}
		return domain.AISettings{}, fmt.Errorf("read AI settings: %w", err)
	}
	if !st.AI.Enabled {
		return domain.AISettings{}, domain.ErrAINotEnabled
	}
	return st.AI, nil
}

// ListTargets is what a door may show the model about the user's sessions: labels, ids, protocol and
// whether the session can be acted on right now. Nothing credential-shaped is reachable through it -
// the model names a target and the core resolves the credentials when it dials.
//
// Only a ready session is offered as open. An errored or in-flight tab has no channel to run a tool
// on, and it is the same connection an open would resume, so it belongs with the unopened group and
// appears only when the user allowed AI to open connections.
//
// The context reaches nothing in this method: the settings read is an in-memory snapshot of an
// already decrypted vault and the listing is a registry snapshot, so there is no work for
// cancellation to reach, and naming the parameter _ is what says so out loud.
func (b *AIBroker) ListTargets(_ context.Context, o domain.AIOrigin) ([]domain.AITarget, error) {
	ai, err := b.enabledSettings()
	if err != nil {
		return nil, err
	}
	sessions := b.sessions.GetAllSessions()
	targets := make([]domain.AITarget, 0, len(sessions))
	for _, sess := range sessions {
		open := sess.State == domain.SessionReady
		if !open && !ai.AllowNewConnections {
			continue
		}
		targets = append(targets, domain.AITarget{
			SessionID:      sess.SessionID,
			ConnectionID:   sess.ConnectionID,
			ConnectionName: sess.ConnectionName,
			Protocol:       sess.Protocol,
			Open:           open,
		})
	}
	// The registry hands out a snapshot of a map, so the order arrives arbitrary. This listing is
	// what the model picks a target out of on every turn, so an unsorted one makes the same session
	// sit in a different place each time - and any door that numbers the list for the user would be
	// pointing at a different machine per turn.
	sort.Slice(targets, func(i, j int) bool {
		if targets[i].ConnectionName != targets[j].ConnectionName {
			return targets[i].ConnectionName < targets[j].ConnectionName
		}
		return targets[i].SessionID < targets[j].SessionID
	})
	return targets, nil
}

// checkAccess answers one question: is this target inside the asking door's scope? It runs the same
// gate as every other call, so a disabled switch or a locked vault refuses before scope is weighed.
//
// Scope is a property of the door and of the settings, never of what the request asked for, and the
// refusal is the same sentinel whatever the target was - a different answer per target would let the
// agent probe which session ids exist.
func (b *AIBroker) checkAccess(o domain.AIOrigin, sessionID string) error {
	ai, err := b.enabledSettings()
	if err != nil {
		return err
	}
	if sessionID == "" {
		return domain.ErrAITargetNotAllowed
	}
	// This is the one place the door itself is consulted, and it consults scope only: no policy or
	// privilege is decided on which door asked, because a door able to claim it were the other one
	// would be the bypass.
	switch o.Door {
	case domain.AIDoorMCP:
		return nil
	case domain.AIDoorChat:
		if ai.ChatScope == domain.AIChatScopeAll {
			return nil
		}
		// A chat panel whose own session id is empty has no tab to be bound to, so it may not name
		// one either: the binding is what authorises, and an absent binding authorises nothing.
		if o.SessionID != "" && o.SessionID == sessionID {
			return nil
		}
	default:
		// A caller that did not name its door is refused rather than guessed at. Reading an empty
		// door as "probably chat" would let a wiring bug reach whichever scope happens to be widest,
		// which is the claim of being another door that the paragraph above exists to forbid.
	}
	return domain.ErrAITargetNotAllowed
}

// recordAudit is the broker's only route to the audit sink. It resolves the connection id so the row
// can be filtered by connection, and it never fails an operation over a row it could not write or a
// session that went away in the meantime - the row about a session that died mid-operation is the
// one an investigation most wants.
//
// It takes the audit struct rather than seven positional arguments, which is what the peer-trust
// recorder in this package already does: five of those arguments were strings, and a call site that
// swaps two of them still compiles and writes a row that blames the wrong session.
func (b *AIBroker) recordAudit(op domain.AIOpAudit) {
	if b.audit == nil {
		return
	}
	if sess, err := b.sessions.GetState(op.SessionID); err == nil {
		op.ConnectionID = sess.ConnectionID
	}
	// The write is detached from the caller on purpose, the way the plugin audit writer detaches
	// its own: the row is the evidence that the operation happened, and a cancelled or failing tool
	// call is precisely the case an investigation cares about. Handing the cancelled context to the
	// writer would guarantee the one row about the interruption is the row that never lands.
	if err := b.audit.RecordAIOp(context.Background(), op); err != nil {
		slog.Warn("AI audit write failed", "tool", op.Tool, "sessionId", op.SessionID, "err", err)
	}
}
