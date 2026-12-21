package usecase

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"xquakshell/internal/domain"
	"xquakshell/internal/pkg/safego"
)

const serverAliveInterval = 30 * time.Second

// SessionIOService owns PTY, RemoteFS, Exec, and SSH keepalive for active sessions.
//
// WHY THIS FILE/TYPE EXISTS (see ADR-009, docs/adr/009-session-manager-decomposition.md):
// Terminal IO and SFTP setup are session-runtime concerns separate from SSH auth,
// plugin protocol, and embed tunnels. This service reads/writes session fields only
// through SessionRegistry and must not contain lifecycle or plugin logic.
type SessionIOService struct {
	registry          *SessionRegistry
	vaultRepo         domain.VaultRepository
	ptyBridgeFactory  domain.PTYBridgeFactory
	sftpClientFactory domain.SFTPClientFactory
	agentPolicies     AgentPolicyProvider
	onDisconnected    func(sessionID string)
	execSessions      execSessionOpener
}

type SessionIOServiceConfig struct {
	Registry          *SessionRegistry
	VaultRepo         domain.VaultRepository
	PTYBridgeFactory  domain.PTYBridgeFactory
	SFTPClientFactory domain.SFTPClientFactory
	// AgentPolicies hands the shell its forwarded agent; nil means no session ever gets one.
	AgentPolicies  AgentPolicyProvider
	OnDisconnected func(sessionID string)
}

func NewSessionIOService(cfg SessionIOServiceConfig) *SessionIOService {
	s := &SessionIOService{
		registry:          cfg.Registry,
		vaultRepo:         cfg.VaultRepo,
		ptyBridgeFactory:  cfg.PTYBridgeFactory,
		sftpClientFactory: cfg.SFTPClientFactory,
		agentPolicies:     cfg.AgentPolicies,
		onDisconnected:    cfg.OnDisconnected,
	}
	s.execSessions = s.openExecSessionViaRegistry
	return s
}

func (s *SessionIOService) GetSSHClient(sessionID string) (domain.SSHClient, error) {
	entry, ok := s.registry.Get(sessionID)
	if !ok {
		return nil, domain.ErrSessionNotFound
	}
	if entry.sshClient == nil {
		return nil, fmt.Errorf("session %s not ready: %w", sessionID, domain.ErrSessionNotFound)
	}
	return entry.sshClient, nil
}

func (s *SessionIOService) GetRemoteFS(sessionID string) (domain.RemoteFS, error) {
	entry, ok := s.registry.Get(sessionID)
	if !ok {
		return nil, domain.ErrSessionNotFound
	}
	if entry.remoteFS == nil {
		return nil, fmt.Errorf("session %s remote fs not ready: %w", sessionID, domain.ErrSessionNotFound)
	}
	return entry.remoteFS, nil
}

func (s *SessionIOService) GetPTYBridge(sessionID string) (domain.TerminalPTYBridge, error) {
	entry, ok := s.registry.Get(sessionID)
	if !ok {
		return nil, domain.ErrSessionNotFound
	}
	if entry.ptyBridge == nil {
		return nil, fmt.Errorf("session %s pty not ready: %w", sessionID, domain.ErrSessionNotFound)
	}
	return entry.ptyBridge, nil
}

func (s *SessionIOService) GetSessionContext(sessionID string) (context.Context, error) {
	entry, ok := s.registry.Get(sessionID)
	if !ok {
		return nil, domain.ErrSessionNotFound
	}
	return entry.ctx, nil
}

func (s *SessionIOService) SetRemoteFS(sessionID string, fs domain.RemoteFS) {
	s.registry.Mutate(sessionID, func(entry *sessionEntry) {
		entry.remoteFS = fs
	})
}

// SetPTYBridge stores the PTY bridge for a session and applies any window size
// that the frontend requested before the bridge existed (resize/bridge-start race).
func (s *SessionIOService) SetPTYBridge(sessionID string, bridge domain.TerminalPTYBridge) {
	var cols, rows uint32
	s.registry.Mutate(sessionID, func(entry *sessionEntry) {
		entry.ptyBridge = bridge
		cols, rows = entry.ptyCols, entry.ptyRows
	})

	if bridge != nil && cols > 0 && rows > 0 {
		if err := bridge.Resize(cols, rows); err != nil {
			slog.Warn("pty resize failed on bridge set", "err", err)
		}
	}
}

