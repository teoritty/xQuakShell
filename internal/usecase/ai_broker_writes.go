package usecase

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"xquakshell/internal/domain"
)

// The tool names the audit rows are keyed by. They are constants rather than literals at the call
// sites because the audit view filters on these words and the tool definitions handed to the model
// have to spell the same ones: a row whose tool name drifted from the tool the user was shown is
// evidence that no longer describes the act it records.
const (
	aiToolExec       = "exec"
	aiToolRemoteList = "remote_list"
	aiToolRemoteRead = "remote_read"
	aiToolUpload     = "upload"
	aiToolDownload   = "download"
)

// aiMaxReadBytes caps a remote file read that is about to be put into a model's context at 64 KiB. It
// is deliberately below AIExecOutputLimit: command output is already cut by the executor before it
// reaches here, while this read pulls a whole file into memory, and a file large enough to make that
// expensive is a file the model cannot read usefully in any case.
const aiMaxReadBytes = 1 << 16

// These two name wiring states, not user decisions. Reporting either one as ErrAIConfirmDenied would
// tell the model, and through it the user, that somebody refused an action - when in fact nobody was
// asked, which is the difference between a policy working and a policy that silently stopped existing.
var (
	errAIConfirmUnwired   = errors.New("AI confirmation dialog is not wired")
	errAITransfersUnwired = errors.New("AI file transfer is not wired")
)

// transferOps is the slice of the transfer service the AI tools may reach. *TransferService satisfies
// it; naming the two methods here instead of holding the service keeps the broker from reaching the
// recursive and batch operations that are not this feature's to call.
type transferOps interface {
	Upload(ctx context.Context, sessionID, localPath, remotePath string, onProgress TransferProgressFunc) error
	Download(ctx context.Context, sessionID, remotePath, localDir string, onProgress TransferProgressFunc) error
}

// aiToolCall is one tool invocation in the shape the gate, the dialog and the audit row all read.
// Grouping these strings into one value keeps the shared front half of every tool a three-parameter
// method instead of a six-parameter one, and it is the same value read by three different consumers:
// at a call site that swapped the argument text for the session id the compiler stays quiet while the
// dialog shows an id where a command should be.
type aiToolCall struct {
	origin    domain.AIOrigin
	sessionID string
	tool      string
	argsText  string
	// targetLabel names the target in the dialog when the call has no session to look one up from.
	// open_session is that call: the tab it is about does not exist yet, so the only name worth
	// showing the user is the saved connection's.
	targetLabel string
	// needsChannel marks the calls that act through the SSH command and file channels. The gate that
	// reads it refuses a connector protocol (RDP and friends) before the user is asked anything:
	// there is no channel to run the command on, and a dialog would promise an action that cannot
	// exist. close_session is not such a call - ending a desktop tab works whatever protocol owns it.
	needsChannel bool
}

// refuse writes the row for a call that never reached its service and returns the reason to the
// caller. Every early exit shares this shape: a refusal is the entry an investigation reads, so it
// has to be recorded whether it came from the door's scope, the policy, or a wiring state that makes
// the operation impossible.
func (b *AIBroker) refuse(op domain.AIOpAudit, detail string, err error) error {
	op.Denied = true
	op.Detail = detail
	b.recordAudit(op)
	return err
}

// authorize runs the pipeline every broker call shares before it touches a session: the master gate
// and the door's scope, the class policy for the confirmation mode, and - for a manual verdict - the
// user's answer. It returns the audit row the tool completes and writes after its own work, and an
// error when the call may not proceed. A call that returns an error has already left its denial row,
// so no tool has to remember to write one on its refusal path.
//
// The settings are read again here after checkAccess has read them, rather than passed along. That is
// the honest order: the second read is what supplies the confirmation mode, and a vault that locked
// in between stops the call instead of running it on a mode that is no longer the user's choice.
func (b *AIBroker) authorize(ctx context.Context, call aiToolCall, cls domain.AIOpClass) (domain.AIOpAudit, error) {
	op := domain.AIOpAudit{Origin: call.origin, Tool: call.tool, Class: cls, SessionID: call.sessionID}
	if err := b.checkAccess(call.origin, call.sessionID); err != nil {
		op.Verdict = domain.AIVerdictDeny
		return op, b.refuse(op, "target is outside this door's scope", err)
	}
	ai, err := b.enabledSettings()
	if err != nil {
		op.Verdict = domain.AIVerdictDeny
		return op, b.refuse(op, "AI is not available", err)
	}
	if call.needsChannel {
		if err := b.channelGate(call.sessionID); err != nil {
			op.Verdict = domain.AIVerdictDeny
			return op, b.refuse(op, "the target protocol has no command or file channel", err)
		}
	}
	return b.confirmStep(ctx, call, op, ai)
}

