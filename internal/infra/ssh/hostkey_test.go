package ssh

import (
	"testing"

	"xquakshell/internal/domain"
)

// The SSH callback stores and checks a known_hosts entry under normalizeHostPort's spelling, and the
// AI broker asks the same question through domain.KnownHostField. They must be the same string for a
// host+port, or an AI open to a host the user has connected to a hundred times is refused as "host
// key is not known yet" while the user's own connect to it succeeds - the exact false refusal this
// guards against. Keying both to the dial address HostPort(host,port) is the mismatch to avoid.
func TestNormalizeHostPortAgreesWithKnownHostField(t *testing.T) {
	cases := []struct {
		host string
		port int
	}{
		{"192.168.31.28", 22},
		{"db.example.com", 22},
		{"db.example.com", 2222},
		{"::1", 22},
		{"::1", 2222},
	}
	for _, c := range cases {
		// The callback receives the address the ssh client dialed, which is HostPort's form.
		dialed := domain.HostPort(c.host, c.port)
		fromCallback := normalizeHostPort(dialed, nil)
		fromField := domain.KnownHostField(c.host, c.port)
		if fromCallback != fromField {
			t.Errorf("for %s:%d the callback names %q but the broker asks %q; they must key one entry",
				c.host, c.port, fromCallback, fromField)
		}
	}
}
