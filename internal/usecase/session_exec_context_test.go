package usecase

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"xquakshell/internal/domain"
	"xquakshell/internal/pkg/safego"
)

// fakeAIExecSession drives ExecContext without a live SSH connection. The seam it plugs into is
// SessionIOService.execSessions: domain.SSHClient.NewSession answers with the concrete
// *ssh.Session, which no fake can produce, so the registry-backed opener is the only part the
// test replaces. Everything above it — the cap, the exit code, the cancellation — is the real code.
//
// The counters are mutex-guarded: ExecContext runs Wait, and the pipes it reads from, on goroutines
// of its own, so an unguarded counter is a data race whether or not the answers happen to agree.
type fakeAIExecSession struct {
	stdout   string
	stderr   string
	waitErr  error
	startErr error
	// block, when non-nil, holds Wait until the channel closes: the shape of a command that is
	// still running when the caller gives up on it. running closes as Wait is entered, so a test
	// can cancel once the command is really in flight instead of racing the call setup.
	block   chan struct{}
	running chan struct{}

	mu      sync.Mutex
	cmd     string
	signals []ssh.Signal
	closes  int
}

func (f *fakeAIExecSession) StdoutPipe() (io.Reader, error) { return strings.NewReader(f.stdout), nil }
func (f *fakeAIExecSession) StderrPipe() (io.Reader, error) { return strings.NewReader(f.stderr), nil }

func (f *fakeAIExecSession) Start(cmd string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cmd = cmd
	return f.startErr
}

func (f *fakeAIExecSession) Signal(sig ssh.Signal) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.signals = append(f.signals, sig)
	return nil
}

func (f *fakeAIExecSession) Wait() error {
	if f.running != nil {
		close(f.running)
	}
	if f.block != nil {
		<-f.block
	}
	return f.waitErr
}

func (f *fakeAIExecSession) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closes++
	return nil
}

func (f *fakeAIExecSession) startedCommand() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cmd
}

func (f *fakeAIExecSession) closeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closes
}

func (f *fakeAIExecSession) sentSignals() []ssh.Signal {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ssh.Signal(nil), f.signals...)
}

// execExitError stands in for *ssh.ExitError. ExecContext reads the status through the
// ExitStatus method rather than through the concrete type, because usecase production code may
// not import golang.org/x/crypto/ssh, so a fake only has to carry the same method.
type execExitError struct{ code int }

func (e execExitError) Error() string   { return fmt.Sprintf("exit status %d", e.code) }
func (e execExitError) ExitStatus() int { return e.code }

func aiExecFixture(sess domain.AIExecSession) *SessionIOService {
	svc := NewSessionIOService(SessionIOServiceConfig{Registry: NewSessionRegistry()})
	svc.execSessions = func(string) (domain.AIExecSession, error) { return sess, nil }
	return svc
}

// A caller that passes 0 means "the standard bound", not "collect nothing": the bound is declared
// once in domain so the broker, the MCP door and every tool cut at the same byte.
func TestExecContextAppliesTheStandardBoundWhenZeroIsPassed(t *testing.T) {
	sess := &fakeAIExecSession{stdout: strings.Repeat("z", domain.AIExecOutputLimit+1)}
	svc := aiExecFixture(sess)

	res, err := svc.ExecContext(context.Background(), "s-1", "yes", 0)
	if err != nil {
		t.Fatalf("ExecContext returned %v, want a bounded result and no error", err)
	}
	if len(res.Output) != domain.AIExecOutputLimit {
		t.Errorf("len(Output) = %d, want the standard bound of %d bytes", len(res.Output), domain.AIExecOutputLimit)
	}
	if !res.Truncated {
		t.Errorf("Truncated = false, want true: %d bytes were cut at the %d-byte bound", domain.AIExecOutputLimit+1, domain.AIExecOutputLimit)
	}
}

