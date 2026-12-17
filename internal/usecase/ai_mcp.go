package usecase

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"

	"xquakshell/internal/domain"
)

// AIMCP is the MCP door: the thin layer between the harness wire protocol and the operations
// broker. Everything that decides - scope, confirmation mode, path roots, audit - stays in the
// broker, shared with the chat door line for line; this file only turns one wire vocabulary into
// broker calls and maps broker failures back onto sentences a harness can relay. A door that kept
// its own policy copy is the second, weaker path to a session this design exists to prevent.
type AIMCP struct {
	broker     mcpBrokerOps
	settings   mcpSettingsReader
	token      func() string
	appVersion string
}

// mcpBrokerOps is exactly the broker surface an MCP request can reach. *AIBroker satisfies it;
// naming the methods here rather than passing *AIBroker keeps a future broker method out of the
// harness's reach until someone decides it belongs there.
type mcpBrokerOps interface {
	ListTargets(ctx context.Context, o domain.AIOrigin) ([]domain.AITarget, error)
	Exec(ctx context.Context, o domain.AIOrigin, sessionID, command string) (domain.AIExecResult, error)
	RemoteList(ctx context.Context, o domain.AIOrigin, sessionID, remotePath string) ([]domain.RemoteNode, error)
	RemoteRead(ctx context.Context, o domain.AIOrigin, sessionID, remotePath string) ([]byte, error)
	Upload(ctx context.Context, o domain.AIOrigin, sessionID, localPath, remotePath string) error
	Download(ctx context.Context, o domain.AIOrigin, sessionID, remotePath string) (string, error)
	OpenSession(ctx context.Context, o domain.AIOrigin, connectionID string) (string, error)
	CloseSession(ctx context.Context, o domain.AIOrigin, sessionID string) error
	ListConnections(ctx context.Context) ([]domain.AISavedConnection, error)
}

// mcpSettingsReader is the settings read the door needs for exactly one thing: refusing a tool
// call with the structured vault-locked sentence before a single broker call is attempted, so a
// locked vault produces a refusal and not a broker attempt with an audit-shaped failure per call.
// Policy itself is never decided here - the broker re-checks everything it enforces anyway.
type mcpSettingsReader interface {
	GetSettings() (domain.AppSettings, error)
}

// AIMCPPairingInfo is what the pairing block in Settings shows: where the endpoint file lives,
// the token a harness must present, and the configuration snippet to paste into the harness. The
// token is a pairing secret for a loopback port and is shown on purpose - the user has to copy
// it - but it never enters an audit row or a log line.
type AIMCPPairingInfo struct {
	EndpointFile string
	Token        string
	Snippet      string
}

// AIBridgeController is the pairing lifecycle the composition root implements: the listener is an
// infra socket, the endpoint file is an on-disk promise of the root, and only the request
// decisions live here. Declaring the port in this package is what lets the settings handlers
// reach the pairing without presentation importing infra.
type AIBridgeController interface {
	Pairing() AIMCPPairingInfo
	RotateToken() error
	SyncFromSettings() error
	Stop()
}

type AIMCPConfig struct {
	Broker     mcpBrokerOps
	Settings   mcpSettingsReader
	Token      func() string
	AppVersion string
}

func NewAIMCP(cfg AIMCPConfig) *AIMCP {
	return &AIMCP{broker: cfg.Broker, settings: cfg.Settings, token: cfg.Token, appVersion: cfg.AppVersion}
}

// mcpLockedVaultSentence is what a harness sees for every tool call while the vault is locked.
// The wording is deliberately target-shaped rather than store-shaped: a harness relays this to an
// agent, and "no AI targets available" is the consequence the agent acts on, while "vault" is the
// half the user has to fix in the application window.
const mcpLockedVaultSentence = "vault locked; no AI targets available"

// HandleRequest enforces the hello before it lets any method run. The token compare is
// constant-time because the token is the whole boundary between another local process and the
// user's open sessions. The version check answers the hello method even on a skew on purpose: the
// acknowledgement is what lets the bridge print "bridge vX built for app vY" instead of failing
// with a bare exit code, and every method after the hello is cut.
func (m *AIMCP) HandleRequest(ctx context.Context, hello domain.AIMCPHello, req domain.AIMCPRequest) (any, *domain.AIMCPError) {
	if hello.Proto != domain.AIMCPProto {
		return nil, &domain.AIMCPError{
			Message:    fmt.Sprintf("unsupported protocol %q; this application speaks %s", hello.Proto, domain.AIMCPProto),
			Disconnect: true,
		}
	}
	want := ""
	if m.token != nil {
		want = m.token()
	}
	// An unset pairing token refuses even an empty hello token: ConstantTimeCompare("","") is 1,
	// and a door that never generated a token has nothing it can authorize.
	if want == "" || subtle.ConstantTimeCompare([]byte(hello.Token), []byte(want)) != 1 {
		return nil, &domain.AIMCPError{Message: "pairing token refused", Disconnect: true}
	}
	if req.Method == domain.AIMethodHello {
		return map[string]any{"proto": domain.AIMCPProto, "appVersion": m.appVersion}, nil
	}
	if hello.AppVersion != m.appVersion {
		return nil, &domain.AIMCPError{
			Message:    fmt.Sprintf("version skew: the harness speaks for app %s, this application is %s", hello.AppVersion, m.appVersion),
			Disconnect: true,
		}
	}
	switch req.Method {
	case domain.AIMethodToolsList:
		// The harness is offered exactly the chat door's list: two advertised tool sets would be
		// two policies, and the audit rows and broker checks only ever speak one.
		return map[string]any{"tools": AIToolDefs()}, nil
	case domain.AIMethodToolsCall:
		return m.callTool(ctx, hello, req), nil
	default:
		// No default arm routes anything; an unknown method is answered, and a correctly paired
		// connection survives the mistake.
		return nil, &domain.AIMCPError{Message: fmt.Sprintf("unknown method %q", req.Method)}
	}
}

