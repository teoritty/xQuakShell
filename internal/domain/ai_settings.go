package domain

import (
	"slices"
	"strings"
)

// AISettings is the AI integration section of AppSettings: the master switch, the endpoint the user
// configured, and the policy knobs the operations broker reads on every call.
//
// It deliberately holds no credential. Anything in AppSettings crosses the Wails bridge inside
// AppSettingsDTO and so round-trips to the frontend, which is the one place an API key must not be;
// the key is vault material and lives with the rest of them.
type AISettings struct {
	Enabled              bool   `json:"enabled,omitempty"`
	Dialect              string `json:"dialect,omitempty"`
	ConfirmationMode     string `json:"confirmationMode,omitempty"`
	ChatScope            string `json:"chatScope,omitempty"`
	AllowNewConnections  bool   `json:"allowNewConnections,omitempty"`
	MCPRootEnabled       bool   `json:"mcpRootEnabled,omitempty"`
	BaseURL              string `json:"baseUrl,omitempty"`
	Model                string `json:"model,omitempty"`
	GuardModel           string `json:"guardModel,omitempty"`
	HistoryRetentionDays int    `json:"historyRetentionDays,omitempty"`

	// SystemPrompt is the user's addition to the built-in chat system prompt. It is additive by
	// design: the built-in carries the invariants a model cannot infer (refusals are relayed, not
	// retried), and letting a text box delete those would make the worst prompt editor a footgun.
	// Empty means "built-in only".
	SystemPrompt string `json:"systemPrompt,omitempty"`

	// AlwaysConfirmCommands pins the worst exec commands to the confirmation dialog even in bypass
	// mode. Unlike every other field here it carries no omitempty: an empty non-nil list is a
	// choice ("I want no pinned commands") and omitempty would erase it on the next load, where
	// nil means "this vault never mentioned the field" and normalizes to the defaults.
	AlwaysConfirmCommands []string `json:"alwaysConfirmCommands"`
}

// The closed sets the policy reads. They stay plain strings on the struct rather than distinct types
// because the value that arrives was decoded out of a JSON vault file, where any string is possible;
// Normalized is the step that turns whatever was stored into one of these, and nothing downstream
// has to defend against anything else.
const (
	AIDialectOpenAI, AIDialectAnthropic              = "openai", "anthropic"
	AIConfirmStrict, AIConfirmGuard, AIConfirmBypass = "strict", "guard", "bypass"
	AIChatScopeCurrent, AIChatScopeAll               = "currentSession", "allOpenSessions"
)

// AIHistoryNever keeps saved chat conversations forever; the positive values are the retention
// window in days. The default matters more here than it looks: every vault written before this
// field existed decodes it as 0, so 0 has to normalize to the default and never-prune gets a value
// of its own, or a routine upgrade would silently turn "keeps for a month" into "keeps forever"
// on data that may contain remote output.
const (
	AIHistoryNever            = -1
	AIHistoryDefaultDays      = 30
	AIHistoryRetentionMaxDays = 180
)

var aiHistoryWindows = map[int]bool{AIHistoryNever: true, 30: true, 90: true, 180: true}

// Bounds on the two free-form guardrail fields. The prompt rides on every turn of every chat, so
// its cap is a cost cap as much as a sanity cap; the stop-list caps keep the per-call matching (a
// regex per pattern over a command bounded by AIExecOutputLimit inputs) trivially cheap and the
// settings dialog scrollable. A stored value over a cap is clipped, never rejected: the vault may
// have been written by a future build with larger caps, and refusing to open is for schemas, not
// for text fields.
const (
	AISystemPromptMaxRunes = 4000
	aiStopListMaxPatterns  = 100
	aiStopPatternMaxRunes  = 120
)

// DefaultAlwaysConfirmCommands is the starter stop-list every vault that never mentioned the field
// gets. The patterns are deliberately blunt: each matches anywhere in the command line, so one
// entry catches the plain, the sudo'd and the chained form of the same act. mkfs/parted/format
// destroy data behind a confirmation nobody can un-confirm; a false positive here costs one extra
// dialog, which is the correct trade against a false negative.
func DefaultAlwaysConfirmCommands() []string {
	return []string{
		"rm -rf*",
		"rm -fr*",
		"mkfs*",
		"dd *of=/dev/*",
		"shutdown*",
		"reboot*",
		"poweroff*",
		"parted*",
		"format *",
	}
}

// DefaultAISettings is the shape of a vault that has never mentioned AI: feature off, both doors
// closed, the mode that asks the most, the scope that reaches the least, and no endpoint at all.
// Naming a gate here would send a user's prompts somewhere they never chose.
func DefaultAISettings() AISettings {
	return AISettings{
		Dialect:               AIDialectOpenAI,
		ConfirmationMode:      AIConfirmStrict,
		ChatScope:             AIChatScopeCurrent,
		HistoryRetentionDays:  AIHistoryDefaultDays,
		AlwaysConfirmCommands: DefaultAlwaysConfirmCommands(),
	}
}

