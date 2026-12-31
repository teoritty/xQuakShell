package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"xquakshell/internal/domain"
)

// aiMaxTurns bounds the model round-trips one user message may spend. A model stuck on a tool
// that keeps failing loops forever, and every lap is a billed provider call and a growing
// transcript, so the cap has to end the send rather than merely describe the loop. It sits at
// 24 rather than lower because a real investigation - list, open, probe, read, cross-check -
// legitimately walks twenty batches before it answers, and an early cap stopped finished work
// mid-task more often than it stopped a runaway loop.
const aiMaxTurns = 24

// aiTurnTimeout bounds one provider call. The HTTP transport deliberately times only connection
// setup - a streamed answer must be allowed to run longer than a handshake - so without a deadline
// here a stream that trickles bytes forever would keep a chat tab waiting forever.
const aiTurnTimeout = 2 * time.Minute

// ErrAITurnLimit ends a Send whose model never stopped asking for tools. The presentation layer
// maps it, and the error event carries its text so the transcript line and the RPC failure name
// the same stop; the sentinel is exported for exactly that mapping table.
var ErrAITurnLimit = errors.New("AI chat reached its per-message turn limit")

// ErrAIChatBusy refuses a second Send on a chat that already has one running. Two sends on one
// chat would interleave appends to the same history and orphan the first send's cancel slot, so
// the second caller is refused outright rather than quietly corrupting the first.
//
// It is exported because the chat door has to answer this case with its own sentence - "the
// previous message is still running" - rather than the generic failure it would otherwise fall
// through to, and matching on the error text is not a contract anything keeps.
var ErrAIChatBusy = errors.New("another AI chat message is already in flight")

// AIChatServiceConfig wires the agent loop to the one place AI operations are decided (the
// broker), to the vault-backed credential assembly, to the provider factory, and to the sink the
// chat door renders from.
type AIChatServiceConfig struct {
	Broker    *AIBroker
	Settings  *SettingsService
	NewClient func(dialect string) (domain.AIClient, error)
	Emit      func(domain.AIEvent)
	// History is optional: a chat without a store works fully, it just cannot be picked up
	// after the panel closes. The composition root passes nil (with a logged reason) when the
	// data directory itself could not be opened.
	History domain.AIChatHistoryStore
}

// AIChatService runs the agent loop for the in-app chat door: user text in, broker-routed tool
// calls out, domain.AIEvent steps streamed back as they happen. Transcripts live in memory per
// chat id and are never written to the vault - a record of everything a model said is not
// connection material. Finished conversations do go to a plain file in the data directory, which
// is the product owner's stated compromise over the vault (see domain.AIChatRecord), and the durable
// evidence of what actually happened stays the audit row behind each tool call either way.
type AIChatService struct {
	broker    *AIBroker
	settings  *SettingsService
	newClient func(dialect string) (domain.AIClient, error)
	emit      func(domain.AIEvent)
	history   domain.AIChatHistoryStore

	mu        sync.Mutex
	histories map[string][]domain.AIMessage
	cancels   map[string]context.CancelFunc
	// degraded remembers endpoints whose request knobs were refused, keyed by
	// dialect|baseURL|model: all three decide whether a knob fits, so the same gateway under
	// another model gets the full request again. Only "thinking" changes the next request
	// (domain.AITurnRequest.DisableThinking); a max_tokens refusal is retried inside one Turn
	// by the adapter and costs at most one round-trip per send thereafter.
	degraded map[string]string
}

func NewAIChatService(cfg AIChatServiceConfig) *AIChatService {
	emit := cfg.Emit
	if emit == nil {
		emit = func(domain.AIEvent) {}
	}
	return &AIChatService{
		broker:    cfg.Broker,
		settings:  cfg.Settings,
		newClient: cfg.NewClient,
		emit:      emit,
		histories: make(map[string][]domain.AIMessage),
		cancels:   make(map[string]context.CancelFunc),
		degraded:  make(map[string]string),
		history:   cfg.History,
	}
}

