package domain

import (
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// NormalizeHost returns the one spelling of a host that every dialer, jump hop
// and known_hosts lookup agrees on.
//
// An IPv6 literal reaches here in whatever form the user typed or a config
// carried: compressed or fully expanded, upper or lower case, with or without
// the brackets URLs and ssh_config use, with a zone. netip prints the RFC 5952
// canonical form, so `2A0F:0CDC6:0500::0002` and `[2a0f:cdc6:500::2]` key the
// same known_hosts entry instead of prompting for the same server twice.
// Hostnames and IPv4 literals pass through trimmed and otherwise untouched.
func NormalizeHost(host string) string {
	h := strings.TrimSpace(host)
	if len(h) >= 2 && h[0] == '[' && h[len(h)-1] == ']' {
		h = h[1 : len(h)-1]
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		return addr.String()
	}
	return h
}

// HostPort builds a dialable "host:port" address. It is the only correct way to
// join the two: a bare `host + ":" + port` makes every IPv6 literal unparseable
// ("too many colons in address"), because only brackets separate its colons
// from the port's.
func HostPort(host string, port int) string {
	return net.JoinHostPort(NormalizeHost(host), strconv.Itoa(port))
}

// KnownHostField is how a known_hosts entry NAMES a host:port, which is not the
// same string as HostPort and must not be. A default-port (22) SSH target is
// written as the bare host and any other port as [host]:port - exactly what the
// SSH HostKeyCallback records when it verifies a dial (infra/ssh normalizeHostPort)
// and what KnownHostsRepo.Check later looks the entry up by.
//
// Asking with HostPort instead is a real bug, not a cosmetic one: for a port-22
// host it searches for "host:22" among entries stored as "host", finds nothing,
// and reports a host the user has connected to a hundred times as never verified
// - which is exactly the false "connect once manually first" an AI open hits while
// the human's own connection to the same server succeeds. Keep this the mirror of
// normalizeHostPort so the two paths key one entry.
func KnownHostField(host string, port int) string {
	h := NormalizeHost(host)
	if port == 22 {
		return h
	}
	return "[" + h + "]:" + strconv.Itoa(port)
}
