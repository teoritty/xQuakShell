package usecase

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"xquakshell/internal/domain"
)

// The two session tools are audited by these names, for the same reason the file-transfer ones are: the
// audit view filters on them and the tool definitions handed to the model have to spell the same words.
// aiToolListConnections names the discovery half of "connect me to a saved host": the session registry
// says nothing about a connection that has never been opened, so without this listing a door standing
// with no session has no name to hand open_session.
const (
	aiToolOpenSession     = "open_session"
	aiToolCloseSession    = "close_session"
	aiToolListConnections = "list_connections"
)

// These two name wiring states, not user decisions, and not a policy verdict either. Reporting an
// unwired host-key lookup as ErrAIHostKeyUnknown would send the user off to connect manually in order to
// fix a build; reporting it as ErrAIConfirmDenied would blame somebody for a decision they never saw.
var (
	errAIKnownHostsUnwired  = errors.New("AI host-key lookup is not wired")
	errAIPeerTrustUnwired   = errors.New("AI peer-trust lookup is not wired")
	errAIConnectionsUnwired = errors.New("AI connection lookup is not wired")
)

// peerTrustGate answers the same prior question as knownHostKeys - has a session the user started
// already verified this remote identity - for the protocols that are not SSH. A plugin connector
// (RDP and friends) never writes an OpenSSH known_hosts line; its trust lives in the vault's peer
// trust store, scoped to the owning plugin and keyed by the host:port the connector was sent to.
// Asking known_hosts about an RDP host answers "unknown" forever, which refuses a machine the user
// connects to by hand every week.
type peerTrustGate interface {
	HasTrustedPeer(conn *domain.Connection) (bool, error)
}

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

// aiConnectionReader is the saved-connection read surface the broker needs: one connection's address
// for an open, and the list of what exists for discovery. *VaultService satisfies both; naming these
// two methods here keeps the broker from reaching the save, delete and reorder half of that service,
// which no AI tool has any business calling.
type aiConnectionReader interface {
	GetConnection(ctx context.Context, id string) (*domain.Connection, error)
	GetAllConnections(ctx context.Context) ([]domain.Connection, error)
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
	if err := b.checkOpenAccess(o); err != nil {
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
	if err := b.identityVerified(conn); err != nil {
		return "", b.refuse(op, "the remote identity has never been verified by a session the user started", err)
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

// checkOpenAccess is the door test for opening, not for acting. Session scope answers "may this
// door run things on that existing session"; an open creates one rather than running on one, and
// what authorises it is the allowNewConnections setting, the known-host gate and the confirmation,
// all enforced below - which is why a chat door standing without a session (the window-less dock)
// may connect: it has no binding to scope, but it bypasses none of those three either. A bridge
// door always names the session it answers to; an empty one is the wiring bug checkAccess already
// refuses. A door that did not name itself is refused rather than guessed at.
func (b *AIBroker) checkOpenAccess(o domain.AIOrigin) error {
	switch o.Door {
	case domain.AIDoorChat:
		return nil
	case domain.AIDoorMCP:
		if o.SessionID != "" {
			return nil
		}
	}
	return domain.ErrAITargetNotAllowed
}

// ListConnections is the discovery read for open_session: the connections the user has saved, as
// non-secret metadata rows. It carries the same gate as list_targets - AI enabled, vault readable
// - and adds nothing to the write path: the open itself still passes allowNewConnections, the
// known-host check, the confirmation and the audit row.
func (b *AIBroker) ListConnections(ctx context.Context) ([]domain.AISavedConnection, error) {
	if _, err := b.enabledSettings(); err != nil {
		return nil, err
	}
	if b.connections == nil {
		return nil, errAIConnectionsUnwired
	}
	conns, err := b.connections.GetAllConnections(ctx)
	if err != nil {
		return nil, fmt.Errorf("list saved connections: %w", err)
	}
	rows := make([]domain.AISavedConnection, 0, len(conns))
	for _, c := range conns {
		rows = append(rows, domain.AISavedConnection{
			ConnectionID: c.ID,
			Name:         c.Name,
			Host:         c.EffectiveHost(),
			Protocol:     c.Protocol,
		})
	}
	// Same reason list_targets sorts: this is the list the model picks a name out of on every
	// turn, and a map-order listing points at a different machine each time.
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Name != rows[j].Name {
			return rows[i].Name < rows[j].Name
		}
		return rows[i].ConnectionID < rows[j].ConnectionID
	})
	return rows, nil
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

// SessionLabel is the saved connection's display name behind a session id, for the chat history
// row. It answers the empty string for a closed or unknown session rather than an error: the label
// decorates a conversation that outlives the tab it was written in, and "no label" is a complete
// answer there.
func (b *AIBroker) SessionLabel(sessionID string) string {
	if b.sessions == nil {
		return ""
	}
	info, err := b.sessions.GetState(sessionID)
	if err != nil {
		return ""
	}
	return info.ConnectionName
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

// targetHostPort is the known_hosts name whose key a dialer would verify. It is domain.KnownHostField,
// not domain.HostPort: the SSH HostKeyCallback that stored the entry during a manual connect writes the
// default port as the bare host and other ports as [host]:port, and asking with the dial address instead
// searches for "host:22" among entries stored as "host" - which reports an already-verified host as
// unknown, exactly the false "connect once manually first" an AI open would hit while the user's own
// connection works. A connection whose port cannot be resolved is refused rather than guessed at: a
// plugin connector's default port lives in its manifest, and a host whose address is not on file in the
// form a dialer would use is a host that cannot be verified.
func targetHostPort(conn *domain.Connection) (string, error) {
	host := conn.EffectiveHost()
	if host == "" {
		return "", fmt.Errorf("%w: the saved connection names no host", domain.ErrInvalidConnectionConfig)
	}
	port := conn.EffectivePort(nil)
	if port <= 0 {
		return "", fmt.Errorf("%w: the saved connection has no port to verify a host key against", domain.ErrInvalidConnectionConfig)
	}
	return domain.KnownHostField(host, port), nil
}

// identityVerified asks the verification question in the terms the protocol actually uses. SSH has
// known_hosts; a plugin connector's protocol has the peer trust store, and the two stores are not
// interchangeable - asking one about the other's protocol reports a long-trusted machine as never
// verified. An unwired store for the protocol in play refuses as the wiring bug it is, exactly like
// an unwired known_hosts lookup: failing open on a missing wire would be auto-trust.
func (b *AIBroker) identityVerified(conn *domain.Connection) error {
	if conn.GetProtocol() != domain.ProtocolSSH {
		if b.peerTrust == nil {
			return errAIPeerTrustUnwired
		}
		trusted, err := b.peerTrust.HasTrustedPeer(conn)
		if err != nil {
			return fmt.Errorf("look up the trusted peer: %w", err)
		}
		if !trusted {
			return domain.ErrAIHostKeyUnknown
		}
		return nil
	}
	hostPort, err := targetHostPort(conn)
	if err != nil {
		return err
	}
	return b.hostKeyVerified(hostPort)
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