// channelGate asks whether the target session's protocol has the SSH command and file channels at
// all. A connector protocol - RDP, anything a plugin session bridge owns - has neither, and the
// session layer answers a missing channel with "session not found": for a live desktop tab that
// sentence is false, and a model that believes it spends its turns closing the session, reopening
// it and failing again. Refusing by protocol says what is actually true and ends the loop.
func (b *AIBroker) channelGate(sessionID string) error {
	info, err := b.sessions.GetState(sessionID)
	if err != nil {
		return err
	}
	if p := info.Protocol; p != "" && p != domain.ProtocolSSH {
		return domain.ErrAIChannelUnavailable
	}
	return nil
}

// confirmStep applies the class policy for the user's confirmation mode and, when the policy puts the
// call in front of a human, waits for that answer. authorize and the local tools share it so that the
// fail-closed rules - a dialog that is not wired, a dialog nobody answered - exist once, where a reader
// can see that no tool has a path around them.
func (b *AIBroker) confirmStep(ctx context.Context, call aiToolCall, op domain.AIOpAudit, ai domain.AISettings) (domain.AIOpAudit, error) {
	verdict := aiPolicyFor(ai.ConfirmationMode, op.Class)
	// The stop-list outranks the mode, but only for exec: bypass was bought with the master
	// password, and what it buys is "routine writes run without asking", not "the worst command
	// ever typed runs without asking". Only the executed command is matched - the model may
	// explain a dangerous command in its answer all it wants, what is gated is the act.
	if verdict != domain.AIVerdictManual && call.tool == aiToolExec {
		if pinned, hit := domain.MatchesAlwaysConfirm(ai.AlwaysConfirmCommands, call.argsText); hit {
			verdict = domain.AIVerdictManual
			op.Detail = "pinned by always-confirm pattern: " + pinned
		}
	}
	op.Verdict = verdict
	if verdict != domain.AIVerdictManual {
		return op, nil
	}
	if b.confirm == nil || b.confirmUI == nil {
		return op, b.refuse(op, "no confirmation dialog is wired", errAIConfirmUnwired)
	}

	label := call.targetLabel
	if label == "" {
		label = b.sessionLabel(call.sessionID)
	}
	allow, err := b.confirm.Ask(ctx, AIConfirmQuestion{
		Origin:      call.origin.Door,
		Tool:        call.tool,
		ArgsText:    call.argsText,
		TargetLabel: label,
		SessionID:   call.sessionID,
	}, b.confirmUI)
	if allow {
		return op, nil
	}
	// A plain refusal is the one denial Ask reports without an error, and it is the only one that gets
	// ErrAIConfirmDenied: a timeout or a cancellation already carries the reason the model should hear.
	if err == nil {
		err = domain.ErrAIConfirmDenied
	}
	detail := "the user declined"
	if errors.Is(err, domain.ErrAIConfirmTimeout) {
		detail = "nobody answered before the deadline"
	} else if !errors.Is(err, domain.ErrAIConfirmDenied) {
		detail = "the request went away before an answer"
	}
	return op, b.refuse(op, detail, err)
}

// sessionLabel names the target for the dialog: the connection name the user reads in the tab bar, or
// the session id when the session has already gone away. A call can still be sitting in front of the
// user after its tab closed, and that dialog has to keep saying which machine it is about.
func (b *AIBroker) sessionLabel(sessionID string) string {
	if sess, err := b.sessions.GetState(sessionID); err == nil && sess.ConnectionName != "" {
		return sess.ConnectionName
	}
	return sessionID
}

// Exec runs one command on an open session and reports what it produced.
//
// A non-zero exit is a result, not a failure: the output and the exit code travel back untouched and
// no error is invented for them. Turning a failed command into an error tells the model the command
// produced nothing, and the user watches it retry the same failing command with no idea why.
func (b *AIBroker) Exec(ctx context.Context, o domain.AIOrigin, sessionID, command string) (domain.AIExecResult, error) {
	op, err := b.authorize(ctx, aiToolCall{origin: o, sessionID: sessionID, tool: aiToolExec, argsText: command, needsChannel: true}, domain.AIOpWrite)
	if err != nil {
		return domain.AIExecResult{}, err
	}
	res, execErr := b.sessions.ExecContext(ctx, sessionID, command, domain.AIExecOutputLimit)
	b.recordAudit(op)
	if execErr != nil {
		return domain.AIExecResult{}, fmt.Errorf("run remote command: %w", execErr)
	}
	return res, nil
}

// RemoteList returns one remote directory's entries. Read class, so it runs in every confirmation
// mode: this is how the model finds out what is there, and a dialog per listing trains the user to
// click through questions they never actually read.
func (b *AIBroker) RemoteList(ctx context.Context, o domain.AIOrigin, sessionID, remotePath string) ([]domain.RemoteNode, error) {
	op, err := b.authorize(ctx, aiToolCall{origin: o, sessionID: sessionID, tool: aiToolRemoteList, argsText: remotePath, needsChannel: true}, domain.AIOpRead)
	if err != nil {
		return nil, err
	}
	fs, fsErr := b.remoteFS(sessionID)
	if fsErr != nil {
		b.recordAudit(op)
		return nil, fsErr
	}
	nodes, err := fs.List(ctx, remotePath)
	b.recordAudit(op)
	if err != nil {
		return nil, fmt.Errorf("list remote directory: %w", err)
	}
	return nodes, nil
}