// ResizeTerminal records the requested PTY window size and applies it if the
// bridge is ready. When the bridge has not started yet the size is buffered and
// applied later by SetPTYBridge, so an early resize is never lost.
func (s *SessionIOService) ResizeTerminal(sessionID string, cols, rows uint32) error {
	var bridge domain.TerminalPTYBridge
	if !s.registry.Mutate(sessionID, func(entry *sessionEntry) {
		entry.ptyCols = cols
		entry.ptyRows = rows
		bridge = entry.ptyBridge
	}) {
		return domain.ErrSessionNotFound
	}

	if bridge == nil {
		return nil
	}
	return bridge.Resize(cols, rows)
}

// SFTPOpenResult is the outcome of the file-browser handshake, answered after
// InitSessionIO has already handed the terminal over.
type SFTPOpenResult struct {
	Path string
	Err  error
}

// InitSessionIO waits for the session to become ready, starts the shell, and
// kicks off the sftp subsystem handshake; the file-browser outcome arrives on
// the second channel. A nil channel pair means the session is not an SSH one
// (or vanished before it got there).
//
// WHY THIS USES A CHANNEL, NOT A TICKER:
// This used to poll GetState() every 100ms for up to 30s. That adds up to
// 100ms of pure latency to every session start and wakes a goroutine 300
// times in the worst case for no reason. SessionRegistry now exposes a
// per-session "ready" broadcast; block on that instead of sleeping and
// re-checking.
//
// WHY THE FILE BROWSER IS NOT PART OF THE RETURN:
// The caller wires the terminal output pump from the returned channel, so
// anything still blocked here silences a working shell. A server without
// sftp usually refuses the subsystem request outright, but an SSH-only
// server can also accept the channel and the subsystem request without ever
// starting sftp-server, and then the client's handshake waits forever for
// the init packet. Performing that open inline held the terminal hostage to
// the file browser: the connection looked hung, keepalive marked it lost,
// and auto-reconnect fired for a problem that only concerns the file panel.
func (s *SessionIOService) InitSessionIO(ctx context.Context, sessionID string) (<-chan []byte, <-chan SFTPOpenResult, error) {
	if s.ptyBridgeFactory == nil || s.sftpClientFactory == nil {
		return nil, nil, nil
	}

	readyCh, err := s.registry.WaitReady(sessionID)
	if err != nil {
		return nil, nil, nil
	}

	select {
	case <-readyCh:
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}

	entry, ok := s.registry.Get(sessionID)
	if !ok {
		return nil, nil, nil
	}
	info := entry.info
	if info.State == domain.SessionError || info.State == domain.SessionClosed {
		return nil, nil, nil
	}
	if info.State != domain.SessionReady {
		return nil, nil, nil
	}

	proto := info.Protocol
	if proto == "" {
		proto = domain.ProtocolSSH
	}
	if proto != domain.ProtocolSSH {
		return nil, nil, nil
	}

	sshClient, err := s.GetSSHClient(sessionID)
	if err != nil {
		return nil, nil, nil
	}

	sessionCtx, err := s.GetSessionContext(sessionID)
	if err != nil {
		return nil, nil, nil
	}

	opts, err := s.ptyOptions(sessionCtx, sessionID, entry.connectionID)
	if err != nil {
		return nil, nil, err
	}
	bridge := s.ptyBridgeFactory.NewBridge()
	outputCh, err := bridge.Start(sessionCtx, sshClient, opts)
	if err != nil {
		return nil, nil, fmt.Errorf("pty start: %w", err)
	}
	s.SetPTYBridge(sessionID, bridge)

	sftpOpen := make(chan SFTPOpenResult, 1)
	safego.GoNamed("session.openFileBrowser", func() {
		s.openFileBrowser(sessionID, sessionCtx, sshClient, sftpOpen)
	})
	return outputCh, sftpOpen, nil
}

