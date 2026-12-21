package wails

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"runtime"
	"time"

	"xquakshell/internal/domain"
	"xquakshell/internal/pkg/safego"
	"xquakshell/internal/usecase"
)

// --- Sessions ---

// OpenSession starts a new SSH session for the given connection.
// Returns the session ID; the connection process is async.
func (a *AppAPI) OpenSession(connectionID string) (string, error) {
	sessionID, err := a.sessions.OpenSession(a.reqCtx(), connectionID)
	if err != nil {
		return "", err
	}
	pluginID, _ := a.sessions.PluginIDForSession(sessionID)
	slog.Debug("embed: OpenSession RPC returning sessionId to frontend", "pluginId", pluginID, "sessionId", sessionID, "connectionId", connectionID)

	if a.plugins != nil {
		a.plugins.PublishCoreEvent(a.reqCtx(), "core.session.opened", map[string]string{
			"sessionId":    sessionID,
			"connectionId": connectionID,
		})
	}

	safego.GoNamed("session.initPTY", func() { a.initSessionPTYAndSFTP(sessionID) })

	return sessionID, nil
}

// CloseSession terminates a session by its ID.
func (a *AppAPI) CloseSession(sessionID string) error {
	err := a.sessions.CloseSession(sessionID)
	if err != nil {
		return err
	}
	if a.auditSvc != nil {
		a.auditSvc.RemoveSession(sessionID)
	}
	if a.remoteFS != nil {
		a.remoteFS.ClearSessionCache(sessionID)
	}
	if a.ctx != nil {
		a.emit(EventSessionClosed, map[string]string{"sessionId": sessionID})
	}
	if a.plugins != nil {
		a.plugins.PublishCoreEvent(a.reqCtx(), "core.session.closed", map[string]string{
			"sessionId": sessionID,
		})
	}
	safego.GoNamed("session.gc", func() {
		runtime.GC()
	})
	return nil
}

// GetSessionState maps through SessionToDTO rather than handing back the
// internal session info, so the UI never gains a reference it could hold past
// the session's lifetime.
func (a *AppAPI) GetSessionState(sessionID string) (SessionDTO, error) {
	info, err := a.sessions.GetState(sessionID)
	if err != nil {
		return SessionDTO{}, err
	}
	return SessionToDTO(info), nil
}

// GetPlatform returns the current OS: "windows", "linux", "darwin".
func (a *AppAPI) GetPlatform() string {
	return runtime.GOOS
}

// --- Terminal ---

// SendTerminalInput sends keyboard input to a session's PTY and logs to audit.
// commandLine, when non-empty, is the shell input line captured at Enter time by the frontend.
func (a *AppAPI) SendTerminalInput(sessionID, data, commandLine string) error {
	bridge, err := a.sessions.GetPTYBridge(sessionID)
	if err != nil {
		return err
	}
	if err := bridge.Write([]byte(data)); err != nil {
		return err
	}

	if a.auditSvc != nil {
		safego.GoNamed("audit.trackInput", func() { a.trackAuditInput(sessionID, data, commandLine) })
	}
	return nil
}

func (a *AppAPI) trackAuditInput(sessionID, data, commandLine string) {
	if !containsEnter(data) {
		return
	}

	line, ok := a.auditSvc.ResolveCommandLine(sessionID, data, commandLine)
	if !ok {
		return
	}

	if err := a.auditSvc.RecordCommand(a.reqCtx(), sessionID, line); err != nil {
		slog.Warn("audit record command failed", "sessionId", sessionID, "err", err)
	}
}

func containsEnter(data string) bool {
	for _, r := range data {
		if r == '\r' || r == '\n' {
			return true
		}
	}
	return false
}

// maxPTYDimension bounds a PTY window size. The value arrives from the frontend as a
// signed int and is widened to uint32 for the SSH window-change request, so an
// unclamped negative would wrap to ~4.29e9 and be sent to the remote host as a
// legitimate-looking dimension.
const maxPTYDimension = 1 << 16

// TerminalResize changes the PTY window size for a session.
func (a *AppAPI) TerminalResize(sessionID string, cols, rows int) error {
	return a.sessions.ResizeTerminal(sessionID, clampPTYDimension(cols), clampPTYDimension(rows))
}

func clampPTYDimension(v int) uint32 {
	if v < 0 {
		return 0
	}
	if v > maxPTYDimension {
		return maxPTYDimension
	}
	return uint32(v)
}

// --- Host Key ---

// ResolveHostKey handles the user's decision on a pending host key verification.
// action is "add" or "replace"; after resolving, retries the session connection.
//
// The host and the key are read from the session's pending state rather than taken as arguments -
// see usecase.HostKeyService.ResolveHostKey for why the caller is not entitled to supply them.
func (a *AppAPI) ResolveHostKey(sessionID, action string) error {
	if a.hostKeys == nil {
		return fmt.Errorf("host key service unavailable")
	}
	return a.hostKeys.ResolveHostKey(a.reqCtx(), sessionID, action)
}

// ReportEmbedViewport forwards pixel dimensions to the plugin process.
func (a *AppAPI) ReportEmbedViewport(sessionID string, widthPx, heightPx int, devicePixelRatio float64) error {
	pluginID, _ := a.sessions.PluginIDForSession(sessionID)
	slog.Debug("embed: frontend reported viewport (embed panel mounted)", "pluginId", pluginID, "sessionId", sessionID, "w", widthPx, "h", heightPx)
	if a.embedBridge == nil {
		return nil
	}
	return a.embedBridge.ReportViewport(a.reqCtx(), sessionID, widthPx, heightPx, devicePixelRatio, true)
}

