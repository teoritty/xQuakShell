//go:build e2e_ui

// Command sshd is the SSH server the detached-window UI e2e (run.ps1) connects to: an echoing
// shell and an SFTP subsystem, so a detached SSH tab can be checked end to end - terminal and file
// panel. Behind the e2e_ui tag so ordinary builds, vet and gosec never see a test server that
// accepts a fixed password.
package main

import (
	"crypto/ed25519"
	"io"
	"log"
	"net"
	"os"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

func main() {
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i)
	}
	signer, err := ssh.NewSignerFromKey(ed25519.NewKeyFromSeed(seed))
	if err != nil {
		log.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		if string(p) == "E2e-Ssh-Pass-1" {
			return nil, nil
		}
		return nil, io.EOF
	}}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:"+os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	for {
		nc, err := ln.Accept()
		if err != nil {
			log.Fatal(err)
		}
		go serve(nc, cfg)
	}
}

func serve(nc net.Conn, cfg *ssh.ServerConfig) {
	sc, chans, reqs, err := ssh.NewServerConn(nc, cfg)
	if err != nil {
		return
	}
	defer sc.Close()
	go ssh.DiscardRequests(reqs)
	for nch := range chans {
		ch, rq, err := nch.Accept()
		if err != nil {
			continue
		}
		go func() {
			for r := range rq {
				switch r.Type {
				case "subsystem":
					r.Reply(true, nil)
					if s, err := sftp.NewServer(ch); err == nil {
						_ = s.Serve()
					}
					return
				case "shell":
					r.Reply(true, nil)
					io.WriteString(ch, "e2e-shell$ ")
					go echo(ch)
				default:
					r.Reply(true, nil)
				}
			}
		}()
	}
}

// echo plays a terminal: what is typed comes back, and Enter starts a new prompt line.
func echo(ch ssh.Channel) {
	buf := make([]byte, 1024)
	for {
		n, err := ch.Read(buf)
		if err != nil {
			return
		}
		for _, b := range buf[:n] {
			if b == '\r' {
				io.WriteString(ch, "\r\ne2e-shell$ ")
				continue
			}
			ch.Write([]byte{b})
		}
	}
}
