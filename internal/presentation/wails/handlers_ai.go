package wails

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"xquakshell/internal/domain"
	"xquakshell/internal/usecase"
)

// --- AI chat, configuration and confirmations ---

// The sentences a caller of the AI API can be shown. Every domain or use-case error is mapped onto
// one of these rather than passed through: the provider's HTTP body, the vault's file layout and
// the broker's wiring state are all reachable through an AI call, and none of them is something a
// user can act on.
var (
	errAIUnavailable    = errors.New("AI operations unavailable")
	errAIVaultLocked    = errors.New("AI operations unavailable: unlock the vault first")
	errAINotConfigured  = errors.New("AI operations unavailable: enable AI in settings and set an API key")
	errAIChatBusyUI     = errors.New("this chat is still working on its previous message")
	errAIChatCancelled  = errors.New("the message was cancelled")
	errAIChatNeedsInput = errors.New("AI chat needs a chat id and a message")
	errAIChatNeedsID    = errors.New("AI chat needs a chat id")
	errAIConfirmGone    = errors.New("no AI confirmation is waiting for that request")
	errAIHistoryGone    = errors.New("that saved chat is no longer in the history")
	errAIReauth         = errors.New("re-enter the master password to loosen the AI confirmation policy")
	errAIOperation      = errors.New("the AI operation failed")
	// The turn cap is a stop the user can argue with. Mapping it onto the generic failure would
	// read as a broken application and invite a restart, which is the one action that cannot
	// finish the half-done job; naming it tells the user to send "continue" instead.
	errAITurnLimitUI = errors.New("the assistant used every step it gets for one message; send \"continue\" to let it finish")
)

// AISendMessage runs one user message through the agent loop for the chat door.
//
// localRoot is the directory the user's local file pane is standing on, and it is the frontend's
// to supply because the host has no idea which pane the user is looking at. It is not a privilege:
// it is the one local directory the tools of this chat may reach, and the broker refuses a local
// tool outright when it arrives empty.
//
// The call blocks for the whole turn and the steps arrive as events on the way, which is what lets
// the panel show progress without a second, polling read of the transcript.
//
// The recover is at this boundary on purpose. Wails catches panics inside bound calls, but its
// catch answers the frontend with an empty callback message that the webview runtime throws on
// before it ever completes the pending promise - so a panic anywhere below here would leave the
// panel awaiting a send that already died: busy forever, Stop unable to clear it, and no restart
// short of the whole application. Completing the call here settles the promise, and the error
// event closes the same turn on the stream side, which is the half the panel's transcript needs.
func (a *AppAPI) AISendMessage(chatID, sessionID, text, localRoot string) (err error) {
	// The pair of entry/failure lines is the answer to "did the panel's click reach Go at
	// all" - the one question that separates a dead bridge from a dead turn, and the panel
	// cannot tell them apart from its side of the callback.
	slog.Info("AI chat send requested", "chat", chatID, "session", sessionID)
	if a.aiChat == nil {
		slog.Warn("AI chat send refused: services never wired", "chat", chatID)
		return errAIUnavailable
	}
	if chatID == "" || strings.TrimSpace(text) == "" {
		return errAIChatNeedsInput
	}
	defer func() {
		if r := recover(); r != nil {
			slog.Error("AI chat send panicked", "chat", chatID, "panic", r)
			a.EmitAIChat(domain.AIEvent{ChatID: chatID, Kind: domain.AIEventError, Detail: errAIOperation.Error()})
			err = errAIOperation
		}
	}()
	err = a.aiChat.Send(a.reqCtx(), chatID, domain.AIOrigin{
		Door:      domain.AIDoorChat,
		SessionID: sessionID,
		LocalRoot: localRoot,
	}, text)
	if err == nil {
		return nil
	}
	slog.Warn("AI chat send failed", "chat", chatID, "err", err)
	return aiChatUserError(err)
}

// aiUserSentences pairs each failure a chat send can stop on with the sentence the user is shown.
// The same table answers both paths a failure travels - the error this RPC returns, and the detail
// of the error event the loop streams - so the line in the transcript and the message the panel
// raises about the same send cannot disagree about what went wrong.
//
// Everything the loop can fail with that is not listed here maps to the generic failure. That is
// deliberate: the unlisted set is exactly the failures whose text describes the machinery, such as
// a provider's response body or the reason the vault failed to open.
var aiUserSentences = []struct {
	sentinel error
	message  string
}{
	{domain.ErrAIVaultLocked, errAIVaultLocked.Error()},
	{domain.ErrAINotEnabled, errAINotConfigured.Error()},
	{usecase.ErrAIChatBusy, errAIChatBusyUI.Error()},
	{usecase.ErrAITurnLimit, errAITurnLimitUI.Error()},
}