// ReportEmbedActivity updates broker backpressure when the session tab focus changes.
func (a *AppAPI) ReportEmbedActivity(sessionID string, active bool) error {
	pluginID, _ := a.sessions.PluginIDForSession(sessionID)
	slog.Debug("embed: frontend reported activity (embed panel mounted)", "pluginId", pluginID, "sessionId", sessionID, "active", active)
	if a.embedBridge == nil {
		return nil
	}
	return a.embedBridge.ReportActivity(a.reqCtx(), sessionID, active)
}

// --- Internal helpers ---

func (a *AppAPI) onSessionStateChange(session domain.ConnectionSession) {
	pluginID, _ := a.sessions.PluginIDForSession(session.SessionID)
	slog.Debug("embed: emitting SessionStateChanged to frontend", "pluginId", pluginID, "sessionId", session.SessionID, "state", string(session.State), "surface", session.Surface)
	if a.ctx != nil {
		a.emit(EventSessionStateChanged, SessionToDTO(session))
	}
	if a.plugins != nil {
		a.plugins.PublishCoreEvent(a.reqCtx(), "core.session.stateChanged", map[string]string{
			"sessionId": session.SessionID,
			"state":     string(session.State),
		})
	}
}

func (a *AppAPI) onHostKeyRequest(sessionID string, info domain.HostKeyInfo) {
	if a.ctx == nil {
		return
	}
	a.emit(EventHostKeyRequired, map[string]interface{}{
		"sessionId":   sessionID,
		"host":        info.Host,
		"keyType":     info.KeyType,
		"fingerprint": info.Fingerprint,
		"keyBase64":   info.KeyBase64,
		"mismatch":    info.Mismatch,
	})
}

// onStreamReady is called when a plugin stream connector has started the terminal bridge.
func (a *AppAPI) onStreamReady(sessionID string, outputCh <-chan []byte) {
	safego.GoNamed("session.streamOutput", func() { a.streamTerminalOutput(sessionID, outputCh) })
	if a.ctx != nil {
		a.emit(EventTerminalReady, map[string]interface{}{"sessionId": sessionID})
	}
}

// initSessionPTYAndSFTP delegates PTY and SFTP setup to the SessionManager,
// then emits Wails events when the subsystems are ready.
// sftpOpenTimeout bounds how long the file panel waits for the sftp handshake to
// answer. A server that has no sftp subsystem and refuses the request answers in
// milliseconds; a server that accepts the request without starting sftp-server
// never answers at all, and only the file panel pays for the difference.
const sftpOpenTimeout = 10 * time.Second

func (a *AppAPI) initSessionPTYAndSFTP(sessionID string) {
	outputCh, sftpOpen, err := a.sessions.InitSessionIO(a.reqCtx(), sessionID)
	if err != nil || outputCh == nil {
		return
	}

	// The terminal starts streaming without waiting for the file browser: on a
	// server that stalls the sftp subsystem this pump is the only thing that
	// keeps a working connection from looking hung.
	safego.GoNamed("session.streamOutput", func() { a.streamTerminalOutput(sessionID, outputCh) })

	if a.ctx != nil && sftpOpen != nil {
		safego.GoNamed("session.reportFileBrowser", func() { a.reportFileBrowser(sessionID, sftpOpen) })
	}
}

// reportFileBrowser waits - bounded - for the deferred sftp outcome and tells the
// frontend which way it ended, so a server without the subsystem shows a file
// panel that says so rather than one that waits for an SFTPReady that never comes.
func (a *AppAPI) reportFileBrowser(sessionID string, sftpOpen <-chan usecase.SFTPOpenResult) {
	ctx, cancel := context.WithTimeout(a.reqCtx(), sftpOpenTimeout)
	defer cancel()
	select {
	case res := <-sftpOpen:
		if res.Err != nil {
			slog.Info("sftp subsystem unavailable for session", "sessionId", sessionID, "err", res.Err)
			a.emit(EventSFTPUnavailable, map[string]string{"sessionId": sessionID, "reason": "unavailable"})
			return
		}
		a.emit(EventSFTPReady, map[string]interface{}{
			"sessionId":   sessionID,
			"initialPath": res.Path,
		})
	case <-ctx.Done():
		slog.Info("sftp subsystem handshake never answered for session", "sessionId", sessionID)
		a.emit(EventSFTPUnavailable, map[string]string{"sessionId": sessionID, "reason": "timeout"})
	}
}

func (a *AppAPI) streamTerminalOutput(sessionID string, outputCh <-chan []byte) {
	batchTicker := time.NewTicker(50 * time.Millisecond)
	defer batchTicker.Stop()

	var batch []byte

	flush := func() {
		if len(batch) == 0 {
			return
		}
		if a.auditSvc != nil {
			a.auditSvc.FeedOutput(sessionID, string(batch))
		}
		if a.ctx != nil {
			a.emit(EventTerminalOutput, TerminalOutputPayload{
				SessionID: sessionID,
				Output:    base64.StdEncoding.EncodeToString(batch),
			})
		}
		batch = batch[:0]
	}

	hasNewline := func(b []byte) bool {
		for _, c := range b {
			if c == '\n' || c == '\r' {
				return true
			}
		}
		return false
	}

	for {
		select {
		case data, ok := <-outputCh:
			if !ok {
				flush()
				if a.auditSvc != nil {
					a.auditSvc.RemoveSession(sessionID)
				}
				a.sessions.NotifySessionDisconnected(sessionID)
				return
			}
			batch = append(batch, data...)
			if hasNewline(batch) {
				flush()
			}
		case <-batchTicker.C:
			flush()
		}
	}
}