// Normalized replaces an enum field that is empty or holds something the policy has no rule for with
// its default. The empty case is the common one — every vault written before this feature exists
// carries nothing — and the unrecognised case is the one that must not survive: a switch over the raw
// string would match no arm and answer with whatever its default branch happens to be, which is how a
// corrupted settings blob ends up choosing a confirmation mode.
func (s AISettings) Normalized() AISettings {
	if s.Dialect != AIDialectOpenAI && s.Dialect != AIDialectAnthropic {
		s.Dialect = AIDialectOpenAI
	}
	if s.ConfirmationMode != AIConfirmStrict && s.ConfirmationMode != AIConfirmGuard && s.ConfirmationMode != AIConfirmBypass {
		s.ConfirmationMode = AIConfirmStrict
	}
	if s.ChatScope != AIChatScopeAll {
		s.ChatScope = AIChatScopeCurrent
	}
	// 0 is "this vault never heard of the field", not a window anyone chose; only the four named
	// values survive. Anything else - a hand-edited blob, a future build's value this one does not
	// know - falls back to the default rather than being honored or deleted.
	if !aiHistoryWindows[s.HistoryRetentionDays] {
		s.HistoryRetentionDays = AIHistoryDefaultDays
	}
	s.SystemPrompt = clipRunes(strings.TrimSpace(s.SystemPrompt), AISystemPromptMaxRunes)
	s.AlwaysConfirmCommands = normalizeStopList(s.AlwaysConfirmCommands)
	return s
}

// normalizeStopList turns whatever the blob held into the list the broker matches against: nil
// (the field never existed) becomes the defaults, an explicit empty list stays empty, and the
// entries are trimmed, deduplicated and clipped. Order is preserved because the settings dialog
// shows the list in stored order, and the first matching pattern is what the audit row quotes.
func normalizeStopList(in []string) []string {
	if in == nil {
		return DefaultAlwaysConfirmCommands()
	}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		p := clipRunes(strings.TrimSpace(raw), aiStopPatternMaxRunes)
		if p == "" || slices.Contains(out, p) {
			continue
		}
		out = append(out, p)
		if len(out) >= aiStopListMaxPatterns {
			break
		}
	}
	return out
}

// clipRunes cuts on runes so a truncation cannot split a multibyte character, and counts runes
// rather than bytes because the caps are what a user types, not what a wire carries.
func clipRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// WeakensConfirmation reports whether moving from prev's mode to this one asks the user to confirm
// less, which is the change that has to cost the master password: the setting is reachable by anyone
// sitting at an unlocked workstation, and it decides whether instructions injected through a remote
// server's output get executed without anybody being asked.
func (s AISettings) WeakensConfirmation(prev AISettings) bool {
	// Editing the stop-list changes the guardrail that survives bypass mode, and an attacker at an
	// unlocked workstation only has to delete one entry to disarm it. The comparison is set
	// equality: order never changes what matches, so a reorder is not a weakening, but any entry
	// added or removed - including by trimming or dedup - costs the re-authentication.
	if !sameStopList(s.AlwaysConfirmCommands, prev.AlwaysConfirmCommands) {
		return true
	}
	if s.ConfirmationMode == prev.ConfirmationMode {
		return false
	}
	// An unset stored mode was never chosen by anyone, so naming a mode explicitly is not provably
	// an upgrade. Guessing the wrong way here costs one extra password prompt; guessing the other way
	// costs an unconfirmed action, so the tie goes to asking.
	if prev.ConfirmationMode == "" {
		return true
	}
	return aiConfirmStrictness(s.ConfirmationMode) > aiConfirmStrictness(prev.ConfirmationMode)
}

// aiConfirmStrictness orders the modes by how much they put in front of the user. An unrecognised
// value ranks as the strictest, so a move away from a garbled stored value reads as a downgrade and
// gets the re-authentication.
func aiConfirmStrictness(mode string) int {
	switch mode {
	case AIConfirmBypass:
		return 2
	case AIConfirmGuard:
		return 1
	default:
		return 0
	}
}

// sameStopList compares the two lists as sets. Normalized has already trimmed, clipped and
// deduplicated both sides, so the comparison can be a sorted copy and nothing else can smuggle a
// difference in through spacing or repetition.
func sameStopList(a, b []string) bool {
	as, bs := slices.Clone(a), slices.Clone(b)
	slices.Sort(as)
	slices.Sort(bs)
	return slices.Equal(as, bs)
}