// aiChatUserError keeps the failure modes the user can do something about apart from the ones they
// cannot. A cancelled send is not a failure at all - the user pressed stop - and a busy chat needs
// its own sentence, because "the AI operation failed" over a queue the user caused reads as a
// crash and sends them to restart the application.
func aiChatUserError(err error) error {
	if errors.Is(err, context.Canceled) {
		return errAIChatCancelled
	}
	for _, pair := range aiUserSentences {
		if errors.Is(err, pair.sentinel) {
			return errors.New(pair.message)
		}
	}
	slog.Warn("AI chat send failed", "err", err)
	return errAIOperation
}

// SaveAISettings writes the AI section of the settings.
//
// The master password travels here because loosening the confirmation policy is reachable by
// anyone sitting at an unlocked workstation, and that setting decides whether output injected by a
// remote machine gets executed without anybody being asked. Whether this particular write needs it
// is decided by the service, not by this handler, so a second caller cannot forget the check.
func (a *AppAPI) SaveAISettings(ai AISettingsDTO, masterPassword string) error {
	if a.settingsSvc == nil {
		return errAIUnavailable
	}
	settings := DTOToAISettings(ai)
	err := a.settingsSvc.SaveAISettings(a.reqCtx(), settings, masterPassword)
	// The row is written for the refused attempt as well as the applied one: a policy change that
	// stopped at re-authentication is the entry an investigation asks for.
	if a.aiAudit != nil {
		ctx, cancel := aiAuditContext()
		defer cancel()
		a.aiAudit.RecordSettingsSave(ctx, settings, err != nil)
	}
	if err != nil {
		return aiSettingsUserError(err)
	}
	// The listener follows the section that was just saved: the loopback port and the endpoint
	// file exist exactly while Enabled and MCPRootEnabled both hold. It runs after the audit row
	// because the row is about the setting, and a failure to bind a port does not undo the
	// setting the user made.
	a.SyncAIBridge()
	// The retention window took effect with this save, so the history file is pruned to it now
	// rather than at the next start: a user who shortens the window is asking for the old chats
	// to be gone. The failure is a warning, not a failed save - the setting is applied, and a
	// history file that will not open is not a reason to tell the user their save failed.
	if a.aiChat != nil {
		if removed, pruneErr := a.aiChat.PruneExpiredHistory(a.reqCtx()); pruneErr != nil {
			slog.Warn("prune AI chat history after settings save", "err", pruneErr)
		} else if removed > 0 {
			slog.Info("pruned expired AI chat history", "removed", removed)
		}
	}
	return nil
}

// SetAIKey writes the endpoint credential. It has no matching getter: the key is vault material
// and the settings dialog is told only that one is set and which tail distinguishes it.
//
// An empty key clears the stored one, which is what a save from a dialog with an empty field means.
func (a *AppAPI) SetAIKey(key string) error {
	if a.settingsSvc == nil {
		return errAIUnavailable
	}
	if err := a.settingsSvc.SetAIKey(a.reqCtx(), key); err != nil {
		return aiSettingsUserError(err)
	}
	// Recorded after the write, because a row claiming the credential changed when it did not
	// would mislead exactly the review that is looking for when it changed. What is recorded is
	// the direction of the change and never the bytes.
	if a.aiAudit != nil {
		ctx, cancel := aiAuditContext()
		defer cancel()
		a.aiAudit.RecordKeySet(ctx, key == "")
	}
	return nil
}

// aiAuditWriteTimeout bounds an audit write that records a configuration change the vault has
// already accepted. Long enough for a healthy log, short enough that a wedged one cannot hold the
// settings dialog open.
const aiAuditWriteTimeout = 5 * time.Second

// aiAuditContext is the context the AI configuration rows are written under.
//
// Presentation has no root to inherit - reqCtx is the app lifecycle, and it is exactly what must
// not reach this write. The change it records has already been applied, so a caller that cancels,
// or a window that closes on the way back from the vault, would delete the evidence of a change
// that stayed in place. The bound keeps that detachment from becoming an unbounded wait.
func aiAuditContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), aiAuditWriteTimeout)
}

func aiSettingsUserError(err error) error {
	switch {
	case errors.Is(err, domain.ErrAIReauthRequired):
		return errAIReauth
	case errors.Is(err, domain.ErrVaultLocked):
		return errAIVaultLocked
	default:
		slog.Warn("AI configuration write failed", "err", err)
		return errAIOperation
	}
}

// AICancelChat stops the send running for one chat. Cancelling a chat that is idle is not an
// error: the button cannot know whether a turn is still in flight.
func (a *AppAPI) AICancelChat(chatID string) error {
	if a.aiChat == nil {
		return errAIUnavailable
	}
	if chatID == "" {
		return errAIChatNeedsID
	}
	a.aiChat.Cancel(chatID)
	return nil
}

// AIChatHistory returns the transcript of the open chat, in memory. Saved conversations are a
// separate read (AIChatHistoryList); the durable evidence of what an agent did stays the audit row
// behind each tool call either way.
func (a *AppAPI) AIChatHistory(chatID string) []MessageDTO {
	if a.aiChat == nil {
		return nil
	}
	return aiMessagesToDTO(a.aiChat.History(chatID))
}