// RemoteRead returns a remote file's contents up to the read cap. The cap is passed to the filesystem
// port rather than checked afterwards, because the cost being bounded is the read itself.
func (b *AIBroker) RemoteRead(ctx context.Context, o domain.AIOrigin, sessionID, remotePath string) ([]byte, error) {
	op, err := b.authorize(ctx, aiToolCall{origin: o, sessionID: sessionID, tool: aiToolRemoteRead, argsText: remotePath, needsChannel: true}, domain.AIOpRead)
	if err != nil {
		return nil, err
	}
	fs, fsErr := b.remoteFS(sessionID)
	if fsErr != nil {
		b.recordAudit(op)
		return nil, fsErr
	}
	data, err := fs.ReadSmallFile(ctx, remotePath, aiMaxReadBytes)
	b.recordAudit(op)
	if err != nil {
		return nil, fmt.Errorf("read remote file: %w", err)
	}
	return data, nil
}

// Upload sends a local file to the remote host through the same transfer service the user's own file
// pane uses, so the concurrency limits, the cancel registry and the progress events are the ones the
// user can already see and stop. The progress callback is nil: no AI tool reports progress of its own
// in this build, and the transfer service treats a nil callback as "no listener".
//
// The local path is measured against the door's root before the dialog and before the transfer, and the
// transfer runs on the path that check resolved, so the row, the dialog and the bytes agree.
func (b *AIBroker) Upload(ctx context.Context, o domain.AIOrigin, sessionID, localPath, remotePath string) error {
	call := aiToolCall{origin: o, sessionID: sessionID, tool: aiToolUpload, argsText: localPath + " -> " + remotePath}
	op, ai, err := b.localGate(call)
	if err != nil {
		return err
	}
	local, err := checkLocalRoot(doorLocalRoot(o, ai), localPath)
	if err != nil {
		return b.refuse(op, "the local path leaves the directory this door stands on", err)
	}
	if err := b.channelGate(sessionID); err != nil {
		return b.refuse(op, "the target protocol has no command or file channel", err)
	}
	if op, err = b.confirmStep(ctx, call, op, ai); err != nil {
		return err
	}
	if b.transfers == nil {
		return b.refuse(op, "file transfer is not wired", errAITransfersUnwired)
	}
	transferErr := b.transfers.Upload(ctx, sessionID, local, remotePath, nil)
	b.recordAudit(op)
	if transferErr != nil {
		return fmt.Errorf("upload local file: %w", transferErr)
	}
	return nil
}

// Download copies a remote file into the staging directory of the session that asked and returns the
// path it wrote to, so a later turn can read the file back. The destination is nobody's choice but the
// broker's: not the path the model named, and not the directory the door stands on either - a download
// is app-owned state an agent produced, and one directory per session keeps it out of another
// connection's tools. The directory is created by the store that owns the data directory, at
// owner-only permissions, and only after the user agreed: a refusal leaves no directory behind.
func (b *AIBroker) Download(ctx context.Context, o domain.AIOrigin, sessionID, remotePath string) (string, error) {
	call := aiToolCall{origin: o, sessionID: sessionID, tool: aiToolDownload, argsText: remotePath}
	op, ai, err := b.localGate(call)
	if err != nil {
		return "", err
	}
	dir, err := b.stagingDirFor(sessionID)
	if err != nil {
		// Two different refusals, kept apart because an investigation reads the row: a build with no
		// data directory wired is a bug, a target id that would leave the staging root is an attempt.
		detail := "this target cannot be given a staging directory"
		if errors.Is(err, errAIStagingUnwired) {
			detail = "the AI staging directory is not wired"
		}
		return "", b.refuse(op, detail, err)
	}
	if err := b.channelGate(sessionID); err != nil {
		return "", b.refuse(op, "the target protocol has no command or file channel", err)
	}
	if op, err = b.confirmStep(ctx, call, op, ai); err != nil {
		return "", err
	}
	if b.transfers == nil {
		return "", b.refuse(op, "file transfer is not wired", errAITransfersUnwired)
	}
	mkdirErr := b.staging.CreateStagingDir(dir)
	if mkdirErr != nil {
		b.recordAudit(op)
		return "", fmt.Errorf("create the AI staging directory: %w", mkdirErr)
	}
	transferErr := b.transfers.Download(ctx, sessionID, remotePath, dir, nil)
	b.recordAudit(op)
	if transferErr != nil {
		return "", fmt.Errorf("download remote file: %w", transferErr)
	}
	return filepath.Join(dir, filepath.Base(remotePath)), nil
}

// remoteFS resolves the file channel of a live session. The cause is wrapped without the session id,
// because this text is what a model relays to the user.
func (b *AIBroker) remoteFS(sessionID string) (domain.RemoteFS, error) {
	fs, err := b.sessions.GetRemoteFS(sessionID)
	if err != nil {
		return nil, fmt.Errorf("open remote file channel: %w", err)
	}
	return fs, nil
}
