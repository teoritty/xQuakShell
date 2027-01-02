package domain

import (
	"regexp"
	"strings"
)

// MatchesAlwaysConfirm reports whether a command handed to the exec tool is pinned to the
// confirmation dialog, and names the pattern that caught it for the audit row.
//
// A pattern matches a contiguous part of the command, case-insensitively: '*' is any run of
// characters (including spaces, because command lines are one line), '?' is exactly one
// character, and a pattern with no wildcard is a plain substring. That is why one entry,
// "rm -rf*", catches the plain form, the sudo'd one and the chained "echo hi && rm -rf ~"
// alike. A pattern that does not open with '*' can begin only at the start of the command or
// after a character that cannot be part of a command word: a flag named after the act is not
// the act, so "--format ..." is not "format *".
//
// Regular expressions are deliberately not exposed to the user: the person writing a guardrail
// types commands, and regex syntax would turn the settings field into a parse-error UX. The
// pattern is compiled by quoting every literal and mapping only '*' and '?' - and since the
// engine is Go's RE2 (linear time) over a pattern already clipped to aiStopPatternMaxRunes, a
// hostile vault cannot turn the guardrail itself into a CPU trap. A pattern this code cannot
// compile fails closed: it counts as a match, because the failure mode of a guardrail is a
// dialog, never a silent pass.
func MatchesAlwaysConfirm(patterns []string, command string) (pattern string, matched bool) {
	lowered := strings.ToLower(command)
	for _, p := range patterns {
		if p == "" {
			continue
		}
		re, err := stopPatternRegexp(strings.ToLower(p))
		if err != nil {
			return p, true
		}
		if re.MatchString(lowered) {
			return p, true
		}
	}
	return "", false
}

// stopPatternRegexp translates the two wildcards and quotes everything else to a literal. The
// right side stays open ("find it anywhere after"); the left side of a pattern that does not
// itself open with '*' is anchored to a command position - the start of the line or a character
// that cannot be part of a command word. Hyphen is deliberately not such a separator: counting
// it one pinned "docker ps --format '{{.Names}}'" to the default "format *" entry, and a routine
// read then needed a confirmation dialog even in bypass mode. Slash stays a separator, because
// "/bin/format /dev/sda" is exactly the act that entry exists to catch.
func stopPatternRegexp(pattern string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString(`(?s)`)
	if strings.HasPrefix(pattern, "*") {
		b.WriteString(`.*`)
	} else {
		b.WriteString(`(?:^|[^0-9A-Za-z_-])`)
	}
	var lit strings.Builder
	flush := func() {
		if lit.Len() > 0 {
			b.WriteString(regexp.QuoteMeta(lit.String()))
			lit.Reset()
		}
	}
	for _, r := range pattern {
		switch r {
		case '*':
			flush()
			b.WriteString(`.*`)
		case '?':
			flush()
			b.WriteString(`.`)
		default:
			lit.WriteRune(r)
		}
	}
	flush()
	b.WriteString(`.*`)
	return regexp.Compile(b.String())
}
