package domain

import (
	"reflect"
	"testing"
)

// The enum fallbacks matter because these values arrive from a vault file: a hand-edited settings
// blob, a build from another branch, or a field written by a future version can all put a string in
// ConfirmationMode that the broker has no rule for. A mode the broker does not recognise must never
// reach the policy check, where it would match no branch and be judged by whatever the default case
// happens to be. Each case names which field fell back, because the failure worth reading is "which
// value silently became a different one", not "normalized returned the wrong struct".
func TestAISettingsNormalized(t *testing.T) {
	cases := []struct {
		name                 string
		in                   AISettings
		dialect, mode, scope string
	}{
		{
			name: "a zero value gets the safe defaults",
			in:   AISettings{},
			// An empty ConfirmationMode must become strict, not bypass: the absent value is the
			// one every vault written before this feature existed carries.
			dialect: AIDialectOpenAI,
			mode:    AIConfirmStrict,
			scope:   AIChatScopeCurrent,
		},
		{
			name:    "an explicit anthropic dialect survives",
			in:      AISettings{Dialect: AIDialectAnthropic},
			dialect: AIDialectAnthropic,
			mode:    AIConfirmStrict,
			scope:   AIChatScopeCurrent,
		},
		{
			name:    "an unknown dialect falls back to openai",
			in:      AISettings{Dialect: "zoo"},
			dialect: AIDialectOpenAI,
			mode:    AIConfirmStrict,
			scope:   AIChatScopeCurrent,
		},
		{
			name:    "an unknown confirmation mode falls back to strict",
			in:      AISettings{ConfirmationMode: "zoo"},
			dialect: AIDialectOpenAI,
			mode:    AIConfirmStrict,
			scope:   AIChatScopeCurrent,
		},
		{
			name:    "an unknown chat scope falls back to the current session",
			in:      AISettings{ChatScope: "zoo"},
			dialect: AIDialectOpenAI,
			mode:    AIConfirmStrict,
			scope:   AIChatScopeCurrent,
		},
		{
			name:    "guard is a real mode and survives",
			in:      AISettings{ConfirmationMode: AIConfirmGuard},
			dialect: AIDialectOpenAI,
			mode:    AIConfirmGuard,
			scope:   AIChatScopeCurrent,
		},
		{
			name:    "bypass is a real mode and survives, so weakening stays detectable",
			in:      AISettings{ConfirmationMode: AIConfirmBypass},
			dialect: AIDialectOpenAI,
			mode:    AIConfirmBypass,
			scope:   AIChatScopeCurrent,
		},
		{
			name:    "the all-sessions scope survives",
			in:      AISettings{ChatScope: AIChatScopeAll},
			dialect: AIDialectOpenAI,
			mode:    AIConfirmStrict,
			scope:   AIChatScopeAll,
		},
		{
			name:    "normalizing does not rewrite a valid set",
			in:      AISettings{Dialect: AIDialectAnthropic, ConfirmationMode: AIConfirmGuard, ChatScope: AIChatScopeAll},
			dialect: AIDialectAnthropic,
			mode:    AIConfirmGuard,
			scope:   AIChatScopeAll,
		},
	}
	for _, tc := range cases {
		got := tc.in.Normalized()
		if got.Dialect != tc.dialect {
			t.Errorf("%s: dialect = %q, want %q", tc.name, got.Dialect, tc.dialect)
		}
		if got.ConfirmationMode != tc.mode {
			t.Errorf("%s: confirmation mode = %q, want %q", tc.name, got.ConfirmationMode, tc.mode)
		}
		if got.ChatScope != tc.scope {
			t.Errorf("%s: chat scope = %q, want %q", tc.name, got.ChatScope, tc.scope)
		}
	}
}

// Normalization is allowed to change the three enum fields and the retention window, and nothing
// else. A normalization that quietly cleared BaseURL or Model would show the user a saved setting
// in the dialog and send a different one to the broker, which is the kind of bug that reads as a
// flaky provider.
func TestAISettingsNormalizedKeepsEverythingElse(t *testing.T) {
	in := AISettings{
		Enabled:              true,
		AllowNewConnections:  true,
		MCPRootEnabled:       true,
		BaseURL:              "https://gateway.example/v1",
		Model:                "some-model",
		GuardModel:           "some-guard-model",
		HistoryRetentionDays: 90,
	}
	want := in
	want.Dialect = AIDialectOpenAI
	want.ConfirmationMode = AIConfirmStrict
	want.ChatScope = AIChatScopeCurrent
	want.AlwaysConfirmCommands = DefaultAlwaysConfirmCommands()
	if got := in.Normalized(); !reflect.DeepEqual(got, want) {
		t.Errorf("normalized settings = %+v, want the input's own values with only the enums and the unset retention defaulted: %+v", got, want)
	}
}