// Send runs one user message through the loop: the gate first, then a model call, then every tool
// the model asked for through the broker, until the model answers in prose, the turn cap fires, or
// the chat is cancelled. Events stream as each step happens; the returned error is the failure's
// own sentinel, not a restatement of an event.
func (s *AIChatService) Send(ctx context.Context, chatID string, o domain.AIOrigin, userText string) error {
	if chatID == "" {
		return errors.New("AI chat: a send needs a chat id")
	}
	// The master switch is asked of the broker before anything reaches the provider: a disabled
	// AI must not spend an API call or put the user's text in front of an endpoint its owner
	// turned off, and the answer must come from the same gate the tools use so no door gets to
	// define "enabled" on its own.
	if _, err := s.broker.enabledSettings(); err != nil {
		s.emitEvent(chatID, domain.AIEventError, "", err.Error(), nil)
		return err
	}
	creds, err := s.settings.AICreds()
	if err != nil {
		s.emitEvent(chatID, domain.AIEventError, "", err.Error(), nil)
		return fmt.Errorf("read AI credentials: %w", err)
	}
	client, err := s.newClient(creds.Dialect)
	if err != nil {
		s.emitEvent(chatID, domain.AIEventError, "", err.Error(), nil)
		return fmt.Errorf("build AI client: %w", err)
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if !s.beginChat(chatID, cancel) {
		s.emitEvent(chatID, domain.AIEventError, "", ErrAIChatBusy.Error(), nil)
		return ErrAIChatBusy
	}
	defer s.endChat(chatID)

	s.appendHistory(chatID, domain.AIMessage{Role: "user", Content: userText})
	s.emitEvent(chatID, domain.AIEventStart, "", userText, nil)
	err = s.runLoop(runCtx, chatID, o, creds, client)
	if errors.Is(err, context.Canceled) {
		// The panel clears its busy flag only on a done or error event, and the loop's cancelled
		// paths deliberately emit neither - so without a terminal event here every window showing
		// this chat stays shut to the next message after a Stop press until the app restarts.
		// done adds nothing to the transcript and is a no-op for a panel that never saw the turn.
		s.emitEvent(chatID, domain.AIEventDone, "", "", nil)
	}
	s.persistChat(chatID, o)
	return err
}

// History returns the transcript of one chat. The copy is not hygiene for its own sake: whatever
// renders a transcript will sort, trim or append to what it is given, and none of that may reach
// back into the slice the loop is still appending turns to.
func (s *AIChatService) History(chatID string) []domain.AIMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]domain.AIMessage(nil), s.histories[chatID]...)
}

// Cancel stops the Send running for one chat, reaching the in-flight provider call through its
// context. Cancelling an idle chat says nothing and is not an error: the button wired to this
// cannot know whether a turn is still in flight.
func (s *AIChatService) Cancel(chatID string) {
	s.mu.Lock()
	cancel := s.cancels[chatID]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *AIChatService) runLoop(ctx context.Context, chatID string, o domain.AIOrigin, creds domain.AICreds, client domain.AIClient) error {
	nudges := 0
	var lastFailures []string
	for turn := 0; turn < aiMaxTurns; turn++ {
		// A failing batch rides into the next request as an explicit instruction (see
		// ai_chat_recovery.go): the transcript already carries the failure, but only the model
		// decides whether it recovers, and in practice it often answered one exit code 1 with a
		// resignation. The nudge asks the question the model would otherwise skip.
		nudge := ""
		if lastFailures != nil && nudges < aiMaxRecoveryNudges {
			nudge = aiRecoveryNudge(lastFailures)
			nudges++
		}
		res, err := s.askModelWithRetry(ctx, creds, client, chatID, nudge)
		if err != nil {
			if ctx.Err() != nil {
				// The user pressed stop: the door that called Cancel already knows, and an
				// error event would only restate the button press as a failure.
				return ctx.Err()
			}
			s.emitEvent(chatID, domain.AIEventError, "", err.Error(), nil)
			return fmt.Errorf("AI turn: %w", err)
		}
		if len(res.Calls) == 0 {
			return s.finishAnswer(chatID, res.Text, res.Truncated)
		}
		// The prose beside a tool call is the agent's running commentary - what it is about to
		// check, and after a failure what went wrong and what it will try instead. The asking
		// turn stores it either way; without this event the panel shows bare tool rows and the
		// user cannot tell which step the run is on.
		if res.Text != "" {
			s.emitEvent(chatID, domain.AIEventAnswer, "", res.Text, nil)
		}
		// The asking turn is stored with its calls, not flattened to its prose: the next request
		// replays this history, and a tool result whose asking turn is missing is an orphan the
		// provider rejects - which would kill the chat on its second step. Its thinking blocks
		// ride along in memory only: the replay has to send a signed block back byte-identical,
		// and messagesToHistory drops them, so nothing of the reasoning reaches the history file.
		s.appendHistory(chatID, domain.AIMessage{Role: "assistant", Content: res.Text, ToolCalls: res.Calls, ThinkingBlocks: res.Thinking})
		failures, err := s.runCalls(ctx, chatID, o, res.Calls)
		if err != nil {
			return err
		}
		lastFailures = failures
	}
	// The detail carries the sentinel text because the presentation mapping matches on it, and
	// the step count because "it stopped" is only actionable once the user knows it stopped on
	// its budget rather than on an error.
	s.emitEvent(chatID, domain.AIEventError, "", fmt.Sprintf("%s: turn limit reached at %d steps", ErrAITurnLimit.Error(), aiMaxTurns), nil)
	return fmt.Errorf("%w (%d turns): refusing to keep looping for one message", ErrAITurnLimit, aiMaxTurns)
}

