package usecase

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"xquakshell/internal/domain"
)

// The stop-list outranks bypass: the master password buys "routine writes run without asking",
// not "the worst command runs without asking". Refusal is the assertion that carries weight, so
// the test checks the session was never touched and the audit row names the pattern that fired.
func TestBypassStillAsksForAStopListedCommandAndTheAnswerControlsIt(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	h.vault.data.Settings.AI.AlwaysConfirmCommands = []string{"rm -rf*"}
	h.answerWith(t, false)
	h.sessions.execRes = domain.AIExecResult{Output: "gone"}

	_, err := h.broker.Exec(context.Background(), h.origin(domain.AIDoorMCP, "s-1"), "s-1", "sudo rm -rf /srv/app")
	if !errors.Is(err, domain.ErrAIConfirmDenied) {
		t.Fatalf("exec of a pinned command in bypass mode: err = %v, want ErrAIConfirmDenied", err)
	}
	if h.sessions.execCalls != 0 {
		t.Error("the session was reached despite the declined dialog")
	}
	row := h.onlyRow(t)
	if row.Verdict != domain.AIVerdictManual {
		t.Errorf("audit verdict = %q, want manual: the row must record that a human was asked", row.Verdict)
	}

	// Allowed is allowed: the dialog is the gate, not a blocklist with veto. The allowed row is
	// the one that keeps the pin in its detail - a refusal's detail is the reason of the refusal.
	h.answerWith(t, true)
	if _, err := h.broker.Exec(context.Background(), h.origin(domain.AIDoorChat, "s-1"), "s-1", "rm -rf /tmp/build"); err != nil {
		t.Fatalf("exec after the user allowed it: %v", err)
	}
	if shown, _ := h.ui.counts(); shown != 2 {
		t.Errorf("dialogs shown = %d, want one per pinned exec", shown)
	}
	if h.sessions.execCalls != 1 {
		t.Errorf("exec ran %d times after an allow, want once", h.sessions.execCalls)
	}
	rows := h.rows()
	if len(rows) != 2 {
		t.Fatalf("audit rows = %d, want two", len(rows))
	}
	if !strings.Contains(rows[1].Detail, "rm -rf*") {
		t.Errorf("allowed pinned exec detail = %q, want it to name the pattern that pinned the command", rows[1].Detail)
	}
}

// The pin is on the executed command, not on the words: file writes and transfers keep the plain
// mode policy even when the stop-list would match their arguments, and the match never looks at
// chat text at all - the model may explain rm -rf in its answer, only the act is gated.
func TestStopListPinsExecAndNotTheOtherWriteTools(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmBypass)
	h.vault.data.Settings.AI.AlwaysConfirmCommands = []string{"*"}

	if err := h.broker.Upload(context.Background(), h.origin(domain.AIDoorChat, "s-1"), "s-1", filepath.Join(h.root, "a.txt"), "/srv/a.txt"); err != nil {
		t.Fatalf("upload in bypass mode with an everything-matching stop-list: %v", err)
	}
	if shown, _ := h.ui.counts(); shown != 0 {
		t.Errorf("dialogs shown = %d, want the stop-list confined to exec", shown)
	}
	if h.transfers.uploadCalls != 1 {
		t.Errorf("upload ran %d times, want once unasked", h.transfers.uploadCalls)
	}
}

// systemPromptWith is additive by design: the built-in carries the invariant the gates count on
// (a refusal is relayed, not retried behind the user's back), and no settings field may delete it.
func TestSystemPromptWithAppendsAndNeverReplaces(t *testing.T) {
	if got := systemPromptWith(""); got != aiSystemPrompt {
		t.Error("an empty addition changed the built-in prompt")
	}
	got := systemPromptWith("answer in Russian")
	if !strings.HasPrefix(got, aiSystemPrompt) {
		t.Error("the addition replaced or preceded the built-in prompt, want it appended below")
	}
	if !strings.Contains(got, "answer in Russian") {
		t.Error("the user's addition is not in the prompt the model will see")
	}
	if !strings.Contains(got, "never retry it behind the user's back") {
		t.Error("the refusal invariant is no longer in the prompt: a user text box must not be able to drop it")
	}
}

// The addition is read per model call, so saving it in the dialog changes the next turn without
// a restart - and an unavailable settings read degrades to the built-in rather than failing the
// chat.
func TestExtraSystemPromptTracksTheSavedSettings(t *testing.T) {
	h := newAIWriteHarness(t, domain.AIConfirmStrict)
	chat := &AIChatService{broker: h.broker}
	if got := chat.extraSystemPrompt(); got != "" {
		t.Errorf("unset addition = %q, want empty", got)
	}
	if err := h.settings.SaveAISettings(context.Background(), domain.AISettings{
		Enabled: true, ConfirmationMode: domain.AIConfirmStrict, ChatScope: domain.AIChatScopeAll,
		SystemPrompt: "prefer terse answers",
	}, ""); err != nil {
		t.Fatalf("save: %v", err)
	}
	if got := chat.extraSystemPrompt(); got != "prefer terse answers" {
		t.Errorf("addition after save = %q, want the value the dialog wrote to reach the next turn", got)
	}
	if err := h.settings.SaveAISettings(context.Background(), domain.AISettings{
		Enabled: false, ConfirmationMode: domain.AIConfirmStrict, ChatScope: domain.AIChatScopeAll,
	}, ""); err != nil {
		t.Fatalf("disabling AI: %v", err)
	}
	if got := chat.extraSystemPrompt(); got != "" {
		t.Errorf("addition while AI is off = %q, want the empty built-in fallback", got)
	}
}