// The retention window has exactly four values, and the clamp matters beyond tidiness: every vault
// written before the field existed decodes it as 0, and 0 must become the default month - not
// "never prune", and not a window that would delete the history a user expects to still be there.
func TestAISettingsNormalizedClampsHistoryRetention(t *testing.T) {
	cases := []struct {
		name     string
		in, want int
	}{
		{"an older vault's zero becomes the default window", 0, AIHistoryDefaultDays},
		{"never survives untouched", AIHistoryNever, AIHistoryNever},
		{"90 days survives untouched", 90, 90},
		{"180 days survives untouched", 180, 180},
		{"an unlisted window falls back to the default", 45, AIHistoryDefaultDays},
		{"a negative other than never falls back too", -7, AIHistoryDefaultDays},
	}
	for _, tc := range cases {
		got := AISettings{HistoryRetentionDays: tc.in}.Normalized().HistoryRetentionDays
		if got != tc.want {
			t.Errorf("%s: retention = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// Defaults are the shape of the safe configuration: an opt-in feature, the strongest confirmation
// mode, the narrowest scope, no endpoint configured. A default that turned the feature on, or that
// picked a gate without being told to, would be a change to every existing vault.
func TestDefaultAISettingsIsTheSafeShape(t *testing.T) {
	got := DefaultAISettings()
	if got.Enabled {
		t.Error("AI must be off until the user turns it on")
	}
	if got.AllowNewConnections {
		t.Error("opening new connections must be off until the user turns it on")
	}
	if got.MCPRootEnabled {
		t.Error("the MCP door must be closed until the user opens it")
	}
	if got.ConfirmationMode != AIConfirmStrict {
		t.Errorf("confirmation mode = %q, want %q", got.ConfirmationMode, AIConfirmStrict)
	}
	if got.ChatScope != AIChatScopeCurrent {
		t.Errorf("chat scope = %q, want %q", got.ChatScope, AIChatScopeCurrent)
	}
	if got.BaseURL != "" || got.Model != "" || got.GuardModel != "" {
		t.Errorf("no endpoint may be configured by default, got base URL %q, model %q, guard model %q", got.BaseURL, got.Model, got.GuardModel)
	}
	if got.Dialect != AIDialectOpenAI {
		t.Errorf("dialect = %q, want %q; the wire dialect is chosen explicitly, never sniffed from a base URL", got.Dialect, AIDialectOpenAI)
	}
	if !reflect.DeepEqual(got, (AISettings{}).Normalized()) {
		t.Errorf("defaults = %+v, want them to equal the normalized zero value", got)
	}
}

// Every downgrade of the confirmation policy has to cost the master password, because an attacker
// sitting at an unlocked workstation reaches this setting and the setting decides whether their
// injected instructions get executed unasked. So a change is a weakening unless it is provably not
// one: the same mode, or a move up the strictness ladder.
func TestAISettingsWeakensConfirmation(t *testing.T) {
	cases := []struct {
		name       string
		prev, next string
		want       bool
	}{
		{"strict to bypass weakens", AIConfirmStrict, AIConfirmBypass, true},
		{"strict to guard weakens", AIConfirmStrict, AIConfirmGuard, true},
		{"guard to bypass weakens", AIConfirmGuard, AIConfirmBypass, true},
		{"bypass to strict does not weaken", AIConfirmBypass, AIConfirmStrict, false},
		{"bypass to guard does not weaken", AIConfirmBypass, AIConfirmGuard, false},
		{"guard to strict does not weaken", AIConfirmGuard, AIConfirmStrict, false},
		{"restating the same mode is not a weakening", AIConfirmGuard, AIConfirmGuard, false},
		{"restating strict is not a weakening", AIConfirmStrict, AIConfirmStrict, false},
		// An unset stored value has never been chosen by anyone, so naming a mode explicitly is
		// not provably an upgrade: the cheap side of the mistake is one password prompt.
		{"unset to strict counts as a weakening", "", AIConfirmStrict, true},
		{"unset to guard counts as a weakening", "", AIConfirmGuard, true},
		{"unset to bypass counts as a weakening", "", AIConfirmBypass, true},
		{"leaving it unset is not a change", "", "", false},
		{"an unreadable stored mode ranks as the strictest", "zoo", AIConfirmBypass, true},
		{"an unreadable stored mode to guard counts as a weakening", "zoo", AIConfirmGuard, true},
	}
	for _, tc := range cases {
		prev := AISettings{ConfirmationMode: tc.prev}
		next := AISettings{ConfirmationMode: tc.next}
		if got := next.WeakensConfirmation(prev); got != tc.want {
			t.Errorf("%s: WeakensConfirmation(%q -> %q) = %v, want %v", tc.name, tc.prev, tc.next, got, tc.want)
		}
	}
}