// askModel sends one turn. The nudge, when non-empty, is appended to this request only and never
// to the transcript - a recovery instruction is plumbing, not conversation - so a provider replay
// of the chat on the next turn does not accumulate instructions the model already answered.
func (s *AIChatService) askModel(ctx context.Context, creds domain.AICreds, client domain.AIClient, chatID string, nudge string) (domain.AITurnResult, error) {
	turnCtx, cancel := context.WithTimeout(ctx, aiTurnTimeout)
	defer cancel()
	messages := s.promptFor(chatID)
	if nudge != "" {
		messages = append(messages, domain.AIMessage{Role: "user", Content: nudge})
	}
	key := degradationKey(creds)
	s.mu.Lock()
	wasDegraded := s.degraded[key]
	s.mu.Unlock()
	req := domain.AITurnRequest{
		Creds:            creds,
		Messages:         messages,
		Tools:            AIToolDefs(),
		DisableThinking:  wasDegraded == "thinking",
		DisableRaisedCap: wasDegraded == "max_tokens",
	}
	// A sink per model call: the live thinking and draft rows describe this call, and carry the
	// text accumulated so far rather than fragments (streamSink). flush runs on the error path
	// too, so reasoning that streamed out before a failure or a stop still reaches the panel.
	sink := newStreamSink(chatID, s.emit, time.Now)
	req.OnDelta = sink.delta
	req.OnThinking = sink.thinking
	res, err := client.Turn(turnCtx, req)
	sink.flush()
	if err != nil {
		return res, err
	}
	if res.Degraded != "" {
		s.mu.Lock()
		s.degraded[key] = res.Degraded
		s.mu.Unlock()
	}
	return res, nil
}

// degradationKey identifies an endpoint by everything that decides whether a request knob fits:
// dialect (the request shape itself), base URL (whose gateway answers), and model (which one the
// gateway routes to).
func degradationKey(creds domain.AICreds) string {
	return creds.Dialect + "|" + creds.BaseURL + "|" + creds.Model
}

// aiTurnRetryDelays bounds how often, and after which waits, the loop re-asks one provider call
// that failed outright - a dial failure, a 429, a stream reset mid-answer. Real tasks chain many
// calls, and a single blip used to end the whole send: the transport does not retry by design and
// the loop did not either, so the user re-prompted and paid for the whole transcript again. The
// table is short because every attempt is a billed round-trip, and test code shortens the waits
// because sitting out the real ones would only be testing the clock.
var aiTurnRetryDelays = []time.Duration{time.Second, 3 * time.Second}

// askModelWithRetry keeps a send alive across a transient provider failure. Re-asking is safe at
// this point in the loop: nothing has been appended to the history before the call returns, so the
// retry replays the identical request - no orphan asking turn, no tool run repeated.
func (s *AIChatService) askModelWithRetry(ctx context.Context, creds domain.AICreds, client domain.AIClient, chatID string, nudge string) (domain.AITurnResult, error) {
	for attempt := 0; ; attempt++ {
		res, err := s.askModel(ctx, creds, client, chatID, nudge)
		if err == nil {
			return res, nil
		}
		// A cancelled send is not a failure to recover from: the user pressed stop, and re-asking
		// the provider afterwards is a billed request against a send already abandoned.
		if ctx.Err() != nil || attempt >= len(aiTurnRetryDelays) {
			return domain.AITurnResult{}, err
		}
		slog.Warn("AI provider turn failed; retrying", "chatId", chatID, "attempt", attempt+1, "err", err)
		if waitErr := waitOrCancel(ctx, aiTurnRetryDelays[attempt]); waitErr != nil {
			return domain.AITurnResult{}, waitErr
		}
	}
}

