package domain

import "errors"

// AIDoor names which of the two entry points asked for an operation: the in-app chat panel, or an
// external harness over MCP. It is an origin tag, not a privilege — the scoping rules and the audit
// trail read it, and no authorization decision is made on the basis of which door asked, because a
// door able to claim it were the other one would be the bypass.
type AIDoor string

const (
	AIDoorChat AIDoor = "chat"
	AIDoorMCP  AIDoor = "mcp"
)

// AIOrigin is who asked, and what local ground they stand on. LocalRoot is the only local directory
// that door may read uploads from — the file manager's directory for a chat panel, the harness's
// working directory for the MCP bridge — so the model is never handed a free local path.
type AIOrigin struct {
	Door      AIDoor
	SessionID string
	LocalRoot string
}

// AITarget is what an operation names rather than what it holds: an open session, or a connection an
// open was allowed to start. Nothing credential-shaped is reachable through it, which is the whole
// point — the model names a target and the core resolves the credentials when it dials.
type AITarget struct {
	SessionID      string
	ConnectionID   string
	ConnectionName string
	Protocol       string
	Open           bool
}

// AISavedConnection is one row of the saved-connection listing an AI door reads before it can
// name one to open: id, label and address - the same facts the sidebar itself draws, and nothing
// credential-shaped. Connection carries credential references and plugin fields whose contents a
// save may have put there; this row cannot carry either, because it rides into the provider's
// context.
type AISavedConnection struct {
	ConnectionID string `json:"connectionId"`
	Name         string `json:"name"`
	Host         string `json:"host"`
	Protocol     string `json:"protocol"`
}

// AIExecResult carries a failing command's output as well as its exit code. A non-zero exit is the
// ordinary case for an agent, not an error to be collapsed into an empty string, and Truncated says
// so explicitly when the output was cut at the cap rather than ending on its own.
type AIExecResult struct {
	Output    string
	ExitCode  int
	Truncated bool
}

// AIExecOutputLimit is the hard bound on how many bytes of command output an exec tool collects:
// the same 256 KiB the plugin frame already uses (ADR-025 §9). One number, declared next to the
// result it bounds, because the chat door, the MCP door and every tool must cut at the same place
// — a bound that differs per door is a bound injected instructions can shop for.
const AIExecOutputLimit = 1 << 18

// AIOpClass is the policy class of a tool: read tools run in every confirmation mode, write tools go
// through the mode's check. Download counts as write, because it writes local state the harness
// directs.
type AIOpClass string

const (
	AIOpRead  AIOpClass = "read"
	AIOpWrite AIOpClass = "write"
)

// AIVerdict is how the policy check answered. Manual is not a decision but a hand-off: it sends the
// action to the in-app dialog, and a guard model that cannot be reached or answers with something
// unparseable produces it rather than a pass.
type AIVerdict string

const (
	AIVerdictAllow  AIVerdict = "allow"
	AIVerdictDeny   AIVerdict = "deny"
	AIVerdictManual AIVerdict = "manual"
)

// AIOpAudit is one broker call as the audit log records it, refused calls included — a denial is the
// entry worth reading afterwards. Detail carries a human-readable reason without secret material and
// without command payloads; the argument digest an auditor can compare against lives with the writer,
// not here.
type AIOpAudit struct {
	Origin       AIOrigin
	Tool         string
	Class        AIOpClass
	SessionID    string
	ConnectionID string
	Verdict      AIVerdict
	Denied       bool
	Detail       string
}

// ErrAINotEnabled answers every AI call while the master switch is off. The wording is what the model
// is allowed to relay to the user: a structural reason, no internals.
var ErrAINotEnabled = errors.New("AI operations are disabled in settings")

// ErrAIVaultLocked answers every AI call while the vault is locked. It is separate from
// ErrAINotEnabled because the remedy differs: one is a setting, the other is unlocking.
var ErrAIVaultLocked = errors.New("AI operations require an unlocked vault")

// ErrAINewConnectionsDisabled refuses an open_session the setting does not allow. The default is off,
// so this is the expected answer to an injected pivot toward a machine the user never opened.
var ErrAINewConnectionsDisabled = errors.New("AI may not open new connections; enable it in settings")

// ErrAIHostKeyUnknown refuses an AI-originated connect to a host whose key is not in known_hosts.
// Auto-trust is never available, and an interactive host-key prompt with nobody at a keyboard is a
// stall rather than a boundary, so the verification has to have happened in a normal session first.
var ErrAIHostKeyUnknown = errors.New("host key is not known yet; connect once manually first")

// ErrAIChannelUnavailable refuses exec, the file tools and their kind on a session whose protocol
// never had such a channel - an RDP embed session has a picture of a desktop, not a shell or an SFTP
// subsystem. The session layer reports a missing channel as "session not found", which for a live
// session tells the model the tab vanished; it then closes and reopens the tab and fails again,
// exactly the loop a truthful refusal is meant to stop.
var ErrAIChannelUnavailable = errors.New("this session's protocol has no command or file channel")

// ErrAITargetNotAllowed is the scope refusal: the session belongs to someone else's window, or to no
// window this door is bound to. It answers the same way whatever the target was, so ids cannot be
// probed through it.
var ErrAITargetNotAllowed = errors.New("that target is outside the scope of this AI door")

// ErrAIConfirmDenied means a user saw the action and refused it. It is kept apart from the timeout
// because the two say different things to the person reading the audit log afterwards, and the model
// relays a different reason.
var ErrAIConfirmDenied = errors.New("the user declined this AI action")

// ErrAIConfirmTimeout is a deny by absence: the user was not there to answer, and an unanswered
// confirmation is never consent.
var ErrAIConfirmTimeout = errors.New("user confirmation timed out")

// ErrNoAIPendingConfirm answers an answer that belongs to no open prompt: the request id is stale,
// already answered, already expired, or arrived from a window that was not the one asked. It is one
// error for all of those so an open request id cannot be probed through the difference.
var ErrNoAIPendingConfirm = errors.New("no pending AI confirmation for that request")

// ErrAIPathOutsideRoot refuses a local path escaping the root the asking door stands on. The jail is
// enforced by the filesystem zone port that owns that root; this is the error that arrives when a
// model names a path outside it.
var ErrAIPathOutsideRoot = errors.New("path is outside the directory this AI door may reach")
