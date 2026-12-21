package usecase

import (
	"context"
	"fmt"
	"io"
	"log/slog"

	"xquakshell/internal/domain"
	"xquakshell/internal/pkg/safego"
)

// aiExecSignalKILL is ssh.SIGKILL's wire value. The constant itself lives in
// golang.org/x/crypto/ssh, which usecase production code may not import; the port declares
// Signal's parameter as that package's signal type, so this untyped string is the same byte.
const aiExecSignalKILL = "KILL"

// execSessionOpener opens the remote command channel for one session. It is a field rather than a
// direct call because domain.SSHClient.NewSession answers with the concrete
// *golang.org/x/crypto/ssh.Session, which no test can fabricate: without this seam the
// cancellation and truncation behaviour of ExecContext — the parts an agent depends on — could
// only be exercised against a live sshd.
type execSessionOpener func(sessionID string) (domain.AIExecSession, error)

// openExecSessionViaRegistry is the production opener. It reaches the SSH client through
// GetSSHClient, the same accessor every other session IO path uses, so the registry lock
// discipline of ADR-009 is not re-implemented here.
func (s *SessionIOService) openExecSessionViaRegistry(sessionID string) (domain.AIExecSession, error) {
	client, err := s.GetSSHClient(sessionID)
	if err != nil {
		return nil, err
	}
	sess, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("open exec session for %s: %w", sessionID, err)
	}
	return sess, nil
}

// closeExecSession discards the session's Close error deliberately: by the time it runs the
// result has already been decided, and a channel that was already torn down reports an error
// there and nothing else.
func closeExecSession(sess domain.AIExecSession) {
	if err := sess.Close(); err != nil {
		slog.Warn("close exec session failed", "err", err)
	}
}

// execRead is one stream drained under the output cap.
type execRead struct {
	data      []byte
	truncated bool
	err       error
}

// readCapped reads at most limit+1 bytes, and the extra byte is the whole point: it is what
// separates output that happened to end on the limit from output the limit cut. Without the +1 an
// agent cannot tell a complete answer from a truncated one, and would reason on half a log.
func readCapped(r io.Reader, limit int) execRead {
	// A floor, not the policy: ExecContext already turns a non-positive maxOutput into
	// domain.AIExecOutputLimit, so a negative reaching here means a new caller that skipped that
	// normalization and would otherwise ask LimitReader for an infinite reader.
	if limit < 0 {
		limit = 0
	}
	b, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return execRead{data: b, err: err}
	}
	if len(b) > limit {
		return execRead{data: b[:limit], truncated: true}
	}
	return execRead{data: b}
}

// execOutcome is everything collected about one command that finished (or failed to).
type execOutcome struct {
	stdout  execRead
	stderr  execRead
	waitErr error
}

// awaitExec collects both streams and the exit status, giving up when ctx is done.
//
// All three waits run in their own goroutines and report into channels buffered at 1. The buffer
// is not an optimisation: a caller that has given up returns while a pipe read and Wait are still
// blocked, and an unbuffered send would leave those goroutines parked forever — one leaked pair
// per cancelled command, holding the session's buffers. Closing the session below is what
// releases the blocked reads, and they then land in a channel nobody is reading.
func awaitExec(ctx context.Context, sess domain.AIExecSession, stdout, stderr io.Reader, maxOutput int) (domain.AIExecResult, error) {
	outs := make(chan execRead, 1)
	errs := make(chan execRead, 1)
	waits := make(chan error, 1)
	safego.GoNamed("ai.exec.readStdout", func() { outs <- readCapped(stdout, maxOutput) })
	safego.GoNamed("ai.exec.readStderr", func() { errs <- readCapped(stderr, maxOutput) })
	safego.GoNamed("ai.exec.wait", func() { waits <- sess.Wait() })

	var got execOutcome
	for i := 0; i < 3; i++ {
		select {
		case o := <-outs:
			got.stdout = o
		case e := <-errs:
			got.stderr = e
		case w := <-waits:
			got.waitErr = w
		case <-ctx.Done():
			// Best effort. The deferred Close tears the channel down either way; a failed signal
			// only means the remote process is reaped by the connection instead of by us.
			if err := sess.Signal(aiExecSignalKILL); err != nil {
				slog.Warn("signal KILL on cancelled exec failed", "err", err)
			}
			return domain.AIExecResult{}, ctx.Err()
		}
	}
	if err := execStreamFailure(got); err != nil {
		return domain.AIExecResult{}, err
	}
	code, decided := execExitCode(got.waitErr)
	if !decided {
		return domain.AIExecResult{}, fmt.Errorf("wait for command: %w", got.waitErr)
	}
	return domain.AIExecResult{
		Output:    joinExecStreams(got.stdout, got.stderr),
		ExitCode:  code,
		Truncated: got.stdout.truncated || got.stderr.truncated,
	}, nil
}

// execStreamFailure reports a stream that could not be read at all. Half a log that the caller
// knows is half a log is still usable; half a log presented as the whole answer is not.
func execStreamFailure(got execOutcome) error {
	if got.stdout.err != nil {
		return fmt.Errorf("read command stdout: %w", got.stdout.err)
	}
	if got.stderr.err != nil {
		return fmt.Errorf("read command stderr: %w", got.stderr.err)
	}
	return nil
}

// execExitCode reads the status out of what Wait returned. The concrete
// *golang.org/x/crypto/ssh.ExitError cannot be named in this layer, so the status is taken
// through the method it carries. decided is false when Wait failed for a reason other than the
// command exiting — a dead transport, a vanished session — and in that case there is no exit
// status to report: claiming 0 would tell the model the command succeeded.
func execExitCode(waitErr error) (code int, decided bool) {
	if waitErr == nil {
		return 0, true
	}
	type statusCarrier interface{ ExitStatus() int }
	if carrier, ok := waitErr.(statusCarrier); ok {
		return carrier.ExitStatus(), true
	}
	return 0, false
}

// joinExecStreams flattens the two streams into the single string the result carries. The newline
// between them appears only when both said something: they arrive on separate channels, and an
// agent reading one flat string must not get the tail of stdout fused onto the head of an error.
func joinExecStreams(stdout, stderr execRead) string {
	switch {
	case len(stderr.data) == 0:
		return string(stdout.data)
	case len(stdout.data) == 0:
		return string(stderr.data)
	default:
		return string(stdout.data) + "\n" + string(stderr.data)
	}
}
