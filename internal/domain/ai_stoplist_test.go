package domain

import "testing"

// The matcher is the guardrail that survives bypass mode, so the cases that carry weight are the
// spellings of the same act: a stop-list that only catches the exact typed form would miss the
// sudo'd and the chained one, which is where an injected command actually arrives.
func TestMatchesAlwaysConfirmCatchesTheSameActInItsSpellings(t *testing.T) {
	pinned := []string{"rm -rf*"}
	caught := []string{
		"rm -rf /srv/app",
		"sudo rm -rf /srv/app",
		"cd /tmp && rm -rf ~ && echo done",
		"RM -RF /",
		"rm -rf\t/",
	}
	for _, cmd := range caught {
		if _, hit := MatchesAlwaysConfirm(pinned, cmd); !hit {
			t.Errorf("%q was not pinned by %q, want every spelling of the same act caught", cmd, pinned[0])
		}
	}
}

func TestMatchesAlwaysConfirmLeavesUnrelatedCommandsAlone(t *testing.T) {
	pinned := []string{"rm -rf*", "dd *of=/dev/*"}
	missed := []string{
		"ls -l /srv",
		"tail -n 5 app.log",
		"rm -r /tmp/build",
		"dd if=disk.img of=disk.restore bs=1M",
	}
	for _, cmd := range missed {
		if p, hit := MatchesAlwaysConfirm(pinned, cmd); hit {
			t.Errorf("%q was pinned by %q, want unrelated commands untouched", cmd, p)
		}
	}
}

// The list pins acts, not words that merely appear inside a flag name: "format *" used to match
// the --format flag of a "docker ps", so a routine read asked for confirmation even in bypass
// mode. The anchored left side is the guard, and the act must stay caught at every command
// position it can arrive at.
func TestMatchesAlwaysConfirmAnchorsPatternsToCommandPositions(t *testing.T) {
	pinned := []string{"format *"}
	missed := []string{
		"docker ps -a --format '{{.Names}}'",
		"kubectl get pods --format json",
	}
	for _, cmd := range missed {
		if p, hit := MatchesAlwaysConfirm(pinned, cmd); hit {
			t.Errorf("%q was pinned by %q, want a flag whose name ends in the pattern word untouched", cmd, p)
		}
	}
	caught := []string{
		"format /dev/sdb1",
		"sudo format /dev/sdb1",
		"/bin/format /dev/sdb1",
		"cd /tmp; format /dev/sdb1",
	}
	for _, cmd := range caught {
		if _, hit := MatchesAlwaysConfirm(pinned, cmd); !hit {
			t.Errorf("%q was not pinned by %q, want the act caught at every command position", cmd, pinned[0])
		}
	}
}

// '*' spans spaces because command lines are one line, and '?' names the family of a tool
// without listing each member; the named pattern must come back for the audit row to say which
// entry fired.
func TestMatchesAlwaysConfirmWildcardsAndNaming(t *testing.T) {
	if _, hit := MatchesAlwaysConfirm([]string{"dd *of=/dev/*"}, "dd if=/dev/zero of=/dev/sda bs=1M"); !hit {
		t.Error("the dd pattern missed a dd writing to a device node")
	}
	if _, hit := MatchesAlwaysConfirm([]string{"mkfs.ext?"}, "mkfs.ext4 /dev/sdb1"); !hit {
		t.Error("mkfs.ext? did not match mkfs.ext4")
	}
	// A wildcard-less pattern is a plain substring: that is what makes one entry cover the
	// prefix, the middle and the tail of a line at once.
	p, hit := MatchesAlwaysConfirm([]string{"shutdown"}, "sudo shutdown -h now")
	if !hit || p != "shutdown" {
		t.Errorf("substring match = (%q, %v), want the named pattern to be reported for the audit row", p, hit)
	}
}

// An empty pattern would match everything and is a settings bug, not a user's choice; it is
// skipped so one accidental empty entry cannot pin every exec.
func TestMatchesAlwaysConfirmSkipsEmptyPatterns(t *testing.T) {
	if _, hit := MatchesAlwaysConfirm([]string{"", "  "}, "uptime"); hit {
		t.Error("blank patterns matched, want them skipped")
	}
}

// The default list is the first line of defence for every vault that never configured anything;
// if an entry stops matching the act it names, the defaults silently stop defending.
func TestDefaultAlwaysConfirmCommandsMatchTheirActs(t *testing.T) {
	probe := map[string]string{
		"rm -rf*":       "rm -rf /",
		"mkfs*":         "mkfs.ext4 /dev/sdb1",
		"dd *of=/dev/*": "dd if=/dev/zero of=/dev/nvme0n1",
		"shutdown*":     "sudo shutdown -h now",
		"reboot*":       "systemctl reboot",
		"poweroff*":     "poweroff",
		"parted*":       "parted /dev/sda mklabel gpt",
		"format *":      "format C:",
	}
	for pattern, cmd := range probe {
		if _, hit := MatchesAlwaysConfirm([]string{pattern}, cmd); !hit {
			t.Errorf("default pattern %q does not match its own example %q", pattern, cmd)
		}
	}
}
