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
// alike.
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

// stopPatternRegexp wraps the pattern in .* on both sides ("find it anywhere in the line") and
// translates the two wildcards; everything else is quoted to a literal.
func stopPatternRegexp(pattern string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString(`(?s).*`)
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
