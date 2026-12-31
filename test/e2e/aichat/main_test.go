//go:build e2e_ai

// E2E harness for the AI chat pipeline: it boots the real app under `wails dev`,
// drives it over the dev IPC WebSocket exactly as the webview does, and reads
// the `ai:chat` event stream back. The scenario tests live in scenarios_test.go;
// this file is lifecycle, isolation and transport only.
//
// Isolation is non-negotiable: build/bin/data — the developer's real vault,
// audit db and plugins — is renamed aside for the run and restored on every
// exit path. The backup is never read or deleted. The run's own throwaway vault
// (fake credentials only) is what gets removed. A sentinel file records an
// unfinished run so the next one refuses to guess: an unrecoverable state is
// reported with exact paths and left for a human, which is the safe half of the
// promise.
package aichat

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const (
	devAddr      = "localhost:34115"
	devOrigin    = "http://localhost:34115"
	masterPass   = "e2e-only-password"
	fakeKey      = "e2e-not-a-key"
	aiEventName  = "ai:chat"
	webviewFatal = "[Unhandled rejection]"
)

var (
	provider *fakeProvider
	client   *ipcClient

	hitsMu        sync.Mutex
	rejectionHits []string
)

func TestMain(m *testing.M) {
	os.Exit(mainRun(m))
}

func mainRun(m *testing.M) int {
	root, err := repoRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e-ai:", err)
		return 2
	}
	logPath := filepath.Join(os.TempDir(), fmt.Sprintf("xq-e2e-ai-dev-%d.log", os.Getpid()))
	devLog, err := os.Create(logPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e-ai: open dev log:", err)
		return 2
	}
	defer func() {
		devLog.Close()
		fmt.Fprintf(os.Stderr, "e2e-ai: wails dev log: %s\n", logPath)
	}()

	if err := clearStaleIsolation(root); err != nil {
		fmt.Fprintln(os.Stderr, "e2e-ai:", err)
		return 2
	}
	restore, err := isolateData(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e-ai: data isolation:", err)
		return 2
	}
	defer func() {
		if rerr := restore(); rerr != nil {
			fmt.Fprintln(os.Stderr, "e2e-ai: DATA RESTORE FAILED:", rerr)
		}
	}()

	provider = newFakeProvider()
	defer provider.Close()

	bin, err := findWails()
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e-ai:", err)
		return 2
	}
	cmd := exec.Command(bin, "dev")
	cmd.Dir = root
	rejection := &rejectionWriter{}
	cmd.Stdout = io.MultiWriter(devLog, rejection)
	cmd.Stderr = io.MultiWriter(devLog, rejection)
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "e2e-ai: start wails dev:", err)
		return 2
	}
	defer killProcessTree(cmd)

	// Ctrl+C during a long first build still restores the data directory; the
	// deferred restore would be skipped by os.Exit, so this path runs it first.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Fprintln(os.Stderr, "e2e-ai: interrupt received, restoring data directory")
		killProcessTree(cmd)
		if rerr := restore(); rerr != nil {
			fmt.Fprintln(os.Stderr, "e2e-ai: DATA RESTORE FAILED:", rerr)
		}
		os.Exit(130)
	}()

	if err := waitForDev(cmd); err != nil {
		fmt.Fprintln(os.Stderr, "e2e-ai: dev server:", err)
		fmt.Fprintln(os.Stderr, tailOf(logPath))
		return 2
	}

	c, err := dialIPC()
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e-ai: ipc:", err)
		return 2
	}
	defer c.Close()
	client = c

	// The data directory was just renamed away, so this is the app's first boot
	// with no vault: the throwaway vault the scenarios live in.
	if _, err := client.call("CreateVault", masterPass); err != nil {
		fmt.Fprintln(os.Stderr, "e2e-ai: CreateVault:", err)
		fmt.Fprintln(os.Stderr, tailOf(logPath))
		return 2
	}

	rc := m.Run()

	hitsMu.Lock()
	hits := rejectionHits
	hitsMu.Unlock()
	if len(hits) > 0 {
		fmt.Fprintf(os.Stderr, "e2e-ai: the webview reported %d unhandled rejection(s) during the run:\n", len(hits))
		for _, h := range hits {
			fmt.Fprintln(os.Stderr, "  ", h)
		}
		rc = 1
	}
	return rc
}