// AIResolveConfirm answers an open AI confirmation prompt.
//
// The answer names the session as well as the request, and the prompt belongs to one session: an
// answer arriving from a different window is refused with the same message as an id that was never
// open, so an open request id cannot be probed for which window is waiting on it.
func (a *AppAPI) AIResolveConfirm(sessionID, requestID string, allow bool) error {
	if a.aiConfirm == nil || sessionID == "" || requestID == "" {
		return errAIConfirmGone
	}
	if err := a.aiConfirm.Resolve(sessionID, requestID, allow); err != nil {
		if !errors.Is(err, domain.ErrNoAIPendingConfirm) {
			slog.Warn("AI confirmation resolve failed", "session", sessionID, "err", err)
		}
		return errAIConfirmGone
	}
	return nil
}

// EmitAIChat publishes one step of the agent loop. It is exported for the composition root, which
// hands it to the chat service as the sink the loop streams into - a handler is not allowed to
// reach the Wails emitter itself (see emit.go), and neither is the use case.
func (a *AppAPI) EmitAIChat(ev domain.AIEvent) {
	if ev.Kind == domain.AIEventError {
		ev.Detail = aiRelayableDetail(ev.Detail)
	}
	a.emit(EventAIChat, aiChatEventToDTO(ev))
}

// aiRelayableDetail turns the detail of an error event into the sentence the user is shown.
//
// The loop reports a failure twice: as the error this RPC returns, which aiChatUserError has
// already mapped, and as the detail of an error event, which carries the error text the loop was
// holding. The event path bypasses that mapping by construction, and what it can hold includes a
// provider's response body and the reason a vault failed to open. A detail is therefore only kept
// when it quotes a sentinel on the shared list; anything else becomes the generic failure, so an
// unmapped string cannot reach the panel at all.
func aiRelayableDetail(detail string) string {
	for _, pair := range aiUserSentences {
		// The loop wraps its causes for the log ("read AI credentials: %w"), so the sentence worth
		// showing is usually a part of the detail rather than all of it. These sentences are
		// strings this application writes, and an error quoting one is that failure, so a contained
		// match names the right case without letting a provider's own body through: it has nothing
		// to have learned them from.
		if strings.Contains(detail, pair.sentinel.Error()) {
			return pair.message
		}
	}
	// The real text belongs in the log, which is the one place it is useful.
	slog.Warn("AI chat error event carried an unmapped failure", "detail", detail)
	return errAIOperation.Error()
}

// AIGetPairing reports the local-harness pairing to the settings dialog. The settings read is not
// decorative: the pairing block must say whether pairing is switched on, and it reads the same
// setting the door enforces rather than a state the dialog kept from the last save.
func (a *AppAPI) AIGetPairing() (AIPairingDTO, error) {
	if a.aiBridge == nil || a.settingsSvc == nil {
		return AIPairingDTO{}, errAIUnavailable
	}
	st, err := a.settingsSvc.GetSettings()
	if err != nil {
		return AIPairingDTO{}, aiSettingsUserError(err)
	}
	info := a.aiBridge.Pairing()
	return AIPairingDTO{
		McpRootEnabled: st.AI.MCPRootEnabled,
		EndpointFile:   info.EndpointFile,
		Token:          info.Token,
		Snippet:        info.Snippet,
	}, nil
}

// AIRotatePairingToken replaces the local-harness pairing token. Every snippet already pasted
// into a harness stops working at that moment - that is the point of rotating - and the audit
// row records the rotation without ever carrying a token, old or new.
func (a *AppAPI) AIRotatePairingToken() error {
	if a.aiBridge == nil {
		return errAIUnavailable
	}
	if err := a.aiBridge.RotateToken(); err != nil {
		slog.Warn("AI pairing token rotation failed", "err", err)
		return errAIOperation
	}
	if a.aiAudit != nil {
		ctx, cancel := aiAuditContext()
		defer cancel()
		a.aiAudit.RecordPairingRotate(ctx)
	}
	return nil
}

// AIConfirmUI is the frontend half of the AI confirmation dialog, handed to the broker by the
// composition root. The prompts themselves stay in the use case: which call is waiting, and what
// happens when nobody answers, are not presentation decisions.
func (a *AppAPI) AIConfirmUI() usecase.AIConfirmUI {
	return aiConfirmEmitter{api: a}
}

type aiConfirmEmitter struct {
	api *AppAPI
}

func (e aiConfirmEmitter) ShowAIConfirm(requestID string, q usecase.AIConfirmQuestion) {
	e.api.emit(EventAIConfirmRequired, AIConfirmQuestionDTO{
		RequestID:   requestID,
		Door:        string(q.Origin),
		Tool:        q.Tool,
		ArgsText:    q.ArgsText,
		TargetLabel: q.TargetLabel,
		SessionID:   q.SessionID,
	})
}

// DismissAIConfirm follows every ShowAIConfirm exactly once, however the wait ended, because a
// dialog left on screen after its deadline can still be approved by whoever finds it.
func (e aiConfirmEmitter) DismissAIConfirm(requestID string) {
	e.api.emit(EventAIConfirmClosed, map[string]string{"requestId": requestID})
}
