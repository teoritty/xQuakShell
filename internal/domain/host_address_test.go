package domain

import (
	"net"
	"testing"
)

func TestHostPortDialsEveryIPv6Spelling(t *testing.T) {
	const want = "[2a0f:cdc6:500:3399::2]:22"
	for _, host := range []string{
		"2a0f:cdc6:500:3399::2",
		"2a0f:cdc6:0500:3399:0000:0000:0000:0002",
		"2A0F:CDC6:500:3399::2",
		"[2a0f:cdc6:500:3399::2]",
		"  2a0f:cdc6:500:3399::2 ",
	} {
		got := HostPort(host, 22)
		if got != want {
			t.Errorf("HostPort(%q, 22) = %q, want %q; every spelling of one address must key the same host", host, got, want)
		}
		if _, _, err := net.SplitHostPort(got); err != nil {
			t.Errorf("HostPort(%q, 22) = %q is not dialable: %v", host, got, err)
		}
	}
}

func TestHostPortKeepsShortAndScopedIPv6(t *testing.T) {
	cases := map[string]string{
		"::1":          "[::1]:2222",
		"fe80::1%eth0": "[fe80::1%eth0]:2222",
		"[::]":         "[::]:2222",
	}
	for host, want := range cases {
		if got := HostPort(host, 2222); got != want {
			t.Errorf("HostPort(%q, 2222) = %q, want %q", host, got, want)
		}
	}
}

func TestHostPortLeavesNamesAndIPv4Alone(t *testing.T) {
	cases := map[string]string{
		"example.com": "example.com:22",
		"10.0.0.1":    "10.0.0.1:22",
		" bastion ":   "bastion:22",
	}
	for host, want := range cases {
		if got := HostPort(host, 22); got != want {
			t.Errorf("HostPort(%q, 22) = %q, want %q; only IPv6 literals are rewritten", host, got, want)
		}
	}
}

// A known_hosts entry is not keyed by the dial address. Port 22 is the bare host and other ports
// are bracketed - the spelling the SSH HostKeyCallback writes and reads. This is why asking an
// already-verified host by HostPort reports it unknown: for port 22 the two differ, so a lookup for
// "host:22" matches nothing stored as "host".
func TestKnownHostFieldIsTheKnownHostsSpellingNotTheDialAddress(t *testing.T) {
	cases := []struct {
		host string
		port int
		want string
	}{
		{"192.168.31.28", 22, "192.168.31.28"},
		{"db.example.com", 22, "db.example.com"},
		{" bastion ", 22, "bastion"},
		{"db.example.com", 2222, "[db.example.com]:2222"},
		{"::1", 2222, "[::1]:2222"},
	}
	for _, c := range cases {
		if got := KnownHostField(c.host, c.port); got != c.want {
			t.Errorf("KnownHostField(%q, %d) = %q, want %q", c.host, c.port, got, c.want)
		}
	}
	// The whole reason the two functions coexist: at the default port they disagree, and the
	// entry is stored as the bare field.
	if KnownHostField("192.168.31.28", 22) == HostPort("192.168.31.28", 22) {
		t.Error("KnownHostField and HostPort must differ at port 22; otherwise a stored bare entry would not be found")
	}
	if !KnownHostMatches(KnownHostField("192.168.31.28", 22), "192.168.31.28") {
		t.Error("the field an AI lookup asks with must match the bare entry a manual connect stored")
	}
}