// callTool decodes the harness's arguments into the one shape every advertised tool shares and
// routes by the same tool-name constants the chat door and the audit rows use.
func (m *AIMCP) callTool(ctx context.Context, hello domain.AIMCPHello, req domain.AIMCPRequest) any {
	if m.settings != nil {
		if _, err := m.settings.GetSettings(); err != nil && errors.Is(err, domain.ErrVaultLocked) {
			return map[string]any{"error": mcpLockedVaultSentence}
		}
	}
	var args struct {
		SessionID    string `json:"sessionId"`
		Command      string `json:"command"`
		Path         string `json:"path"`
		LocalPath    string `json:"localPath"`
		RemotePath   string `json:"remotePath"`
		ConnectionID string `json:"connectionId"`
	}
	if len(req.Params.Arguments) > 0 {
		if err := decodeToolArgs(string(req.Params.Arguments), &args); err != nil {
			return map[string]any{"error": err.Error()}
		}
	}
	// The origin is three facts and nothing else: the door tag, the session this call named
	// (empty means "no target named", which the broker's own scope check refuses), and the local
	// root the hello carried. MCPRootEnabled off means that root is not honoured - the broker's
	// doorLocalRoot answers with the standard no-local-directory refusal, exactly as for chat.
	o := domain.AIOrigin{Door: domain.AIDoorMCP, SessionID: args.SessionID, LocalRoot: hello.LocalRoot}

	switch req.Params.Name {
	case aiToolListTargets:
		targets, err := m.broker.ListTargets(ctx, o)
		return mcpPayloadOrError(err, func() any { return map[string]any{"targets": targets} })
	case aiToolListConnections:
		conns, err := m.broker.ListConnections(ctx)
		return mcpPayloadOrError(err, func() any { return map[string]any{"connections": conns} })
	case aiToolExec:
		res, err := m.broker.Exec(ctx, o, args.SessionID, args.Command)
		return mcpPayloadOrError(err, func() any { return map[string]any{"result": res} })
	case aiToolRemoteList:
		nodes, err := m.broker.RemoteList(ctx, o, args.SessionID, args.Path)
		return mcpPayloadOrError(err, func() any { return map[string]any{"result": nodes} })
	case aiToolRemoteRead:
		data, err := m.broker.RemoteRead(ctx, o, args.SessionID, args.Path)
		// Base64 because the file is bytes and the wire is JSON; a harness that wants text has
		// the byte count under a key of its own to decode against.
		return mcpPayloadOrError(err, func() any { return map[string]any{"contentBase64": data} })
	case aiToolUpload:
		err := m.broker.Upload(ctx, o, args.SessionID, args.LocalPath, args.RemotePath)
		return mcpPayloadOrError(err, func() any { return map[string]any{"ok": true} })
	case aiToolDownload:
		localPath, err := m.broker.Download(ctx, o, args.SessionID, args.RemotePath)
		return mcpPayloadOrError(err, func() any { return map[string]any{"localPath": localPath} })
	case aiToolOpenSession:
		sessionID, err := m.broker.OpenSession(ctx, o, args.ConnectionID)
		return mcpPayloadOrError(err, func() any { return map[string]any{"sessionId": sessionID} })
	case aiToolCloseSession:
		err := m.broker.CloseSession(ctx, o, args.SessionID)
		return mcpPayloadOrError(err, func() any { return map[string]any{"ok": true} })
	default:
		return map[string]any{"error": fmt.Sprintf("unknown tool %q; call tools/list for the advertised names", req.Params.Name)}
	}
}

func mcpPayloadOrError(err error, payload func() any) any {
	if err != nil {
		return map[string]any{"error": mcpErrorSentence(err)}
	}
	return payload()
}

// mcpErrorSentence maps a broker failure onto what a harness may relay. The domain sentinels are
// already written as user-facing sentences (that is what the chat door relays too), so most of
// this table passes them through; anything not on the list stays in the log, because the broker's
// wrapped causes name files, sessions and wiring states a harness has no business relaying.
func mcpErrorSentence(err error) string {
	switch {
	case errors.Is(err, domain.ErrVaultLocked), errors.Is(err, domain.ErrAIVaultLocked):
		return mcpLockedVaultSentence
	case errors.Is(err, domain.ErrAINotEnabled),
		errors.Is(err, domain.ErrAITargetNotAllowed),
		errors.Is(err, domain.ErrAINewConnectionsDisabled),
		errors.Is(err, domain.ErrAIHostKeyUnknown),
		errors.Is(err, domain.ErrAIConfirmDenied),
		errors.Is(err, domain.ErrAIConfirmTimeout),
		errors.Is(err, domain.ErrAIPathOutsideRoot),
		errors.Is(err, domain.ErrNoAIPendingConfirm),
		errors.Is(err, domain.ErrSessionNotFound),
		errors.Is(err, domain.ErrConnectionNotFound):
		return err.Error()
	default:
		slog.Warn("AI MCP tool failed with an unmapped error", "err", err)
		return "the operation failed; xQuakShell's audit log records why"
	}
}
