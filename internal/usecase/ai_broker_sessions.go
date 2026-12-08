package usecase

import (
	"context"
	"errors"
	"fmt"

	"xquakshell/internal/domain"
)

// The two session tools are audited by these names, for the same reason the file-transfer ones are: the
// audit view filters on them and the tool definitions handed to the model have to spell the same words.
const (
	aiToolOpenSession  = "open_session"
	aiToolCloseSession = "close_session"
)

// These two name wiring states, not user decisions, and not a policy verdict either. Reporting an
// unwired host-key lookup as ErrAIHostKeyUnknown would send the user off to connect manually in order to
// fix a build; reporting it as ErrAIConfirmDenied would blame somebody for a decision they never saw.
var (
	errAIKnownHostsUnwired  = errors.New("AI host-key lookup is not wired")
	errAIConnectionsUnwired = errors.New("AI connection lookup is not wired")
)

// knownHostKeys answers whether this host has already been verified by a session the user started.
//
// It is a port rather than domain.KnownHostsRepository because that one verifies a key the caller is
// holding, and an AI-originated connect must never be the thing that first sees a key: the decision the
// broker needs is the prior one - has anybody verified this host at all. The adapter over the vault's
// known_hosts list belongs to the composition root, and it compares against domain.KnownHostMatches so
// that hashed entries still answer.
type knownHostKeys interface {
	HasKnownHost(host string) (bool, error)
}

// aiConnectionReader is the read of one saved connection's address. *VaultService satisfies it; naming
// the one method here keeps the broker from reaching the save, delete and reorder half of that service,
// which no AI tool has any business calling.
type aiConnectionReader interface {
	GetConnection(ctx context.Context, id string) (*domain.Connection, error)
}

// OpenSession opens a connection the user has already saved, and only that one.
//
// Three gates run before anything is dialed, in the order that costs least and refuses most: the door's
// scope, then allowNewConnections - off by default, and the pivot an injected model wants first - then
// the host key. The known-hosts gate cannot be replaced by the confirmation dialog: a target
// confirmation and host verification are two different records, and letting the first stand in for the
// second is exactly the substitution strict host-key checking exists to prevent. So an unverified host
// is refused before a human is asked, which also means no half-open session is left parked waiting for
// a host-key answer nobody is going to give.
func (b *AIBroker) OpenSession(ctx context.Context, o domain.AIOrigin, connectionID string) (string, error) {
	// The target session id is left empty until the session exists: it is the row's target, not the
	// asking door's binding, and that binding already travels inside Origin. Filling it earlier would
	// have recordAudit resolve the connection from the panel's own tab and blame the wrong machine.
	op := domain.AIOpAudit{
		Origin:       o,
		Tool:         aiToolOpenSession,
		Class:        domain.AIOpWrite,
		ConnectionID: connectionID,
		Verdict:      domain.AIVerdictDeny,
	}
	if connectionID == "" {
		return "", b.refuse(op, "no target was named", domain.ErrAITargetNotAllowed)
	}
	if err := b.checkAccess(o, o.SessionID); err != nil {
		return "", b.refuse(op, "target is outside this door's scope", err)
	}
	ai, err := b.enabledSettings()
	if err != nil {
		return "", b.refuse(op, "AI is not available", err)
	}
	if !ai.AllowNewConnections {
		return "", b.refuse(op, "opening new connections is disabled in settings", domain.ErrAINewConnectionsDisabled)
	}
	conn, err := b.savedConnection(ctx, connectionID)
	if err != nil {
		return "", b.refuse(op, "the target connection cannot be read", err)
	}
	hostPort, err := targetHostPort(conn)
	if err != nil {
		return "", b.refuse(op, "the target connection has no verifiable host", err)
	}
	if err := b.hostKeyVerified(hostPort); err != nil {
		return "", b.refuse(op, "the host key has never been verified by a session the user started", err)
	}

	call := aiToolCall{
		origin: o, sessionID: o.SessionID, tool: aiToolOpenSession,
		argsText: connectionID, targetLabel: conn.Name,
	}
	if op, err = b.confirmStep(ctx, call, op, ai); err != nil {
		return "", err
	}
	sessionID, err := b.sessions.OpenSession(ctx, connectionID)
	if err != nil {
		b.recordAudit(op)
		return "", fmt.Errorf("open session: %w", err)
	}
	op.SessionID = sessionID
	b.recordAudit(op)
	return sessionID, nil
}

// CloseSession ends a session. It is a write: an agent that can end a tab can end the work somebody has
// open in it, and the person who owns the tab is the one who decides.
func (b *AIBroker) CloseSession(ctx context.Context, o domain.AIOrigin, sessionID string) error {
	call := aiToolCall{origin: o, sessionID: sessionID, tool: aiToolCloseSession, argsText: sessionID}
	op, err := b.authorize(ctx, call, domain.AIOpWrite)
	if err != nil {
		return err
	}
	closeErr := b.sessions.CloseSession(sessionID)
	b.recordAudit(op)
	if closeErr != nil {
		return fmt.Errorf("close session: %w", closeErr)
	}
	return nil
}

// savedConnection reads the connection the model named. A connection that is not on file answers with
// its own not-found cause, kept for the presentation layer to map, and nothing has been dialed by then.
func (b *AIBroker) savedConnection(ctx context.Context, connectionID string) (*domain.Connection, error) {
	if b.connections == nil {
		return nil, errAIConnectionsUnwired
	}
	conn, err := b.connections.GetConnection(ctx, connectionID)
	if err != nil {
		return nil, fmt.Errorf("read connection to open: %w", err)
	}
	if conn == nil {
		return nil, domain.ErrConnectionNotFound
	}
	return conn, nil
}

// targetHostPort is the host:port whose key a dialer would verify - the same spelling domain.HostPort
// gives every dialer, jump hop and known_hosts lookup, so the question the broker asks and the answer
// the store holds are about one name. A connection whose port cannot be resolved is refused rather than
// guessed at: a plugin connector's default port lives in its manifest, and a host whose address is not
// on file in the form a dialer would use is a host that cannot be verified.
func targetHostPort(conn *domain.Connection) (string, error) {
	host := conn.EffectiveHost()
	if host == "" {
		return "", fmt.Errorf("%w: the saved connection names no host", domain.ErrInvalidConnectionConfig)
	}
	port := conn.EffectivePort(nil)
	if port <= 0 {
		return "", fmt.Errorf("%w: the saved connection has no port to verify a host key against", domain.ErrInvalidConnectionConfig)
	}
	return domain.HostPort(host, port), nil
}

// hostKeyVerified fails closed in every direction: a store that cannot be read answers like a host that
// is not in it, because failing open is auto-trust reached through an error rather than through a
// setting, and an unwired lookup is refused as the wiring bug it is instead of being read as a verdict.
func (b *AIBroker) hostKeyVerified(hostPort string) error {
	if b.knownHosts == nil {
		return errAIKnownHostsUnwired
	}
	known, err := b.knownHosts.HasKnownHost(hostPort)
	if err != nil {
		return fmt.Errorf("look up the known host key: %w", err)
	}
	if !known {
		return domain.ErrAIHostKeyUnknown
	}
	return nil
}
