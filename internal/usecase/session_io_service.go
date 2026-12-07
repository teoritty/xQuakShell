package usecase

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"xquakshell/internal/domain"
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

// InitSessionIO waits for the session to become ready.
//
// WHY THIS USES A CHANNEL, NOT A TICKER:
// This used to poll GetState() every 100ms for up to 30s. That adds up to
// 100ms of pure latency to every session start and wakes a goroutine 300
// times in the worst case for no reason. SessionRegistry now exposes a
// per-session "ready" broadcast; block on that instead of sleeping and
// re-checking.
func (s *SessionIOService) InitSessionIO(ctx context.Context, sessionID string) (<-chan []byte, string, error) {
	if s.ptyBridgeFactory == nil || s.sftpClientFactory == nil {
		return nil, "", nil
	}

	readyCh, err := s.registry.WaitReady(sessionID)
	if err != nil {
		return nil, "", nil
	}

	select {
	case <-readyCh:
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}

	entry, ok := s.registry.Get(sessionID)
	if !ok {
		return nil, "", nil
	}
	info := entry.info
	if info.State == domain.SessionError || info.State == domain.SessionClosed {
		return nil, "", nil
	}
	if info.State != domain.SessionReady {
		return nil, "", nil
	}

	proto := info.Protocol
	if proto == "" {
		proto = domain.ProtocolSSH
	}
	if proto != domain.ProtocolSSH {
		return nil, "", nil
	}

	sshClient, err := s.GetSSHClient(sessionID)
	if err != nil {
		return nil, "", nil
	}

	sessionCtx, err := s.GetSessionContext(sessionID)
	if err != nil {
		return nil, "", nil
	}

	opts, err := s.ptyOptions(sessionCtx, sessionID, entry.connectionID)
	if err != nil {
		return nil, "", err
	}
	bridge := s.ptyBridgeFactory.NewBridge()
	outputCh, err := bridge.Start(sessionCtx, sshClient, opts)
	if err != nil {
		return nil, "", fmt.Errorf("pty start: %w", err)
	}
	s.SetPTYBridge(sessionID, bridge)

	rateLimitKbps := 0
	if data, err := s.vaultRepo.GetData(); err == nil && data.Settings != nil {
		rateLimitKbps = data.Settings.Transfer.SpeedLimitKbps
	}

	remoteFS, err := s.sftpClientFactory.New(sshClient, rateLimitKbps)
	if err != nil {
		return outputCh, "", nil
	}
	s.SetRemoteFS(sessionID, remoteFS)

	initialPath := "/"
	if wd, err := remoteFS.GetWorkingDirectory(sessionCtx); err == nil && wd != "" {
		initialPath = wd
	}

	return outputCh, initialPath, nil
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
