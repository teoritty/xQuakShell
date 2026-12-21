package usecase

import (
	"context"

	"xquakshell/internal/domain"
)

// GetSSHClient returns the SSH client for a session.
func (m *SessionManager) GetSSHClient(sessionID string) (domain.SSHClient, error) {
	return m.io.GetSSHClient(sessionID)
}

// GetRemoteFS returns the remote filesystem for a session.
func (m *SessionManager) GetRemoteFS(sessionID string) (domain.RemoteFS, error) {
	return m.io.GetRemoteFS(sessionID)
}

// GetPTYBridge returns the PTY bridge for a session.
func (m *SessionManager) GetPTYBridge(sessionID string) (domain.TerminalPTYBridge, error) {
	return m.io.GetPTYBridge(sessionID)
}

// GetSessionContext hands out the per-session context so callers cancel with
// the session rather than with the process. The facade only delegates; per
// ADR-009 the state lives in the io component.
func (m *SessionManager) GetSessionContext(sessionID string) (context.Context, error) {
	return m.io.GetSessionContext(sessionID)
}

// SetRemoteFS stores the SFTP remote filesystem for a session.
func (m *SessionManager) SetRemoteFS(sessionID string, fs domain.RemoteFS) {
	m.io.SetRemoteFS(sessionID, fs)
}

// SetPTYBridge stores the PTY bridge for a session.
func (m *SessionManager) SetPTYBridge(sessionID string, bridge domain.TerminalPTYBridge) {
	m.io.SetPTYBridge(sessionID, bridge)
}

// ResizeTerminal records and applies PTY window size for a session.
func (m *SessionManager) ResizeTerminal(sessionID string, cols, rows uint32) error {
	return m.io.ResizeTerminal(sessionID, cols, rows)
}

// InitSessionIO waits until the SSH session is ready, then starts the shell and
// hands back its output plus a channel for the deferred sftp outcome.
func (m *SessionManager) InitSessionIO(ctx context.Context, sessionID string) (<-chan []byte, <-chan SFTPOpenResult, error) {
	return m.io.InitSessionIO(ctx, sessionID)
}

// Exec runs a command on the remote host via SSH.
func (m *SessionManager) Exec(sessionID, cmd string) (string, error) {
	return m.io.Exec(sessionID, cmd)
}

// ExecContext runs a bounded command on the caller's deadline and reports its exit status, for the
// AI broker rather than for a terminal. The facade only delegates; per ADR-009 the exec state
// lives in the io component.
func (m *SessionManager) ExecContext(ctx context.Context, sessionID, cmd string, maxOutput int) (domain.AIExecResult, error) {
	return m.io.ExecContext(ctx, sessionID, cmd, maxOutput)
}

// runServerAlive sends periodic keepalive requests to detect connection loss.
func (m *SessionManager) runServerAlive(entry *sessionEntry) {
	m.io.RunServerAlive(entry)
}
