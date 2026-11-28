package detachwin

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
)

// ExecLauncher starts windows as child processes of this executable, wired to the hub over the
// child's stdin and stdout.
type ExecLauncher struct{}

// Launch starts the window process with its pipes attached; the process learns its tab only
// from the first frame it reads, never from its command line.
func (ExecLauncher) Launch() (Child, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("detached window executable: %w", err)
	}
	// #nosec G204 -- exe is this program's own os.Executable() path and the arguments are the
	// fixed flags launchArgs builds; nothing from the frontend reaches this command line.
	cmd := exec.Command(exe, launchArgs()...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("detached window stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("detached window stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start detached window: %w", err)
	}
	return &procChild{cmd: cmd, stdin: stdin, stdout: stdout}, nil
}

type procChild struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
}

func (p *procChild) Read(b []byte) (int, error)  { return p.stdout.Read(b) }
func (p *procChild) Write(b []byte) (int, error) { return p.stdin.Write(b) }

// Close ends the window's input; a window whose pipe closes quits by itself.
func (p *procChild) Close() error { return p.stdin.Close() }

func (p *procChild) Kill() error {
	if p.cmd.Process == nil {
		return nil
	}
	if err := p.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

func (p *procChild) Wait() error { return p.cmd.Wait() }
