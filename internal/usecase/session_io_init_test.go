package usecase

// InitSessionIO wires the two subsystems a fresh SSH session needs: the terminal
// and the file browser. The terminal is what the user asked for by connecting; the
// file browser is a bonus that some servers refuse or, worse, accept-and-stall.
//
// A server without an sftp subsystem normally rejects the subsystem request and
// sftp.NewClient returns an error at once. Some SSH-only servers instead accept
// the session channel and the subsystem request but never start sftp-server: the
// client then waits forever for the SSH_FXP_VERSION init packet. That hang must
// cost the user the file browser only - never the terminal.

import (
	"context"
	"errors"
	"testing"
	"time"

	"xquakshell/internal/domain"
)

// ioStubVault answers only the settings read InitSessionIO makes; the embedded nil
// interface makes any other VaultRepository call a loud panic, not a silent zero.
type ioStubVault struct {
	domain.VaultRepository
}

func (ioStubVault) GetData() (*domain.VaultData, error) { return &domain.VaultData{}, nil }

type ioStubBridge struct {
	output chan []byte
}

func (b *ioStubBridge) Start(context.Context, domain.SSHClient, domain.PTYOptions) (<-chan []byte, error) {
	return b.output, nil
}
func (b *ioStubBridge) Write([]byte) error          { return nil }
func (b *ioStubBridge) Resize(uint32, uint32) error { return nil }
func (b *ioStubBridge) Close() error                { return nil }

type ioStubBridgeFactory struct {
	bridge *ioStubBridge
}

func (f ioStubBridgeFactory) NewBridge() domain.TerminalPTYBridge { return f.bridge }

// hungSFTPFactory is the misbehaving server: New blocks until the test releases it.
type hungSFTPFactory struct {
	entered chan struct{}
	release chan struct{}
}

func (f *hungSFTPFactory) New(domain.SSHClient, int) (domain.RemoteFS, error) {
	select {
	case f.entered <- struct{}{}:
	default:
	}
	<-f.release
	return nil, errors.New("sftp handshake aborted")
}

// putInitSessionReady seeds the registry the way connectSession leaves a session:
// state ready, live context, ssh client, and a ready broadcast already fired.
func putInitSessionReady(t *testing.T, registry *SessionRegistry, sessionID string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	entry := newSessionEntry(domain.ConnectionSession{
		SessionID: sessionID,
		State:     domain.SessionReady,
	}, ctx, cancel, "conn-1")
	entry.sshClient = &probeSSHClient{}
	// The state transition that normally closes readyCh belongs to connectSession;
	// this fixture starts already-ready, so signal it here.
	close(entry.readyCh)
	registry.Put(sessionID, entry)
}

func TestInitSessionIODoesNotHoldTheTerminalHostageToTheFileBrowser(t *testing.T) {
	registry := NewSessionRegistry()
	svc := NewSessionIOService(SessionIOServiceConfig{
		Registry:          registry,
		VaultRepo:         ioStubVault{},
		PTYBridgeFactory:  ioStubBridgeFactory{bridge: &ioStubBridge{output: make(chan []byte)}},
		SFTPClientFactory: &hungSFTPFactory{entered: make(chan struct{}, 1), release: make(chan struct{})},
	})
	putInitSessionReady(t, registry, "s-hang")

	type result struct {
		out <-chan []byte
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, _, err := svc.InitSessionIO(context.Background(), "s-hang")
		done <- result{out, err}
	}()

	select {
	case r := <-done:
		if r.err != nil || r.out == nil {
			t.Fatalf("InitSessionIO = (%v, %v); want a live terminal channel even though the file browser never opened", r.out, r.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("InitSessionIO is still inside the sftp handshake after 2s; a server that accepts the subsystem request without starting sftp-server must not stop the terminal from streaming")
	}
}

// errSFTPFactory is the well-behaved refusal: sshd rejects the subsystem request
// and the client learns it at once. The user still needs to be told, so the
// outcome has to arrive as a value, not vanish.
type errSFTPFactory struct{}

func (errSFTPFactory) New(domain.SSHClient, int) (domain.RemoteFS, error) {
	return nil, errors.New("subsystem request failed")
}

func TestInitSessionIOReportsTheFileBrowserOutcomeSeparately(t *testing.T) {
	registry := NewSessionRegistry()
	svc := NewSessionIOService(SessionIOServiceConfig{
		Registry:          registry,
		VaultRepo:         ioStubVault{},
		PTYBridgeFactory:  ioStubBridgeFactory{bridge: &ioStubBridge{output: make(chan []byte)}},
		SFTPClientFactory: errSFTPFactory{},
	})
	putInitSessionReady(t, registry, "s-reject")

	out, sftpOpen, err := svc.InitSessionIO(context.Background(), "s-reject")
	if err != nil || out == nil {
		t.Fatalf("InitSessionIO = (%v, %v); the rejected subsystem must not stop the terminal either", out, err)
	}
	if sftpOpen == nil {
		t.Fatal("InitSessionIO must hand back a file-browser result channel; a silent no is what left the user with an unexplained empty panel")
	}
	select {
	case r := <-sftpOpen:
		if r.Err == nil {
			t.Fatal("want the subsystem failure on the result channel; got a success-shaped result")
		}
		if r.Path != "" {
			t.Errorf("Path = %q after a failed open; want empty", r.Path)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the file-browser result never arrived")
	}
	if fs, fsErr := svc.GetRemoteFS("s-reject"); fsErr == nil && fs != nil {
		t.Fatal("a failed subsystem open must not leave a usable file browser behind")
	}
}