func TestExecContextReportsOutputAndAZeroExitForASuccessfulCommand(t *testing.T) {
	sess := &fakeAIExecSession{stdout: "  /dev/sda1  40G  18G  20G  48% /\n"}
	svc := aiExecFixture(sess)

	res, err := svc.ExecContext(context.Background(), "s-1", "df -h", domain.AIExecOutputLimit)
	if err != nil {
		t.Fatalf("ExecContext returned %v, want no error for a successful command", err)
	}
	if res.Output != sess.stdout {
		t.Errorf("Output = %q, want the command's stdout %q", res.Output, sess.stdout)
	}
	if res.ExitCode != 0 {
		t.Errorf("ExitCode = %d, want 0; a successful command must not look like a failure", res.ExitCode)
	}
	if res.Truncated {
		t.Errorf("Truncated = true, want false for output shorter than the cap")
	}
	if got := sess.startedCommand(); got != "df -h" {
		t.Errorf("Start received %q, want the command as given", got)
	}
	if n := sess.closeCount(); n == 0 {
		t.Errorf("the exec session was left open: Close calls = %d, want at least 1", n)
	}
}

// A non-zero exit is the ordinary case for an agent, not a failure of the tool call: the model
// needs the stderr that explains it. Collapsing it into ("", err) is the bug this guards.
func TestExecContextKeepsOutputAndExitCodeOfAFailingCommand(t *testing.T) {
	sess := &fakeAIExecSession{
		stdout:  "etc\nusr\n",
		stderr:  "ls: cannot access 'nope': No such file or directory\n",
		waitErr: execExitError{code: 7},
	}
	svc := aiExecFixture(sess)

	res, err := svc.ExecContext(context.Background(), "s-1", "ls etc usr nope", domain.AIExecOutputLimit)
	if err != nil {
		t.Fatalf("a failing command keeps its output: ExecContext returned err = %v, want err = nil with ExitCode 7", err)
	}
	if res.ExitCode != 7 {
		t.Errorf("a failing command keeps its output: ExitCode = %d, want the command's 7", res.ExitCode)
	}
	if !strings.Contains(res.Output, "ls: cannot access") {
		t.Errorf("a failing command keeps its output: Output = %q, want it to carry the command's stderr", res.Output)
	}
	if !strings.Contains(res.Output, "usr") {
		t.Errorf("a failing command keeps its output: Output = %q, want it to carry the command's stdout too", res.Output)
	}
}

func TestExecContextCutsOutputAtTheBoundAndSaysSo(t *testing.T) {
	const produced = 300 * 1024
	sess := &fakeAIExecSession{stdout: strings.Repeat("x", produced)}
	svc := aiExecFixture(sess)

	res, err := svc.ExecContext(context.Background(), "s-1", "yes", domain.AIExecOutputLimit)
	if err != nil {
		t.Fatalf("ExecContext returned %v, want a truncated result and no error", err)
	}
	if len(res.Output) != domain.AIExecOutputLimit {
		t.Errorf("len(Output) = %d, want exactly the %d-byte bound", len(res.Output), domain.AIExecOutputLimit)
	}
	if res.Output != strings.Repeat("x", domain.AIExecOutputLimit) {
		t.Errorf("Output is not the first %d bytes of the command's output", domain.AIExecOutputLimit)
	}
	if !res.Truncated {
		t.Errorf("Truncated = false, want true: output of %d bytes was cut at %d", produced, domain.AIExecOutputLimit)
	}
}

// Output that ends exactly on the bound is not a cut. Reading one byte past the cap is what tells
// the two apart, so a cap computed off the wrong side of that byte flips this assertion.
func TestExecContextDoesNotCallExactBoundOutputTruncated(t *testing.T) {
	sess := &fakeAIExecSession{stdout: strings.Repeat("y", domain.AIExecOutputLimit)}
	svc := aiExecFixture(sess)

	res, err := svc.ExecContext(context.Background(), "s-1", "yes", domain.AIExecOutputLimit)
	if err != nil {
		t.Fatalf("ExecContext returned %v", err)
	}
	if len(res.Output) != domain.AIExecOutputLimit {
		t.Errorf("len(Output) = %d, want the whole %d bytes", len(res.Output), domain.AIExecOutputLimit)
	}
	if res.Truncated {
		t.Errorf("Truncated = true, want false: the output ended on the bound, it was not cut by it")
	}
}

