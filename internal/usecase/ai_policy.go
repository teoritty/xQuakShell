package usecase

import "xquakshell/internal/domain"

// aiPolicyFor is the confirmation policy for one tool call, kept out of the broker so the whole
// rule reads as a table and is tested as one.
//
// The ai prefix is load-bearing, not decoration: policyFor already names a key-passphrase rule in
// this package, and a broker rule called by the unqualified name would read as the general one.
func aiPolicyFor(mode string, cls domain.AIOpClass) domain.AIVerdict {
	switch {
	case cls == domain.AIOpRead:
		// Reading is how the model finds out what is there, and gating it costs the user a dialog
		// per turn without protecting anything: the damage an injected model can do goes through
		// the write tools. Download counts as write, because it writes local state the harness
		// directs.
		return domain.AIVerdictAllow
	case mode == domain.AIConfirmBypass:
		// Reaching this mode already cost the master password, and the call is still audited.
		return domain.AIVerdictAllow
	default:
		// strict, plus every mode this release does not recognise: a write goes in front of the
		// user. guard lands here too, until the second model that would judge it is wired - a tier
		// that cannot judge must not fall through to the permissive arm, so an unwired guard fails
		// closed to a human rather than to an allow.
		return domain.AIVerdictManual
	}
}
