package usecase

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"xquakshell/internal/domain"
	"xquakshell/internal/pkg/safego"
)

// aiSpyConfirmUI records every prompt it is shown and the dismissal that must follow it. When answer
// is set it delivers the user's reply from inside ShowAIConfirm: the request is registered before the
// dialog is shown, so the answer is already in the pending map when Ask starts to wait and no test
// has to race a goroutine against a sleep.
type aiSpyConfirmUI struct {
	mu        sync.Mutex
	shown     []string
	dismissed []string
	question  AIConfirmQuestion
	answer    func(id string, q AIConfirmQuestion)
}

func (u *aiSpyConfirmUI) ShowAIConfirm(id string, q AIConfirmQuestion) {
	u.mu.Lock()
	u.shown = append(u.shown, id)
	u.question = q
	fn := u.answer
	u.mu.Unlock()
	if fn != nil {
		fn(id, q)
	}
}

func (u *aiSpyConfirmUI) DismissAIConfirm(id string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.dismissed = append(u.dismissed, id)
}

func (u *aiSpyConfirmUI) counts() (shown, dismissed int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.shown), len(u.dismissed)
}

// lastQuestion returns what the dialog was handed, for the assertion that the user is shown the
// arguments in full rather than a summary of them.
func (u *aiSpyConfirmUI) lastQuestion() AIConfirmQuestion {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.question
}

func (u *aiSpyConfirmUI) answerID() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.shown) == 0 {
		return ""
	}
	return u.shown[len(u.shown)-1]
}

// aiSpyPrompts hands the request id of the first prompt to the test, so a test can answer from the
// outside - which is the only way a wrong session id or a late answer can be produced at all.
func aiHandoverUI(ids chan<- string) *aiSpyConfirmUI {
	return &aiSpyConfirmUI{answer: func(id string, _ AIConfirmQuestion) { ids <- id }}
}

type aiAskResult struct {
	allow bool
	err   error
}

// aiAskAsync starts a wait on its own goroutine so the caller can answer it from the test goroutine.
func aiAskAsync(p *AIConfirmPrompts, ctx context.Context, q AIConfirmQuestion, ui AIConfirmUI) <-chan aiAskResult {
	ch := make(chan aiAskResult, 1)
	safego.GoNamed("ai.confirm.ask", func() {
		allow, err := p.Ask(ctx, q, ui)
		ch <- aiAskResult{allow: allow, err: err}
	})
	return ch
}

// aiAwaitAsk fails the test when the wait has not answered within limit. Without this bound a lost
// timeout arm does not fail fast: it sits until the package test deadline, which reads as a slow run
// rather than as a confirmation that can never be refused.
func aiAwaitAsk(t *testing.T, ch <-chan aiAskResult, limit time.Duration) aiAskResult {
	t.Helper()
	select {
	case got := <-ch:
		return got
	case <-time.After(limit):
		t.Fatalf("AI confirmation never answered within %s: the wait has no working deadline", limit)
		return aiAskResult{}
	}
}

func aiConfirmQuestion() AIConfirmQuestion {
	return AIConfirmQuestion{
		Origin:      domain.AIDoorMCP,
		Tool:        "exec",
		ArgsText:    "rm -rf /var/log/app.log",
		TargetLabel: "web-01",
		SessionID:   "s-1",
	}
}

// A prompt the user approves has to reach the blocked call as an allow - and the dialog has to be
// withdrawn once, however the wait ended, or the user is left looking at a question whose answer no
// longer means anything.
func TestAIConfirmAllowTravelsToTheWaitingCall(t *testing.T) {
	p := &AIConfirmPrompts{Timeout: 5 * time.Second}
	ui := &aiSpyConfirmUI{}
	ui.answer = func(id string, q AIConfirmQuestion) {
		if err := p.Resolve(q.SessionID, id, true); err != nil {
			t.Errorf("resolve the user's allow: %v", err)
		}
	}

	got, err := p.Ask(context.Background(), aiConfirmQuestion(), ui)
	if err != nil {
		t.Fatalf("ask returned %v, want the allow delivered by the dialog", err)
	}
	if !got {
		t.Error("allow = false, want true: the user said yes and the write was refused anyway")
	}
	shown, dismissed := ui.counts()
	if shown != 1 || dismissed != 1 {
		t.Errorf("dialog calls = %d shown / %d dismissed, want 1 and 1 - every prompt shown must be withdrawn exactly once", shown, dismissed)
	}
	if ui.answerID() == "" {
		t.Fatal("the dialog was never given a request id to answer")
	}

	if err := p.Resolve("s-1", ui.answerID(), true); !errors.Is(err, domain.ErrNoAIPendingConfirm) {
		t.Errorf("second resolve for the same request = %v, want ErrNoAIPendingConfirm: one answer per prompt", err)
	}
}