// The fake blocks in Wait, so the only way ExecContext can answer is by giving up on it. The
// wait is on a channel, never a sleep: a slow-but-eventually-correct implementation still fails
// the deadline, and a correct one is not made to look slow.
func TestExecContextReturnsWhenItsContextIsCancelled(t *testing.T) {
	sess := &fakeAIExecSession{block: make(chan struct{}), running: make(chan struct{})}
	defer close(sess.block)
	svc := aiExecFixture(sess)

	ctx, cancel := context.WithCancel(context.Background())
	type call struct {
		res domain.AIExecResult
		err error
	}
	returned := make(chan call, 1)
	safego.GoNamed("test.execContext", func() {
		res, err := svc.ExecContext(ctx, "s-1", "sleep 600", domain.AIExecOutputLimit)
		returned <- call{res: res, err: err}
	})
	<-sess.running
	cancel()

	select {
	case c := <-returned:
		if !errors.Is(c.err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled after the caller cancelled", c.err)
		}
		if c.res.Output != "" || c.res.ExitCode != 0 {
			t.Errorf("result = %+v, want the zero result next to a cancellation error", c.res)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ExecContext never returned after its context was cancelled; the remote command is still running")
	}
	if signals := sess.sentSignals(); len(signals) == 0 {
		t.Errorf("no signal was sent to the remote command on cancel, want SIGKILL to stop it")
	} else if string(signals[0]) != "KILL" {
		t.Errorf("signal = %q, want KILL", string(signals[0]))
	}
	if n := sess.closeCount(); n == 0 {
		t.Errorf("the cancelled session was left open: Close calls = %d, want at least 1", n)
	}
}

// A context that is already dead must not open a session at all: opening one is a round trip on a
// connection the caller has already given up on.
func TestExecContextRefusesAContextThatIsAlreadyDone(t *testing.T) {
	sess := &fakeAIExecSession{stdout: "should not run"}
	svc := aiExecFixture(sess)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := svc.ExecContext(ctx, "s-1", "df -h", domain.AIExecOutputLimit)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if got := sess.startedCommand(); got != "" {
		t.Errorf("Start received %q, want no command for a dead context", got)
	}
}

func TestExecContextPropagatesAnUnopenableSession(t *testing.T) {
	svc := NewSessionIOService(SessionIOServiceConfig{Registry: NewSessionRegistry()})
	svc.execSessions = func(string) (domain.AIExecSession, error) {
		return nil, domain.ErrSessionNotFound
	}

	_, err := svc.ExecContext(context.Background(), "missing", "df -h", domain.AIExecOutputLimit)
	if !errors.Is(err, domain.ErrSessionNotFound) {
		t.Errorf("err = %v, want the session-not-found error from the opener", err)
	}
}

// A command the remote end refuses to start is a tool failure, not a result with an exit status:
// there was no process, so there is no status to report.
func TestExecContextWrapsACommandThatNeverStarted(t *testing.T) {
	startFailed := errors.New("start refused")
	sess := &fakeAIExecSession{startErr: startFailed}
	svc := aiExecFixture(sess)

	res, err := svc.ExecContext(context.Background(), "s-1", "rm -rf /", domain.AIExecOutputLimit)
	if !errors.Is(err, startFailed) {
		t.Fatalf("err = %v, want the start failure wrapped", err)
	}
	if res != (domain.AIExecResult{}) {
		t.Errorf("result = %+v, want the zero result when no process started", res)
	}
	if n := sess.closeCount(); n == 0 {
		t.Errorf("the session was left open after a failed start: Close calls = %d", n)
	}
}

// A transport error out of Wait has no exit status attached. Reporting ExitCode 0 would tell the
// model the command succeeded, which is the one lie this path must not tell.
func TestExecContextReportsATransportFailureAsAnError(t *testing.T) {
	transport := errors.New("connection reset by peer")
	sess := &fakeAIExecSession{stdout: "partial", waitErr: transport}
	svc := aiExecFixture(sess)

	_, err := svc.ExecContext(context.Background(), "s-1", "df -h", domain.AIExecOutputLimit)
	if !errors.Is(err, transport) {
		t.Errorf("err = %v, want the transport error wrapped", err)
	}
}