// openFileBrowser performs the sftp subsystem handshake off the terminal's path.
//
// WHY NO TIMEOUT HERE: the handshake takes no context - x/crypto blocks inside
// OpenChannel - so the only thing that can honestly bound it is the connection
// itself: session teardown closes the transport and the pending request fails
// with it. Whoever waits for the answer decides how long to wait without
// stopping the handshake, and a stopped wait leaks nothing more than that
// goroutine until the transport goes away.
func (s *SessionIOService) openFileBrowser(sessionID string, sessionCtx context.Context, sshClient domain.SSHClient, reply chan<- SFTPOpenResult) {
	rateLimitKbps := 0
	if data, err := s.vaultRepo.GetData(); err == nil && data.Settings != nil {
		rateLimitKbps = data.Settings.Transfer.SpeedLimitKbps
	}

	remoteFS, err := s.sftpClientFactory.New(sshClient, rateLimitKbps)
	if err != nil {
		reply <- SFTPOpenResult{Err: fmt.Errorf("sftp open: %w", err)}
		return
	}
	s.SetRemoteFS(sessionID, remoteFS)

	initialPath := "/"
	if wd, err := remoteFS.GetWorkingDirectory(sessionCtx); err == nil && wd != "" {
		initialPath = wd
	}
	reply <- SFTPOpenResult{Path: initialPath}
}

// ptyOptions builds the shell's PTY request. A failure to decide about agent forwarding fails the
// shell rather than starting it without the agent: the user enabled forwarding, and a shell that
// silently lacks it reads as the feature being broken in a way nobody can see.
func (s *SessionIOService) ptyOptions(sessionCtx context.Context, sessionID, connectionID string) (domain.PTYOptions, error) {
	opts := domain.PTYOptions{Cols: 80, Rows: 24, Term: "xterm-256color"}
	if s.agentPolicies == nil {
		return opts, nil
	}
	policy, err := s.agentPolicies.PolicyFor(sessionCtx, sessionID, connectionID)
	if err != nil {
		return opts, fmt.Errorf("pty start: %w", err)
	}
	opts.Agent = policy
	return opts, nil
}

func (s *SessionIOService) Exec(sessionID, cmd string) (string, error) {
	sshClient, err := s.GetSSHClient(sessionID)
	if err != nil {
		return "", err
	}
	session, err := sshClient.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	out, err := session.CombinedOutput(cmd)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// ExecContext runs cmd on the session under the caller's context and answers with its output, its
// exit status, and whether the collected output hit maxOutput. Unlike Exec, a non-zero exit is a
// result rather than an error: an agent asked to read a log needs the "No such file or directory"
// that explains the failure, and a command it must not wait for is one its context can end
// (ADR-025 §9). maxOutput is a hard bound on collected bytes, so a chatty or hostile command
// cannot hand the model a gigabyte; a non-positive maxOutput means the standard bound rather than
// "collect nothing", because a caller passing 0 has no way to notice the empty result it asked for.
func (s *SessionIOService) ExecContext(ctx context.Context, sessionID, cmd string, maxOutput int) (domain.AIExecResult, error) {
	if err := ctx.Err(); err != nil {
		return domain.AIExecResult{}, err
	}
	if maxOutput <= 0 {
		maxOutput = domain.AIExecOutputLimit
	}
	sess, err := s.execSessions(sessionID)
	if err != nil {
		return domain.AIExecResult{}, err
	}
	defer closeExecSession(sess)
	stdout, err := sess.StdoutPipe()
	if err != nil {
		return domain.AIExecResult{}, fmt.Errorf("stdout pipe: %w", err)
	}
	stderr, err := sess.StderrPipe()
	if err != nil {
		return domain.AIExecResult{}, fmt.Errorf("stderr pipe: %w", err)
	}
	if err := sess.Start(cmd); err != nil {
		return domain.AIExecResult{}, fmt.Errorf("start %q: %w", cmd, err)
	}
	return awaitExec(ctx, sess, stdout, stderr, maxOutput)
}

func (s *SessionIOService) RunServerAlive(entry *sessionEntry) {
	var client domain.SSHClient
	s.registry.View(entry.info.SessionID, func(e *sessionEntry) {
		client = e.sshClient
	})
	if client == nil {
		return
	}

	ticker := time.NewTicker(serverAliveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-entry.ctx.Done():
			return
		case <-ticker.C:
			if err := client.KeepAlive(); err != nil {
				if s.onDisconnected != nil {
					s.onDisconnected(entry.info.SessionID)
				}
				return
			}
		}
	}
}
