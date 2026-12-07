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

	verdict := aiPolicyFor(ai.ConfirmationMode, cls)
	op.Verdict = verdict
	if verdict != domain.AIVerdictManual {
		return op, nil
	}
	if b.confirm == nil || b.confirmUI == nil {
		return op, b.refuse(op, "no confirmation dialog is wired", errAIConfirmUnwired)
	}

	allow, err := b.confirm.Ask(ctx, AIConfirmQuestion{
		Origin:      call.origin.Door,
		Tool:        call.tool,
		ArgsText:    call.argsText,
		TargetLabel: b.sessionLabel(call.sessionID),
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

// requireLocalRoot refuses a local-path tool for a door that stands on no local directory. A chat
// panel with no file pane open and an MCP bridge with its root setting off both get here, and in both
// cases there is no directory the user ever agreed to let the model reach: substituting one (the
// working directory, or the destination's parent) would write somewhere no consent covers.
func (b *AIBroker) requireLocalRoot(o domain.AIOrigin, tool, sessionID string) error {
	if o.LocalRoot != "" {
		return nil
	}
	op := domain.AIOpAudit{
		Origin:    o,
		Tool:      tool,
		Class:     domain.AIOpWrite,
		SessionID: sessionID,
		Verdict:   domain.AIVerdictDeny,
	}
	return b.refuse(op, "this door has no local directory", domain.ErrAIPathOutsideRoot)
}

// Exec runs one command on an open session and reports what it produced.
//
// A non-zero exit is a result, not a failure: the output and the exit code travel back untouched and
// no error is invented for them. Turning a failed command into an error tells the model the command
// produced nothing, and the user watches it retry the same failing command with no idea why.
func (b *AIBroker) Exec(ctx context.Context, o domain.AIOrigin, sessionID, command string) (domain.AIExecResult, error) {
	op, err := b.authorize(ctx, aiToolCall{origin: o, sessionID: sessionID, tool: aiToolExec, argsText: command}, domain.AIOpWrite)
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
	op, err := b.authorize(ctx, aiToolCall{origin: o, sessionID: sessionID, tool: aiToolRemoteList, argsText: remotePath}, domain.AIOpRead)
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
	op, err := b.authorize(ctx, aiToolCall{origin: o, sessionID: sessionID, tool: aiToolRemoteRead, argsText: remotePath}, domain.AIOpRead)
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
func (b *AIBroker) Upload(ctx context.Context, o domain.AIOrigin, sessionID, localPath, remotePath string) error {
	if err := b.requireLocalRoot(o, aiToolUpload, sessionID); err != nil {
		return err
	}
	op, err := b.authorize(ctx, aiToolCall{origin: o, sessionID: sessionID, tool: aiToolUpload, argsText: localPath + " -> " + remotePath}, domain.AIOpWrite)
	if err != nil {
		return err
	}
	if b.transfers == nil {
		return b.refuse(op, "file transfer is not wired", errAITransfersUnwired)
	}
	transferErr := b.transfers.Upload(ctx, sessionID, localPath, remotePath, nil)
	b.recordAudit(op)
	if transferErr != nil {
		return fmt.Errorf("upload local file: %w", transferErr)
	}
	return nil
}

// Download copies a remote file into the local directory of the door that asked, and returns the path
// it wrote to so a later turn can read the file back. The destination is never the model's to choose:
// a model that picked its own local path would not need this tool, and the directory it picked is the
// one no user ever agreed to.
func (b *AIBroker) Download(ctx context.Context, o domain.AIOrigin, sessionID, remotePath string) (string, error) {
	if err := b.requireLocalRoot(o, aiToolDownload, sessionID); err != nil {
		return "", err
	}
	op, err := b.authorize(ctx, aiToolCall{origin: o, sessionID: sessionID, tool: aiToolDownload, argsText: remotePath}, domain.AIOpWrite)
	if err != nil {
		return "", err
	}
	if b.transfers == nil {
		return "", b.refuse(op, "file transfer is not wired", errAITransfersUnwired)
	}
	transferErr := b.transfers.Download(ctx, sessionID, remotePath, o.LocalRoot, nil)
	b.recordAudit(op)
	if transferErr != nil {
		return "", fmt.Errorf("download remote file: %w", transferErr)
	}
	return filepath.Join(o.LocalRoot, filepath.Base(remotePath)), nil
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
