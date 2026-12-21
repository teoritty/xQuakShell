package usecase

import (
	"context"
	"sync"
	"time"

	"xquakshell/internal/domain"
)

// aiConfirmTimeout is how long a write waits for the user before it is refused. It is long because an
// MCP tool call blocks on this dialog and the harness cannot be assumed to have anyone watching it:
// short enough that a turn does not die waiting, long enough that a user who walked away and came back
// can still answer the prompt in front of them.
const aiConfirmTimeout = 10 * time.Minute

// AIConfirmQuestion is one broker call put in front of the user. The dialog has to carry the argument
// text in full: a summarised prompt is a question the user cannot check, and the whole value of the
// strict mode is that the user is the one who decides. Origin names which door asked, because "an
// external harness wants to run this" and "the chat in this tab wants to run this" are different
// decisions about different amounts of trust.
type AIConfirmQuestion struct {
	Origin      domain.AIDoor
	Tool        string
	ArgsText    string
	TargetLabel string
	SessionID   string
}

// AIConfirmUI shows and withdraws confirmation dialogs. DismissAIConfirm is called exactly once for
// every prompt shown, however the wait ended - a dialog that outlives its own deadline can be
// approved by whoever finds it, which is the outcome the timeout exists to prevent.
type AIConfirmUI interface {
	ShowAIConfirm(id string, q AIConfirmQuestion)
	DismissAIConfirm(id string)
}

// pendingAIConfirm binds an open prompt to the session that was asked. The session id is not a label
// on the row: it is what proves the answer came from the window that saw the question, the same rule
// that stops one tab from answering another tab's passphrase or agent-signature prompt.
type pendingAIConfirm struct {
	sessionID string
	answer    chan<- bool
}

// AIConfirmPrompts holds the open AI confirmation prompts and routes the user's answer back to the
// broker call that is blocked on it. The three prompt types in this package (passphrase, forwarded
// agent, AI action) share this shape on purpose: a request id generated here, a pending map guarded
// by a mutex, and a deadline that denies rather than waits.
type AIConfirmPrompts struct {
	Timeout time.Duration

	mu      sync.Mutex
	pending map[string]pendingAIConfirm
}

// timeout falls back to the shipped default so a broker built without an explicit deadline still has
// one. A confirmation with no deadline is a goroutine parked until the app closes.
func (p *AIConfirmPrompts) timeout() time.Duration {
	if p.Timeout > 0 {
		return p.Timeout
	}
	return aiConfirmTimeout
}

// Ask shows the question and waits for the answer.
//
// A timeout is a denial with its own error, not a silent false: the model relays a different reason
// for "the user declined" than for "nobody was there", and the audit log has to keep them apart too.
// A cancelled context reports that cancellation rather than a denial, because the turn that asked has
// gone away and there is nothing left to refuse.
//
// The answer channel is buffered so Resolve never blocks while holding the lock, including when the
// caller of Ask has already given up and is on its way out through a defer.
func (p *AIConfirmPrompts) Ask(ctx context.Context, q AIConfirmQuestion, ui AIConfirmUI) (bool, error) {
	requestID, answer := p.register(q)
	defer p.forget(requestID)
	defer ui.DismissAIConfirm(requestID)

	ui.ShowAIConfirm(requestID, q)

	timer := time.NewTimer(p.timeout())
	defer timer.Stop()
	select {
	case allow := <-answer:
		return allow, nil
	case <-timer.C:
		return false, domain.ErrAIConfirmTimeout
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

// Resolve delivers the user's answer for one open prompt. An id that is not open answers nothing, and
// so does an id that is open but named by a different session: both get the same error, which is what
// keeps an open request id from being probed for which sessions have prompts outstanding.
func (p *AIConfirmPrompts) Resolve(sessionID, requestID string, allow bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	pending, ok := p.pending[requestID]
	if !ok || pending.sessionID != sessionID {
		return domain.ErrNoAIPendingConfirm
	}
	// Deleting before the send is what makes one prompt answer exactly once: a second Resolve finds
	// nothing, so a double-clicked button cannot deliver two verdicts to one blocked call.
	delete(p.pending, requestID)
	pending.answer <- allow
	return nil
}

func (p *AIConfirmPrompts) register(q AIConfirmQuestion) (string, <-chan bool) {
	requestID := "ai-" + newRandomID()
	answer := make(chan bool, 1)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pending == nil {
		p.pending = make(map[string]pendingAIConfirm)
	}
	p.pending[requestID] = pendingAIConfirm{sessionID: q.SessionID, answer: answer}
	return requestID, answer
}

// forget drops the pending entry when the wait ends on its own. The channel is never closed, so a
// Resolve that races this path writes into a buffer nobody reads and is refused by the missing entry
// rather than panicking.
func (p *AIConfirmPrompts) forget(requestID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.pending, requestID)
}
