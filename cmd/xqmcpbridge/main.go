// xqmcpbridge is the harness-facing half of the MCP door: it speaks MCP over stdio for an agent
// harness and the internal xq-mcp/1 protocol over a loopback socket to a running xQuakShell. It
// holds no credentials of its own - the pairing token comes from the endpoint file the
// application writes while pairing is on - and it decides nothing about tools, sessions or
// confirmations: every request is one line at the door, where the broker applies the same policy
// the in-app chat panel goes through.
package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"xquakshell/internal/domain"
)

// dialTimeout is generous for a loopback connect and short enough that a dead endpoint file (an
// application that quit without removing it) fails in a moment rather than at the harness's own
// server-start timeout.
const dialTimeout = 3 * time.Second

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stderr))
}

func run(args []string, in io.Reader, stderr io.Writer) int {
	if len(args) < 1 || args[0] == "" {
		fmt.Fprintln(stderr, "usage: xqmcpbridge <endpoint file written by xQuakShell>")
		return exitNoEndpoint
	}
	// #nosec G703 -- the path is the endpoint file the person configuring this harness chose and
	// passed on the command line; reading it is the program's entire purpose. Nothing is written,
	// resolved or deleted from this value, and the file's only security-relevant field (the token)
	// is checked by the application, not trusted here.
	raw, err := os.ReadFile(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "no endpoint file at %s - start xQuakShell with Settings → AI → local harness enabled\n", args[0])
		return exitNoEndpoint
	}
	ep, err := parseEndpoint(raw)
	if err != nil {
		fmt.Fprintf(stderr, "%v - re-enable the local harness in xQuakShell settings\n", err)
		return exitNoEndpoint
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", ep.Port), dialTimeout)
	if err != nil {
		fmt.Fprintf(stderr, "no xQuakShell listener on port %d - is the application running with the local harness enabled?\n", ep.Port)
		return exitNoEndpoint
	}

	localRoot, err := os.Getwd()
	if err != nil {
		localRoot = ""
	}
	client := newDoorClient(conn, domain.AIMCPHello{LocalRoot: localRoot})
	ack, ackErr := client.handshake(ep.Token)
	msg, code := decideHandshake(AppVersion, ep.Token, ack, ackErr)
	if code != exitClean {
		fmt.Fprintf(stderr, "xqmcpbridge: %s\n", msg)
		return code
	}
	return serveStdio(in, os.Stdout, client)
}