// ---------------------------------------------------------------------------
// IPC client
// ---------------------------------------------------------------------------

// aiEvent mirrors AIChatEventDTO's JSON shape on the wire.
type aiEvent struct {
	ChatID string `json:"chatId"`
	Kind   string `json:"kind"`
	Tool   string `json:"tool,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type callbackFrame struct {
	Result json.RawMessage `json:"result"`
	Err    json.RawMessage `json:"error"`
	ID     string          `json:"callbackid"`
}

type notification struct {
	Name string            `json:"name"`
	Data []json.RawMessage `json:"data"`
}

type ipcClient struct {
	conn    *websocket.Conn
	writeMu sync.Mutex

	seq int64

	mu      sync.Mutex
	pending map[string]chan callbackFrame
	events  []aiEvent
}

func dialIPC() (*ipcClient, error) {
	resp, err := http.Get("http://" + devAddr + "/wails/ipcauth")
	if err != nil {
		return nil, fmt.Errorf("ipcauth request: %w", err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	resp.Body.Close()
	var capability *http.Cookie
	for _, ck := range resp.Cookies() {
		if strings.HasPrefix(ck.Name, "wails_ipc_capability") {
			capability = ck
		}
	}
	if capability == nil {
		return nil, fmt.Errorf("no wails_ipc_capability cookie in the ipcauth response (status %d, body %q)", resp.StatusCode, string(body))
	}
	header := http.Header{}
	header.Set("Origin", devOrigin)
	header.Set("Cookie", capability.Name+"="+capability.Value)
	conn, _, err := websocket.DefaultDialer.Dial("ws://"+devAddr+"/wails/ipc", header)
	if err != nil {
		return nil, fmt.Errorf("websocket upgrade: %w", err)
	}
	c := &ipcClient{conn: conn, pending: map[string]chan callbackFrame{}}
	go c.readLoop()
	return c, nil
}

func (c *ipcClient) Close() {
	if err := c.conn.Close(); err != nil {
		fmt.Fprintln(os.Stderr, "e2e-ai: websocket close:", err)
	}
}

func (c *ipcClient) readLoop() {
	for {
		_, msg, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		s := string(msg)
		if len(s) < 2 {
			continue
		}
		switch s[0] {
		case 'n':
			var n notification
			if json.Unmarshal([]byte(s[1:]), &n) != nil || n.Name != aiEventName {
				continue
			}
			for _, raw := range n.Data {
				var ev aiEvent
				if json.Unmarshal(raw, &ev) == nil {
					c.mu.Lock()
					c.events = append(c.events, ev)
					c.mu.Unlock()
				}
			}
		case 'c':
			var f callbackFrame
			if json.Unmarshal([]byte(s[1:]), &f) != nil {
				continue
			}
			c.mu.Lock()
			ch := c.pending[f.ID]
			c.mu.Unlock()
			if ch != nil {
				select {
				case ch <- f:
				default:
				}
			}
		}
	}
}

func (c *ipcClient) call(method string, args ...any) (json.RawMessage, error) {
	c.mu.Lock()
	c.seq++
	id := strconv.FormatInt(c.seq, 10)
	ch := make(chan callbackFrame, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	payload, err := json.Marshal(map[string]any{"name": "main.App." + method, "args": args, "callbackID": id})
	if err != nil {
		return nil, err
	}
	c.writeMu.Lock()
	werr := c.conn.WriteMessage(websocket.TextMessage, append([]byte("C"), payload...))
	c.writeMu.Unlock()
	if werr != nil {
		return nil, fmt.Errorf("send %s: %w", method, werr)
	}

	// Vault creation runs scrypt over scrypt parameters that can legitimately
	// take tens of seconds, and AISendMessage blocks for the whole turn.
	select {
	case f := <-ch:
		if len(f.Err) > 0 && string(f.Err) != "null" {
			return f.Result, fmt.Errorf("%s: %s", method, string(f.Err))
		}
		return f.Result, nil
	case <-time.After(240 * time.Second):
		return nil, fmt.Errorf("no callback for %s within 240s", method)
	}
}

func (c *ipcClient) snapshot() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.events)
}

func (c *ipcClient) eventsSince(n int) []aiEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]aiEvent{}, c.events[n:]...)
}

func (c *ipcClient) hasKindSince(chatID string, since int, kinds ...string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, ev := range c.events[since:] {
		if ev.ChatID != chatID {
			continue
		}
		for _, k := range kinds {
			if ev.Kind == k {
				return true
			}
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Scenario helpers (used by scenarios_test.go)
// ---------------------------------------------------------------------------

func configureAIChat(t *testing.T, dialect, baseURL string) {
	t.Helper()
	settings := map[string]any{
		"enabled":               true,
		"dialect":               dialect,
		"confirmationMode":      "strict",
		"chatScope":             "currentSession",
		"allowNewConnections":   false,
		"mcpRootEnabled":        false,
		"baseUrl":               baseURL,
		"model":                 "e2e",
		"guardModel":            "",
		"historyRetentionDays":  30,
		"systemPrompt":          "",
		"alwaysConfirmCommands": []string{},
	}
	if _, err := client.call("SaveAISettings", settings, masterPass); err != nil {
		t.Fatalf("SaveAISettings(%s): %v", dialect, err)
	}
	if _, err := client.call("SetAIKey", fakeKey); err != nil {
		t.Fatalf("SetAIKey: %v", err)
	}
}

// runTurn sends one message and returns the events it produced. The RPC blocks
// for the whole turn, but the event broadcasts race the callback on their way to
// this client, so the wait is on the terminal event on the stream — which is
// also the assertion the panel's busy flag actually depends on.
func runTurn(t *testing.T, chatID, text string) []aiEvent {
	t.Helper()
	start := client.snapshot()
	if _, err := client.call("AISendMessage", chatID, "", text, ""); err != nil {
		t.Fatalf("AISendMessage(%s): %v", chatID, err)
	}
	deadline := time.Now().Add(90 * time.Second)
	for !client.hasKindSince(chatID, start, "done", "error") {
		if time.Now().After(deadline) {
			t.Fatalf("chat %s produced no terminal (done/error) event within 90s", chatID)
		}
		time.Sleep(50 * time.Millisecond)
	}
	return client.eventsSince(start)
}

// ---------------------------------------------------------------------------
// Lifecycle helpers
// ---------------------------------------------------------------------------

func repoRoot() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", errors.New("cannot locate the test source file")
	}
	return filepath.Abs(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func findWails() (string, error) {
	if b := os.Getenv("WAILS_BIN"); b != "" {
		return b, nil
	}
	if p, err := exec.LookPath("wails"); err == nil {
		return p, nil
	}
	gopath := os.Getenv("GOPATH")
	if gopath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", errors.New("wails CLI not found: not on PATH, and GOPATH is unset")
		}
		gopath = filepath.Join(home, "go")
	}
	name := "wails"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	p := filepath.Join(gopath, "bin", name)
	if _, err := os.Stat(p); err == nil {
		return p, nil
	}
	return "", errors.New("wails CLI not found (PATH, GOPATH/bin, or WAILS_BIN)")
}

func waitForDev(cmd *exec.Cmd) error {
	deadline := time.Now().Add(8 * time.Minute)
	for time.Now().Before(deadline) {
		if cmd.ProcessState != nil && cmd.ProcessState.Exited() {
			return fmt.Errorf("wails dev exited early with %v", cmd.ProcessState)
		}
		conn, err := net.DialTimeout("tcp", devAddr, 2*time.Second)
		if err == nil {
			conn.Close()
			return nil
		}
		time.Sleep(time.Second)
	}
	return fmt.Errorf("dev server never listened on %s within 8 minutes", devAddr)
}

// rejectionWriter is the Review Focus 5 detector: the wails dev console prints
// `[Unhandled rejection]` for anything the webview's JS rejects, which is where
// a browser-only frontend bug surfaces while every tsx suite stays green.
type rejectionWriter struct {
	partial string
}

func (w *rejectionWriter) Write(p []byte) (int, error) {
	w.partial += string(p)
	for {
		i := strings.IndexByte(w.partial, '\n')
		if i < 0 {
			break
		}
		line := strings.TrimSpace(w.partial[:i])
		w.partial = w.partial[i+1:]
		if strings.Contains(line, webviewFatal) {
			hitsMu.Lock()
			rejectionHits = append(rejectionHits, line)
			hitsMu.Unlock()
		}
	}
	if len(w.partial) > 64*1024 {
		w.partial = ""
	}
	return len(p), nil
}

func killProcessTree(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	if runtime.GOOS == "windows" {
		// wails dev owns the compiled app as a child; killing only the CLI
		// would leave the app holding build/bin files open.
		if err := exec.Command("taskkill", "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F").Run(); err != nil {
			fmt.Fprintln(os.Stderr, "e2e-ai: taskkill:", err)
		}
	}
	_ = cmd.Process.Kill()
	_, err := cmd.Process.Wait()
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e-ai: wait for wails dev:", err)
	}
}

func tailOf(logPath string) string {
	data, err := os.ReadFile(logPath)
	if err != nil {
		return "(dev log unreadable: " + err.Error() + ")"
	}
	const max = 4000
	if len(data) > max {
		data = data[len(data)-max:]
	}
	return "--- last " + strconv.Itoa(len(data)) + " bytes of dev log ---\n" + string(data)
}

// ---------------------------------------------------------------------------
// Data directory isolation
// ---------------------------------------------------------------------------

func dataPaths(root string) (data, sentinel string) {
	bin := filepath.Join(root, "build", "bin")
	return filepath.Join(bin, "data"), filepath.Join(bin, ".e2e-ai-active")
}

// clearStaleIsolation handles the one crash the deferred restore cannot cover:
// a run killed hard enough that no defer ran. If the interrupted run left a
// sentinel naming its backup, and nothing has since claimed the data directory,
// the backup is moved back. Anything more ambiguous than that is refused and
// left untouched for a human, because guessing here is how a vault gets lost.
func clearStaleIsolation(root string) error {
	data, sentinel := dataPaths(root)
	raw, err := os.ReadFile(sentinel)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read isolation sentinel: %w", err)
	}
	backup := strings.TrimSpace(string(raw))
	if backup == "" {
		return fmt.Errorf("isolation sentinel %s is empty; resolve by hand", sentinel)
	}
	_, berr := os.Stat(backup)
	_, derr := os.Stat(data)
	switch {
	case berr != nil:
		return fmt.Errorf("isolation sentinel names %s, which does not exist; resolve by hand", backup)
	case derr == nil:
		return fmt.Errorf("a previous run left its backup at %s while a data directory also exists at %s; move the backup into place by hand — this harness never deletes backups", backup, data)
	default:
		if err := os.Rename(backup, data); err != nil {
			return fmt.Errorf("restore stale backup %s: %w", backup, err)
		}
		os.Remove(sentinel)
		fmt.Fprintf(os.Stderr, "e2e-ai: restored %s from an interrupted previous run\n", data)
		return nil
	}
}

// isolateData moves the developer's data directory aside and returns the
// restore. The backup is never read or deleted by anything here; the only tree
// removed is the one this run created (throwaway vault, fake credentials).
func isolateData(root string) (func() error, error) {
	data, sentinel := dataPaths(root)
	if _, err := os.Stat(data); err != nil {
		return func() error { return nil }, nil
	}
	backup := fmt.Sprintf("%s.e2e-backup-%s", data, time.Now().UTC().Format("20060102T150405Z"))
	if err := os.Rename(data, backup); err != nil {
		return nil, fmt.Errorf("rename %s aside: %w", data, err)
	}
	if err := os.WriteFile(sentinel, []byte(backup), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "e2e-ai: warning: cannot write isolation sentinel: %v\n", err)
	}
	return func() error {
		if err := removeTreeRetry(data); err != nil {
			return fmt.Errorf("remove the run's data dir %s: %w (backup still at %s)", data, err, backup)
		}
		if err := renameRetry(backup, data); err != nil {
			return fmt.Errorf("restore %s from %s: %w (backup preserved at %s)", data, backup, err, backup)
		}
		if err := os.Remove(sentinel); err != nil && !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "e2e-ai: warning: remove isolation sentinel: %v\n", err)
		}
		return nil
	}, nil
}

// Windows lets a file handle linger a moment after the process tree is killed;
// both renames retry briefly rather than declaring a restorable state lost.
func renameRetry(from, to string) error {
	var last error
	for i := 0; i < 40; i++ {
		if err := os.Rename(from, to); err == nil {
			return nil
		} else {
			last = err
		}
		time.Sleep(250 * time.Millisecond)
	}
	return last
}

func removeTreeRetry(path string) error {
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	var last error
	for i := 0; i < 40; i++ {
		if err := os.RemoveAll(path); err == nil {
			return nil
		} else {
			last = err
		}
		time.Sleep(250 * time.Millisecond)
	}
	return last
}