// waitOrCancel sleeps between provider retries without ignoring cancellation: the stop button has
// to reach the backoff itself, not only the call that follows it.
func waitOrCancel(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// runCalls runs one batch in the order the model asked for and returns the failures it produced
// ("" summaries excluded) so the loop can decide whether the next request needs the recovery
// nudge. A refusal is not a failure: aiToolFailure excludes the user's refusals, and the batch
// result is for the nudge decision only - the tool results themselves go to the history either way.
func (s *AIChatService) runCalls(ctx context.Context, chatID string, o domain.AIOrigin, calls []domain.AIToolCall) ([]string, error) {
	var failures []string
	for i, call := range calls {
		// A cancel that lands while a previous tool is running must stop the rest of the batch:
		// the user stopped the message, not just the model call. But the stopped batch still has
		// to close its asking turn: providers reject a replayed assistant tool_calls turn whose
		// later calls never got results, so abandoning the loop here without answering the
		// skipped calls would break every later message of this chat with a provider 400.
		if ctx.Err() != nil {
			s.fillCancelledCalls(chatID, calls[i:])
			return nil, ctx.Err()
		}
		s.emitEvent(chatID, domain.AIEventToolStart, call.Name, call.ArgsJSON, nil)
		result := s.runTool(ctx, o, call)
		if f := aiToolFailure(call, result); f != "" {
			failures = append(failures, f)
		}
		// ToolCallID is not decoration: replaying these results later without the id gets the
		// whole conversation rejected, so the loop binds it now instead of letting a later
		// caller reconstruct it from position - position is exactly what two-call turns break.
		s.appendHistory(chatID, domain.AIMessage{Role: "tool", Content: result, ToolCallID: call.ID, ToolName: call.Name})
		s.emitEvent(chatID, domain.AIEventToolDone, call.Name, aiEventDetail(result), nil)
	}
	return failures, nil
}

// fillCancelledCalls answers the calls a cancelled batch will never run, one result per call id.
// The wording is the one the model is allowed to relay: the user stopped the message, nothing
// failed. Without these the asking turn is an orphan and the next Send is a provider rejection.
func (s *AIChatService) fillCancelledCalls(chatID string, skipped []domain.AIToolCall) {
	const cancelled = `{"error":"cancelled before the tool ran"}`
	for _, call := range skipped {
		s.appendHistory(chatID, domain.AIMessage{Role: "tool", Content: cancelled, ToolCallID: call.ID, ToolName: call.Name})
		s.emitEvent(chatID, domain.AIEventToolDone, call.Name, "cancelled before the tool ran", nil)
	}
}

func (s *AIChatService) finishAnswer(chatID, text string, truncated bool) error {
	answer := domain.AIMessage{Role: "assistant", Content: text}
	s.appendHistory(chatID, answer)
	s.emitEvent(chatID, domain.AIEventAnswer, "", text, &answer)
	if truncated {
		// Between the answer and done so the renderer can attach the notice to the row it cuts,
		// and deliberately not an error: the turn completed as far as the provider's output limit
		// allowed (see domain.AIEventTruncated).
		s.emitEvent(chatID, domain.AIEventTruncated, "", "", nil)
	}
	s.emitEvent(chatID, domain.AIEventDone, "", "", nil)
	return nil
}

// promptFor builds one request's conversation: the system prompt plus this chat's transcript. The
// copy under the lock is what lets a concurrent Send on a different chat append to its own
// history while this request is in flight.
func (s *AIChatService) promptFor(chatID string) []domain.AIMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	history := s.histories[chatID]
	messages := make([]domain.AIMessage, 0, len(history)+1)
	messages = append(messages, domain.AIMessage{Role: "system", Content: systemPromptWith(s.extraSystemPrompt())})
	return append(messages, history...)
}

// extraSystemPrompt reads the user's addition to the system prompt fresh on every turn, so an
// edit in the settings dialog takes effect on the next model call without restarting anything.
// A read failure degrades to the built-in prompt: the addition is a nicety, and failing the send
// because one text field could not be fetched would punish a working chat for a settings glitch.
// The per-turn read costs one in-memory settings fetch next to a billed provider call.
func (s *AIChatService) extraSystemPrompt() string {
	ai, err := s.broker.enabledSettings()
	if err != nil {
		return ""
	}
	return ai.SystemPrompt
}

func (s *AIChatService) appendHistory(chatID string, msg domain.AIMessage) {
	s.mu.Lock()
	s.histories[chatID] = append(s.histories[chatID], msg)
	s.mu.Unlock()
}

func (s *AIChatService) beginChat(chatID string, cancel context.CancelFunc) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, busy := s.cancels[chatID]; busy {
		return false
	}
	s.cancels[chatID] = cancel
	return true
}

func (s *AIChatService) endChat(chatID string) {
	s.mu.Lock()
	delete(s.cancels, chatID)
	s.mu.Unlock()
}

func (s *AIChatService) emitEvent(chatID, kind, tool, detail string, msg *domain.AIMessage) {
	s.emit(domain.AIEvent{ChatID: chatID, Kind: kind, Tool: tool, Detail: detail, Message: msg})
}

// aiEventDetailLimit bounds what an event carries as a trace. The full result is in the history
// and in the audit row; an event is rendered in a chat line, and a 256 KiB command output has no
// rendered form worth sending.
const aiEventDetailLimit = 240

// aiEventDetail bounds a trace at the tool-row limit; cutRunes explains why the cut is made on
// runes rather than bytes.
func aiEventDetail(text string) string {
	return cutRunes(text, aiEventDetailLimit)
}
