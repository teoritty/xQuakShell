package domain

import (
	"io"

	"golang.org/x/crypto/ssh"
)

// AIExecSession is the remote-command channel the AI broker's exec runs on. The method set is
// the one *golang.org/x/crypto/ssh.Session already has, so the real session satisfies it without
// an adapter; declaring it here is what lets the layer that enforces a deadline and an output cap
// substitute a fake for a live connection.
//
// Signal is the reason this port cannot live in internal/usecase: its parameter type is the ssh
// package's signal type, and usecase production code may not import that package at all
// (test/unit/architecture/rules.go). A port signature in domain is the one place the ssh import
// exception already permits naming it.
type AIExecSession interface {
	StdoutPipe() (io.Reader, error)
	StderrPipe() (io.Reader, error)
	Start(command string) error
	// Signal sends an SSH protocol signal to the running command. Callers outside the ssh import
	// pass the untyped constant ("KILL", "TERM", "INT"), which converts to the ssh signal type and
	// puts the same name on the wire.
	Signal(sig ssh.Signal) error
	Wait() error
	Close() error
}
