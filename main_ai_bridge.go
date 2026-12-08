package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"xquakshell/internal/domain"
	mcpdoor "xquakshell/internal/infra/ai/mcplistener"
	"xquakshell/internal/infra/portable"
	"xquakshell/internal/usecase"
)

// aiBridge owns the local-harness pairing lifecycle: the loopback listener, the pairing token,
// and the endpoint file the bridge reads. It lives in the composition root because each of its
// three parts belongs to a different layer's rules: the socket is an infra thing (internal/usecase
// may not hold one), the file is an on-disk promise the root makes for its own data directory
// (ADR-007), and the token has to be readable by the door and rotatable from the settings handler
// without either layer learning about the other.
type aiBridge struct {
	settings *usecase.SettingsService
	door     *usecase.AIMCP

	aiDir     string
	endpoint  string
	bridgeExe string

	mu       sync.Mutex
	token    string
	listener *mcpdoor.Listener
	port     int
}

func newAIBridge(settings *usecase.SettingsService, vaultDir string) *aiBridge {
	dir := filepath.Join(vaultDir, "ai")
	return &aiBridge{
		settings: settings,
		aiDir:    dir,
		endpoint: filepath.Join(dir, "mcp-endpoint.json"),
		// The pairing snippet names the bridge sitting next to the application executable,
		// which is where the Makefile bridge target and the release archives put it.
		bridgeExe: filepath.Join(portable.Default.ExeDir(), bridgeExeName()),
	}
}

func bridgeExeName() string {
	if runtime.GOOS == "windows" {
		return "xqmcpbridge.exe"
	}
	return "xqmcpbridge"
}

// HandleMCPRequest glues the door to the listener's Handler shape. It is a pass-through on
// purpose: any decision made here would be a second decision point beside the door's, and the
// door is the one the chat door shares.
func (b *aiBridge) HandleMCPRequest(ctx context.Context, hello domain.AIMCPHello, req domain.AIMCPRequest) (any, *domain.AIMCPError) {
	if b.door == nil {
		return nil, &domain.AIMCPError{Message: "the MCP door is not wired", Disconnect: true}
	}
	return b.door.HandleRequest(ctx, hello, req)
}

// currentToken is the door's view of the pairing secret. The door calls it per request, so
// rotation takes effect on the next line without restarting the listener.
func (b *aiBridge) currentToken() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.token
}

// SyncFromSettings starts or stops the listener to match the saved section. An unreadable or
// locked vault stops rather than keeps: the listener must never serve a pairing whose setting
// this call cannot currently confirm.
func (b *aiBridge) SyncFromSettings() error {
	st, err := b.settings.GetSettings()
	if err != nil {
		b.stop()
		return nil
	}
	if !st.AI.Enabled || !st.AI.MCPRootEnabled {
		b.stop()
		return nil
	}
	return b.start()
}

// Pairing answers the settings dialog. The snippet is built from the real endpoint file path and
// the real bridge path rather than a template with placeholders, because a snippet that pastes
// into a harness but names the wrong file fails on the user's machine, not in this one.
func (b *aiBridge) Pairing() usecase.AIMCPPairingInfo {
	b.mu.Lock()
	defer b.mu.Unlock()
	return usecase.AIMCPPairingInfo{
		EndpointFile: b.endpoint,
		Token:        b.token,
		Snippet:      pairingSnippet(b.bridgeExe, b.endpoint),
	}
}

// RotateToken replaces the pairing secret and rewrites the endpoint file when the listener is
// running. A harness holding the old snippet fails its next handshake with the refusal sentence;
// that breakage is the whole point of rotating.
func (b *aiBridge) RotateToken() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	token, err := newPairingToken()
	if err != nil {
		return err
	}
	b.token = token
	if b.listener == nil {
		return nil
	}
	return b.writeEndpointLocked()
}

// Stop is the application-shutdown path: the listener must be gone before the sessions and
// settings it answers from.
func (b *aiBridge) Stop() { b.stop() }

func (b *aiBridge) start() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.listener != nil {
		return nil
	}
	if b.token == "" {
		token, err := newPairingToken()
		if err != nil {
			return err
		}
		b.token = token
	}
	ln, err := mcpdoor.Start(b)
	if err != nil {
		return fmt.Errorf("start the MCP harness listener: %w", err)
	}
	port, err := parsePort(ln.Addr())
	if err != nil {
		ln.Stop()
		return err
	}
	b.listener, b.port = ln, port
	if err := b.writeEndpointLocked(); err != nil {
		ln.Stop()
		b.listener, b.port = nil, 0
		return err
	}
	return nil
}

func (b *aiBridge) stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.listener != nil {
		b.listener.Stop()
		b.listener, b.port = nil, 0
	}
	// The endpoint file exists exactly while the listener does, so a bridge reading it after the
	// user switched pairing off finds "no endpoint" (exit 2) instead of a dead port.
	if err := os.Remove(b.endpoint); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("WARNING: removing the MCP endpoint file failed: %v", err)
	}
}

// writeEndpointLocked rewrites the endpoint file; the caller holds b.mu.
//
// 0600/0700 are the POSIX promise; on Windows the mode argument is largely decorative, and the
// file's protection comes from its location inside the per-user data directory, whose NTFS ACL
// already restricts it to this user - the same ruling as the 0700 AI staging tree. tokenFile
// names the file itself so a harness configured with only that path can still find everything.
func (b *aiBridge) writeEndpointLocked() error {
	if err := os.MkdirAll(b.aiDir, 0o700); err != nil {
		return fmt.Errorf("create the AI directory: %w", err)
	}
	raw, err := json.Marshal(struct {
		Port      int    `json:"port"`
		Token     string `json:"token"`
		TokenFile string `json:"tokenFile"`
	}{Port: b.port, Token: b.token, TokenFile: b.endpoint})
	if err != nil {
		return fmt.Errorf("encode the endpoint file: %w", err)
	}
	if err := os.WriteFile(b.endpoint, raw, 0o600); err != nil {
		return fmt.Errorf("write the endpoint file: %w", err)
	}
	return nil
}

func pairingSnippet(bridgeExe, endpointFile string) string {
	// map[string]any rather than a struct because the harness config's key order does not matter
	// and a struct would pin this file to one MCP client's dialect of the same shape.
	doc := map[string]any{
		"mcpServers": map[string]any{
			"xquakshell": map[string]any{
				"command": bridgeExe,
				"args":    []string{endpointFile},
			},
		},
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return ""
	}
	return string(raw)
}

func newPairingToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate a pairing token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func parsePort(addr string) (int, error) {
	parts := strings.Split(addr, ":")
	port, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil || port <= 0 {
		return 0, fmt.Errorf("listener address %q has no usable port", addr)
	}
	return port, nil
}
