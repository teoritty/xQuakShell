package domain

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// The stop-list distinguishes two shapes the blob can carry: nil means the field never existed
// and the vault gets the defaults, while an explicit empty list is a decision ("pin nothing")
// and must survive normalization rather than being repopulated behind the user's back.
func TestNormalizedStopListKeepsNilAndEmptyApart(t *testing.T) {
	got := AISettings{}.Normalized().AlwaysConfirmCommands
	if !reflect.DeepEqual(got, DefaultAlwaysConfirmCommands()) {
		t.Errorf("unset list normalized to %q, want the defaults", got)
	}
	if got := (AISettings{AlwaysConfirmCommands: []string{}}).Normalized().AlwaysConfirmCommands; len(got) != 0 {
		t.Errorf("an explicit empty list normalized to %q, want it kept empty: silently repopulating it revokes a choice the user made", got)
	}
}

func TestNormalizedStopListCleansEntries(t *testing.T) {
	in := []string{"  rm -rf* ", "", "rm -rf*", strings.Repeat("a", aiStopPatternMaxRunes+80), "mkfs*"}
	got := AISettings{AlwaysConfirmCommands: in}.Normalized().AlwaysConfirmCommands
	if len(got) != 3 {
		t.Fatalf("cleaned list = %q, want blank and duplicate entries dropped", got)
	}
	if got[0] != "rm -rf*" {
		t.Errorf("first entry = %q, want the padded one trimmed, not rewritten", got[0])
	}
	if utf8.RuneCountInString(got[1]) != aiStopPatternMaxRunes {
		t.Errorf("the over-long pattern kept %d runes, want it clipped to %d rather than dropped", utf8.RuneCountInString(got[1]), aiStopPatternMaxRunes)
	}

	many := make([]string, aiStopListMaxPatterns+50)
	for i := range many {
		many[i] = "pat" + string(rune('A'+i%26)) + strings.Repeat("x", i)
	}
	if got := (AISettings{AlwaysConfirmCommands: many}).Normalized().AlwaysConfirmCommands; len(got) != aiStopListMaxPatterns {
		t.Errorf("list of %d kept %d entries, want capped at %d", len(many), len(got), aiStopListMaxPatterns)
	}
}

// The prompt cap is a cost cap (it rides every turn) and the clip must cut on runes: a byte cut
// would hand the provider a string with a broken character where the user's text ended.
func TestNormalizedClipsSystemPrompt(t *testing.T) {
	if got := (AISettings{SystemPrompt: "  terse answers  \n"}).Normalized().SystemPrompt; got != "terse answers" {
		t.Errorf("prompt = %q, want it trimmed", got)
	}
	long := strings.Repeat("é", AISystemPromptMaxRunes+100)
	got := (AISettings{SystemPrompt: long}).Normalized().SystemPrompt
	if n := utf8.RuneCountInString(got); n != AISystemPromptMaxRunes {
		t.Errorf("prompt kept %d runes, want clipped to %d", n, AISystemPromptMaxRunes)
	}
	if !utf8.ValidString(got) {
		t.Error("the clipped prompt is not valid UTF-8: the clip must count runes")
	}
}

// Any change to the guardrail set costs the re-authentication, in both directions and for
// reorders: checking only for shrinkage would let an attacker rewrite the list into harmless
// entries and call it an edit, and explaining one rule ("guardrail edits ask for the password")
// beats explaining which edits count.
func TestWeakensConfirmationCoversStopListEdits(t *testing.T) {
	stored := AISettings{ConfirmationMode: AIConfirmBypass}.Normalized()
	same := AISettings{ConfirmationMode: AIConfirmBypass, AlwaysConfirmCommands: DefaultAlwaysConfirmCommands()}.Normalized()
	if same.WeakensConfirmation(stored) {
		t.Error("restating the same guardrail asks for the password, want only real edits to")
	}
	trimmed := AISettings{ConfirmationMode: AIConfirmBypass, AlwaysConfirmCommands: []string{"rm -rf*"}}.Normalized()
	if !trimmed.WeakensConfirmation(stored) {
		t.Error("deleting guardrail entries does not ask for the password, want it to")
	}
	grown := AISettings{ConfirmationMode: AIConfirmBypass, AlwaysConfirmCommands: append(DefaultAlwaysConfirmCommands(), "halt*")}.Normalized()
	if !grown.WeakensConfirmation(stored) {
		t.Error("any guardrail edit must cost the password, want additions to as well")
	}
	reordered := AISettings{ConfirmationMode: AIConfirmBypass, AlwaysConfirmCommands: []string{"poweroff*", "format *", "parted*", "reboot*", "shutdown*", "dd *of=/dev/*", "mkfs*", "rm -fr*", "rm -rf*"}}.Normalized()
	if reordered.WeakensConfirmation(stored) {
		t.Error("a pure reorder asks for the password, want the comparison to be a set one: order never changes what matches")
	}
}