// A refusal is an ordinary answer, not a fault: the call ends with a denial and no error, because the
// model has to be able to tell the user that they said no.
func TestAIConfirmDenyTravelsToTheWaitingCall(t *testing.T) {
	p := &AIConfirmPrompts{Timeout: 5 * time.Second}
	ui := &aiSpyConfirmUI{}
	ui.answer = func(id string, q AIConfirmQuestion) {
		if err := p.Resolve(q.SessionID, id, false); err != nil {
			t.Errorf("resolve the user's deny: %v", err)
		}
	}

	got, err := p.Ask(context.Background(), aiConfirmQuestion(), ui)
	if err != nil {
		t.Fatalf("ask returned %v, want a denial that is not an error", err)
	}
	if got {
		t.Error("allow = true, want false: a refusal reached the broker as consent")
	}
	if shown, dismissed := ui.counts(); shown != 1 || dismissed != 1 {
		t.Errorf("dialog calls = %d shown / %d dismissed, want 1 and 1", shown, dismissed)
	}
}

// Nobody at a keyboard is not consent. The wait has to end on its own, with a timeout the broker can
// tell apart from a refusal, and the abandoned dialog has to disappear.
func TestAIConfirmWithoutAnAnswerTimesOutAndClosesTheDialog(t *testing.T) {
	p := &AIConfirmPrompts{Timeout: 10 * time.Millisecond}
	ui := &aiSpyConfirmUI{}

	start := time.Now()
	got, err := p.Ask(context.Background(), aiConfirmQuestion(), ui)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("ask took %s to deny an unanswered prompt, want the configured 10ms deadline to fire", elapsed)
	}
	if got {
		t.Error("allow = true after a timeout, want false: an unanswered prompt became consent")
	}
	if !errors.Is(err, domain.ErrAIConfirmTimeout) {
		t.Errorf("timeout error = %v, want ErrAIConfirmTimeout so a refusal and an absence read differently", err)
	}
	if shown, dismissed := ui.counts(); shown != 1 || dismissed != 1 {
		t.Errorf("dialog calls = %d shown / %d dismissed, want 1 and 1: a dialog outliving its deadline can be approved by whoever finds it", shown, dismissed)
	}

	if err := p.Resolve("s-1", ui.answerID(), true); !errors.Is(err, domain.ErrNoAIPendingConfirm) {
		t.Errorf("resolve after the timeout = %v, want ErrNoAIPendingConfirm: an expired prompt must not be approvable later", err)
	}
}

// The turn that asked can be cancelled while its prompt is open. The answer belongs to a request that
// no longer exists, so the cancellation travels back as itself.
func TestAIConfirmCancelledRequestReportsTheCancellation(t *testing.T) {
	p := &AIConfirmPrompts{Timeout: 30 * time.Second}
	ui := &aiSpyConfirmUI{}
	ctx, cancel := context.WithCancel(context.Background())
	ui.answer = func(string, AIConfirmQuestion) { cancel() }

	got, err := p.Ask(ctx, aiConfirmQuestion(), ui)
	if got {
		t.Error("allow = true for a cancelled request, want false")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("cancel error = %v, want context.Canceled, not a timeout or a denial", err)
	}
	if _, dismissed := ui.counts(); dismissed != 1 {
		t.Errorf("dismissals = %d, want 1: the dialog outlived the turn that asked for it", dismissed)
	}
}

// The pending map is keyed by request id, and the session id is what proves the answer came from the
// window that was asked. An answer naming another session must be refused outright and must not
// consume the real prompt: the refusal has to leave the pending request intact so the window that was
// actually asked can still answer it.
func TestAIConfirmRejectsAnAnswerForAnotherSession(t *testing.T) {
	p := &AIConfirmPrompts{Timeout: 5 * time.Second}
	ids := make(chan string, 1)
	ui := aiHandoverUI(ids)
	waiting := aiAskAsync(p, context.Background(), aiConfirmQuestion(), ui)

	id := <-ids
	if err := p.Resolve("someone-elses-session", id, true); !errors.Is(err, domain.ErrNoAIPendingConfirm) {
		t.Errorf("resolve from a foreign session = %v, want ErrNoAIPendingConfirm: another window cannot answer this prompt", err)
	}

	if err := p.Resolve("s-1", id, true); err != nil {
		t.Fatalf("resolve from the asked session: %v", err)
	}
	got := aiAwaitAsk(t, waiting, 2*time.Second)
	if !got.allow || got.err != nil {
		t.Errorf("ask = allow %v err %v, want the real answer to reach the call after the foreign one was refused", got.allow, got.err)
	}
}

// An id nobody is waiting on is a stale dialog, a double click, or a guess. All three answer nothing,
// and the answer must not be reported as if it had landed.
func TestAIConfirmRejectsAnAnswerForAnUnknownRequest(t *testing.T) {
	p := &AIConfirmPrompts{Timeout: 5 * time.Second}

	if err := p.Resolve("s-1", "ag-nope", true); !errors.Is(err, domain.ErrNoAIPendingConfirm) {
		t.Errorf("resolve an unknown request = %v, want ErrNoAIPendingConfirm", err)
	}
	if err := p.Resolve("", "", true); !errors.Is(err, domain.ErrNoAIPendingConfirm) {
		t.Errorf("resolve an empty request = %v, want ErrNoAIPendingConfirm", err)
	}
}

// The dialog is where the user decides, so it has to carry everything the decision needs: which door
// asked, the tool, the full argument text, and which target. A question that arrives summarised is a
// question the user cannot check.
func TestAIConfirmQuestionReachesTheDialogIntact(t *testing.T) {
	p := &AIConfirmPrompts{Timeout: 5 * time.Second}
	ui := &aiSpyConfirmUI{}
	ui.answer = func(id string, q AIConfirmQuestion) {
		if err := p.Resolve(q.SessionID, id, true); err != nil {
			t.Errorf("resolve: %v", err)
		}
	}
	want := aiConfirmQuestion()

	if _, err := p.Ask(context.Background(), want, ui); err != nil {
		t.Fatalf("ask: %v", err)
	}
	if got := ui.lastQuestion(); !reflect.DeepEqual(got, want) {
		t.Errorf("dialog question = %+v, want the caller's question %+v unchanged", got, want)
	}
}

// Concurrent waits are the normal shape: an MCP harness and a chat panel can ask at the same time,
// and answering one must not answer, block or corrupt the other.
func TestAIConfirmKeepsSimultaneousPromptsApart(t *testing.T) {
	p := &AIConfirmPrompts{Timeout: 5 * time.Second}
	first := make(chan string, 1)
	second := make(chan string, 1)
	waiting := aiAskAsync(p, context.Background(), aiConfirmQuestion(), aiHandoverUI(first))
	other := aiConfirmQuestion()
	other.SessionID = "s-2"
	other.Tool = "upload"
	otherWaiting := aiAskAsync(p, context.Background(), other, aiHandoverUI(second))

	firstID, secondID := <-first, <-second
	if firstID == secondID {
		t.Fatalf("both prompts were handed the same request id %q: two open dialogs cannot be answered separately", firstID)
	}
	if err := p.Resolve("s-2", secondID, false); err != nil {
		t.Fatalf("resolve the second prompt: %v", err)
	}

	otherGot := aiAwaitAsk(t, otherWaiting, 2*time.Second)
	if otherGot.allow || otherGot.err != nil {
		t.Errorf("second ask = allow %v err %v, want the denial delivered to the prompt it belongs to", otherGot.allow, otherGot.err)
	}

	select {
	case got := <-waiting:
		t.Fatalf("the first prompt answered early with allow=%v err=%v, want it still open", got.allow, got.err)
	default:
	}
	if err := p.Resolve("s-1", firstID, true); err != nil {
		t.Fatalf("resolve the first prompt: %v", err)
	}
	if got := aiAwaitAsk(t, waiting, 2*time.Second); !got.allow || got.err != nil {
		t.Errorf("first ask = allow %v err %v, want the allow it was given", got.allow, got.err)
	}
}
