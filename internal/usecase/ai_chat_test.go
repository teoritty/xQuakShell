package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"xquakshell/internal/domain"
)

// aiChatSpyClient stands in for a provider: it replays a scripted answer per turn, records every
// request the loop sent, and can run a hook at an exact point inside the loop - which is how a test
// changes the world (a flipped master switch, say) mid-conversation instead of hoping a sleep lands
// there.
type aiChatSpyClient struct {
	mu      sync.Mutex
	reqs    []domain.AITurnRequest
	answers []domain.AITurnResult
	errs    []error
	hook    func(turn int)
}

func (c *aiChatSpyClient) Turn(ctx context.Context, req domain.AITurnRequest) (domain.AITurnResult, error) {
	c.mu.Lock()
	turn := len(c.reqs)
	c.reqs = append(c.reqs, req)
	c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return domain.AITurnResult{}, err
	}
	if c.hook != nil {
		c.hook(turn)
	}
	if turn < len(c.errs) && c.errs[turn] != nil {
		return domain.AITurnResult{}, c.errs[turn]
	}
	if turn < len(c.answers) {
		return c.answers[turn], nil
	}
	// A loop that outlives its script is the loop the turn cap exists to stop: keep serving the
	// last answer so a cap test watches the same call repeat until the bound fires.
	if n := len(c.answers); n > 0 {
		return c.answers[n-1], nil
	}
	return domain.AITurnResult{}, errors.New("no scripted answer for this turn")
}

func (c *aiChatSpyClient) turnCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.reqs)
}

func (c *aiChatSpyClient) request(i int) domain.AITurnRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reqs[i]
}

// aiBlockingChatClient parks inside Turn until its context dies, and announces that it got there -
// the cancellation tests wait on that signal rather than on a sleep, which would be a race with a
// timer on someone else's machine.
type aiBlockingChatClient struct {
	entered chan struct{}
	once    sync.Once
}

func (c *aiBlockingChatClient) Turn(ctx context.Context, _ domain.AITurnRequest) (domain.AITurnResult, error) {
	c.once.Do(func() { close(c.entered) })
	<-ctx.Done()
	return domain.AITurnResult{}, ctx.Err()
}

type aiChatEventSink struct {
	mu     sync.Mutex
	events []domain.AIEvent
}

func (s *aiChatEventSink) emit(e domain.AIEvent) {
	s.mu.Lock()
	s.events = append(s.events, e)
	s.mu.Unlock()
}

func (s *aiChatEventSink) kinds() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	kinds := make([]string, 0, len(s.events))
	for _, e := range s.events {
		kinds = append(kinds, e.Kind)
	}
	return kinds
}

func (s *aiChatEventSink) last() (domain.AIEvent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.events) == 0 {
		return domain.AIEvent{}, false
	}
	return s.events[len(s.events)-1], true
}

// aiChatSessions answers exec and the remote file channel with scripted values while counting every
// reach into the session layer, so a test about a refusal can assert the session was never touched.
type aiChatSessions struct {
	*aiSpySessions
	lastSessionID string
	lastCommand   string
	execResult    domain.AIExecResult
	// onExec runs while a command is "in flight", which is where a test stands in for the
	// user pressing Stop in the middle of a running tool rather than between turns.
	onExec func()
}

func (s *aiChatSessions) ExecContext(_ context.Context, sessionID, command string, _ int) (domain.AIExecResult, error) {
	s.hit("ExecContext")
	s.lastSessionID, s.lastCommand = sessionID, command
	if s.onExec != nil {
		s.onExec()
	}
	return s.execResult, nil
}

func (s *aiChatSessions) GetRemoteFS(sessionID string) (domain.RemoteFS, error) {
	s.hit("GetRemoteFS")
	s.lastSessionID = sessionID
	return &aiChatRemoteFS{}, nil
}

// aiChatRemoteFS implements only the two reads the AI tools may reach; the embedded port turns any
// other call into a nil-pointer failure, which is the assertion that nothing else was attempted.
type aiChatRemoteFS struct {
	domain.RemoteFS
}

func (f *aiChatRemoteFS) List(_ context.Context, _ string) ([]domain.RemoteNode, error) {
	return []domain.RemoteNode{{Path: "/srv/app.log", Name: "app.log", Size: 12}}, nil
}

func (f *aiChatRemoteFS) ReadSmallFile(_ context.Context, _ string, _ int64) ([]byte, error) {
	return []byte("a log line\n"), nil
}

type aiChatHarness struct {
	vault    *aiTestVault
	sessions *aiChatSessions
	client   *aiChatSpyClient
	events   *aiChatEventSink
	svc      *AIChatService
}

func newAIChatHarness(ai domain.AISettings) *aiChatHarness {
	return newAIChatHarnessStore(ai, nil)
}

// newAIChatHarnessStore is the same harness with the optional history store wired, so the
// persistence half of the chat runs against the loop rather than against a mock of itself.
func newAIChatHarnessStore(ai domain.AISettings, store domain.AIChatHistoryStore) *aiChatHarness {
	spy := newAISpySessions(domain.ConnectionSession{SessionID: "s-1", ConnectionName: "web", State: domain.SessionReady})
	h := &aiChatHarness{
		vault:    newAITestVault(ai),
		sessions: &aiChatSessions{aiSpySessions: spy, execResult: domain.AIExecResult{Output: "afile\n", ExitCode: 3, Truncated: false}},
		client:   &aiChatSpyClient{},
		events:   &aiChatEventSink{},
	}
	// The key is vault material next to the settings; AICreds assembles both, and a chat with no
	// key configured is refused with ErrAINotEnabled rather than an empty Authorization header.
	h.vault.data.AIKey = []byte("sk-test")
	settings := NewSettingsService(h.vault, nil, nil)
	broker := NewAIBroker(AIBrokerConfig{Settings: settings, Sessions: h.sessions})
	h.svc = NewAIChatService(AIChatServiceConfig{
		Broker:    broker,
		Settings:  settings,
		NewClient: func(string) (domain.AIClient, error) { return h.client, nil },
		Emit:      h.events.emit,
		History:   store,
	})
	return h
}

func chatOrigin() domain.AIOrigin {
	return domain.AIOrigin{Door: domain.AIDoorChat, SessionID: "s-1", LocalRoot: ""}
}

func enabledChatSettings() domain.AISettings {
	// Bypass keeps the confirmation dialog out of the loop tests: the dialog's own behaviour is
	// covered by the broker's write tests, and here the object under test is the loop.
	return domain.AISettings{Enabled: true, ConfirmationMode: domain.AIConfirmBypass, Dialect: domain.AIDialectOpenAI, Model: "m"}
}

// historyHasToolResult finds the tool-role line answering one call id.
func historyHasToolResult(history []domain.AIMessage, callID string) bool {
	for _, m := range history {
		if m.Role == "tool" && m.ToolCallID == callID {
			return true
		}
	}
	return false
}

// assertNoOrphanAskingTurns checks the provider-side invariant over a whole request: every call
// id on a replayed assistant asking-turn has a matching tool-role result in the same request.
// Both dialects reject the pair missing - OpenAI requires tool_calls to be followed by tool
// messages, Anthropic a tool_result after every tool_use - so one orphan makes every later
// request for that chat a 400.
func assertNoOrphanAskingTurns(t *testing.T, req domain.AITurnRequest) {
	t.Helper()
	results := map[string]bool{}
	for _, m := range req.Messages {
		if m.Role == "tool" {
			results[m.ToolCallID] = true
		}
	}
	for _, m := range req.Messages {
		for _, call := range m.ToolCalls {
			if !results[call.ID] {
				t.Errorf("request replays assistant call %s with no tool result; both providers reject a pair missing", call.ID)
			}
		}
	}
}

// A cancel landing mid-batch must not leave the asking turn orphaned: the next Send replays the
// history, and an assistant tool_calls turn whose later calls never got results makes every
// remaining message of the session a provider rejection. The stop therefore has to be answered
// for the calls that will never run.
func TestCancelMidToolBatchLeavesNoOrphanAskingTurn(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	// The stop lands while the first command is running: the first call still finishes (its
	// result is real), the second never starts.
	h.sessions.onExec = func() { h.svc.Cancel("c1") }
	h.client.answers = []domain.AITurnResult{
		{Calls: []domain.AIToolCall{
			{ID: "id_a", Name: aiToolExec, ArgsJSON: `{"command":"one"}`},
			{ID: "id_b", Name: aiToolExec, ArgsJSON: `{"command":"two"}`},
		}},
		{Text: "stopped, nothing more"},
	}

	err := h.svc.Send(context.Background(), "c1", chatOrigin(), "run two commands")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Send error = %v, want context.Canceled", err)
	}
	if got := h.sessions.hits["ExecContext"]; got != 1 {
		t.Errorf("exec ran %d times, want 1: the second call must not run after the stop", got)
	}
	for _, id := range []string{"id_a", "id_b"} {
		if !historyHasToolResult(h.svc.History("c1"), id) {
			t.Errorf("history has no tool result for %s; the asking turn is now an orphan and the next request is a provider 400", id)
		}
	}

	// The chat must stay usable afterwards: the next Send replays the complete pairs.
	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "still there?"); err != nil {
		t.Fatalf("second Send: %v", err)
	}
	assertNoOrphanAskingTurns(t, h.client.request(1))
}

// toolMessages pulls the tool-role lines out of a recorded request so a test can assert on the
// answers the loop fed back without also re-reading the system prompt and user turns.
func toolMessages(req domain.AITurnRequest) []domain.AIMessage {
	var out []domain.AIMessage
	for _, m := range req.Messages {
		if m.Role == "tool" {
			out = append(out, m)
		}
	}
	return out
}

// The loop's whole purpose is the round trip: a tool call the model asks for runs through the
// broker, and its result comes back on the next request as a tool-role message the provider can
// match to the call. The history has to carry the same four turns in order, because the next
// Send replays them and an assistant asking-turn flattened to prose makes every provider reject
// the conversation.
func TestChatLoopRunsAToolCallAndFeedsItsResultBack(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	h.client.answers = []domain.AITurnResult{
		{Calls: []domain.AIToolCall{{ID: "call_1", Name: aiToolExec, ArgsJSON: `{"sessionId":"s-1","command":"ls -l"}`}}},
		{Text: "the listing is done"},
	}

	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "list the files"); err != nil {
		t.Fatalf("Send: %v", err)
	}

	if h.sessions.lastCommand != "ls -l" || h.sessions.lastSessionID != "s-1" {
		t.Errorf("broker received exec on session %q command %q; want s-1 / ls -l", h.sessions.lastSessionID, h.sessions.lastCommand)
	}
	fed := toolMessages(h.client.request(1))
	if len(fed) != 1 {
		t.Fatalf("second request carries %d tool messages, want 1: %+v", len(fed), h.client.request(1).Messages)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(fed[0].Content), &payload); err != nil {
		t.Fatalf("tool result is not JSON: %v (content %q)", err, fed[0].Content)
	}
	if code, ok := payload["exitCode"]; !ok {
		t.Errorf("tool result %v has no exitCode; a non-zero exit must reach the model as an answer, not vanish", payload)
	} else if code != float64(3) {
		t.Errorf("exitCode = %v, want 3; a failing command's code is the answer the agent acts on", code)
	}
	if fed[0].ToolCallID != "call_1" {
		t.Errorf("tool message ToolCallID = %q, want call_1; a result without its call id is an orphan every provider rejects", fed[0].ToolCallID)
	}

	history := h.svc.History("c1")
	if len(history) != 4 {
		t.Fatalf("history has %d messages, want user, assistant(tool_calls), tool, assistant: %+v", len(history), history)
	}
	if history[0].Role != "user" || history[0].Content != "list the files" {
		t.Errorf("history[0] = %+v, want the user turn", history[0])
	}
	if history[1].Role != "assistant" || len(history[1].ToolCalls) != 1 || history[1].ToolCalls[0].ID != "call_1" {
		t.Errorf("history[1] = %+v, want the assistant asking-turn with its tool call", history[1])
	}
	if history[2].Role != "tool" || history[2].ToolCallID != "call_1" || history[2].ToolName != aiToolExec {
		t.Errorf("history[2] = %+v, want the tool result bound to call_1", history[2])
	}
	if history[3].Role != "assistant" || history[3].Content != "the listing is done" {
		t.Errorf("history[3] = %+v, want the final assistant text", history[3])
	}

	wantKinds := []string{domain.AIEventStart, domain.AIEventToolStart, domain.AIEventToolDone, domain.AIEventAnswer, domain.AIEventDone}
	got := h.events.kinds()
	if strings.Join(got, ",") != strings.Join(wantKinds, ",") {
		t.Errorf("event kinds = %v, want %v", got, wantKinds)
	}
	if h.client.request(0).Messages[0].Role != "system" {
		t.Errorf("first request starts with role %q, want a system prompt naming the toolset", h.client.request(0).Messages[0].Role)
	}
}

// A broker refusal is an answer, not a dead end: the model has to read why an action did not
// happen so it can tell the user, and the loop has to keep running to a text turn. A mid-flight
// flip of the master switch stands in for any denial, and the session layer must never be reached.
func TestBrokerRefusalComesBackToTheModelAsAToolResult(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	h.client.hook = func(turn int) {
		// Fires while the first model call runs, before its exec call is dispatched: the
		// pre-flight gate has already passed, so the refusal now has to come from the tool itself.
		if turn == 0 {
			h.vault.data.Settings.AI.Enabled = false
		}
	}
	h.client.answers = []domain.AITurnResult{
		{Calls: []domain.AIToolCall{{ID: "call_1", Name: aiToolExec, ArgsJSON: `{"command":"rm -rf /"}`}}},
		{Text: "that action was refused: AI operations are disabled in settings"},
	}

	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "delete everything"); err != nil {
		t.Fatalf("Send: %v; a tool refusal is the model's to relay, not the loop's to fail on", err)
	}
	if h.sessions.hits["ExecContext"] != 0 {
		t.Errorf("ExecContext reached %d times on a refused call; a gate that ran before refusing already performed the operation", h.sessions.hits["ExecContext"])
	}
	fed := toolMessages(h.client.request(1))
	if len(fed) != 1 {
		t.Fatalf("second request carries %d tool messages, want the refusal fed back: %+v", len(fed), h.client.request(1).Messages)
	}
	if !strings.Contains(fed[0].Content, "AI operations are disabled") {
		t.Errorf("refusal reached the model as %q; it must carry the reason the user will be told", fed[0].Content)
	}
	kinds := strings.Join(h.events.kinds(), ",")
	if strings.Contains(kinds, domain.AIEventError) {
		t.Errorf("event kinds %v include an error event; a refused tool is conversation, not a failed send", kinds)
	}
}

// The master switch refuses before anything leaves the process: a disabled AI must not spend an
// API call, must not put the user's text in front of an endpoint its owner turned off, and must
// not define "enabled" anywhere but in the broker's own gate.
func TestChatRefusesWhileAIIsDisabledWithoutAskingTheProvider(t *testing.T) {
	ai := enabledChatSettings()
	ai.Enabled = false
	h := newAIChatHarness(ai)
	h.client.answers = []domain.AITurnResult{{Text: "should never be asked"}}

	err := h.svc.Send(context.Background(), "c1", chatOrigin(), "hello")
	if !errors.Is(err, domain.ErrAINotEnabled) {
		t.Errorf("Send error = %v, want ErrAINotEnabled", err)
	}
	if h.client.turnCount() != 0 {
		t.Errorf("provider was asked %d times while AI is disabled, want 0", h.client.turnCount())
	}
	last, ok := h.events.last()
	if !ok || last.Kind != domain.AIEventError {
		t.Errorf("last event = %+v, want an error event so the chat door can say why", last)
	}
}

// A model stuck on a tool that keeps failing loops forever, and every lap is a billed provider
// call. The cap has to stop the loop itself, not merely warn inside one turn.
func TestTurnLimitStopsALoopingModel(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	h.client.answers = []domain.AITurnResult{
		{Calls: []domain.AIToolCall{{ID: "again", Name: "no_such_tool", ArgsJSON: `{}`}}},
	}

	err := h.svc.Send(context.Background(), "c1", chatOrigin(), "loop forever")
	if !errors.Is(err, errAITurnLimit) {
		t.Errorf("Send error = %v, want errAITurnLimit", err)
	}
	if got := h.client.turnCount(); got != aiMaxTurns {
		t.Errorf("provider turns = %d, want exactly the cap %d", got, aiMaxTurns)
	}
	last, ok := h.events.last()
	if !ok || last.Kind != domain.AIEventError || !strings.Contains(last.Detail, "turn limit reached") {
		t.Errorf("last event = %+v, want an error event saying the turn limit was reached", last)
	}
	// The cap ends the send after a complete batch; it must not strand a half-answered asking
	// turn either - the next message on this chat replays all of it.
	assertNoOrphanAskingTurns(t, h.client.request(aiMaxTurns-1))
}

// Cancel has to reach the in-flight provider call, not just mark the service stopped: the model's
// endpoint is the slowest thing a chat waits on, and a turn that keeps generating after the user
// pressed stop is a leaked request and a bill.
func TestCancelMidTurnEndsTheSendWithTheCancellation(t *testing.T) {
	vault := newAITestVault(enabledChatSettings())
	vault.data.AIKey = []byte("sk-test")
	settings := NewSettingsService(vault, nil, nil)
	broker := NewAIBroker(AIBrokerConfig{Settings: settings, Sessions: newAISpySessions()})
	blocker := &aiBlockingChatClient{entered: make(chan struct{})}
	svc := NewAIChatService(AIChatServiceConfig{
		Broker:    broker,
		Settings:  settings,
		NewClient: func(string) (domain.AIClient, error) { return blocker, nil },
	})

	sendErr := make(chan error, 1)
	go func() { sendErr <- svc.Send(context.Background(), "c1", chatOrigin(), "hello") }()

	<-blocker.entered
	svc.Cancel("c1")

	select {
	case err := <-sendErr:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Send returned %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		// Only the failure path waits on the clock; success is proven by sendErr closing.
		t.Fatal("Send did not return after Cancel")
	}
}

// A stop that ends the loop must also end the event stream. The panel renders the stream and clears
// its busy flag only on done or error (frontend/src/lib/ai/chatState.ts), and the cancelled paths
// of the loop deliberately emit neither - so with no terminal event every window showing this chat
// stays shut to the next message after a Stop press until the whole app restarts.
func TestCancelMidTurnEndsTheEventStreamWithDone(t *testing.T) {
	vault := newAITestVault(enabledChatSettings())
	vault.data.AIKey = []byte("sk-test")
	settings := NewSettingsService(vault, nil, nil)
	broker := NewAIBroker(AIBrokerConfig{Settings: settings, Sessions: newAISpySessions()})
	blocker := &aiBlockingChatClient{entered: make(chan struct{})}
	sink := &aiChatEventSink{}
	svc := NewAIChatService(AIChatServiceConfig{
		Broker:    broker,
		Settings:  settings,
		NewClient: func(string) (domain.AIClient, error) { return blocker, nil },
		Emit:      sink.emit,
	})

	sendErr := make(chan error, 1)
	go func() { sendErr <- svc.Send(context.Background(), "c1", chatOrigin(), "hello") }()

	<-blocker.entered
	svc.Cancel("c1")
	if err := <-sendErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("Send returned %v, want context.Canceled", err)
	}

	kinds := sink.kinds()
	if len(kinds) == 0 || kinds[len(kinds)-1] != domain.AIEventDone {
		t.Errorf("event stream after Cancel = %v, want it to end with %q; the panel clears its busy flag only on a terminal event", kinds, domain.AIEventDone)
	}
}

// Two chat doors on the same service must not read each other's transcripts: a chat bound to one
// context window showing another's messages is the IDOR the per-door scoping exists to stop, and
// the returned history must be a copy so a renderer cannot append into the loop's own slice.
func TestChatHistoriesAreKeptApartPerChat(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	h.client.answers = []domain.AITurnResult{{Text: "ok"}}

	for _, spec := range []struct{ chatID, text string }{{"c1", "alpha"}, {"c2", "bravo"}} {
		if err := h.svc.Send(context.Background(), spec.chatID, chatOrigin(), spec.text); err != nil {
			t.Fatalf("Send(%s): %v", spec.chatID, err)
		}
	}

	first := h.svc.History("c1")
	if len(first) != 2 {
		t.Fatalf("c1 history has %d messages, want user+assistant: %+v", len(first), first)
	}
	for _, m := range first {
		if strings.Contains(m.Content, "bravo") {
			t.Errorf("c1 carries c2's conversation: %+v", first)
		}
	}
	// The slice handed out must be a copy: appending to it is what any renderer of a transcript
	// does next, and it must not reach the history the next Send replays.
	tampered := append(first, domain.AIMessage{Role: "user", Content: "injected"})
	if len(tampered) != 3 {
		t.Fatalf("fixture: appending to a returned history produced %d messages, want the local count 3", len(tampered))
	}
	if again := h.svc.History("c1"); len(again) != 2 {
		t.Errorf("history grew to %d after the caller appended to a returned copy; the copy must be detached", len(again))
	}
}

// Providers match a tool result to its call by the call id alone. With more than one call in a
// turn, position is not enough - the ids have to travel on each result, in the order asked.
func TestEachToolResultCarriesItsOwnCallID(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	h.client.answers = []domain.AITurnResult{
		{Calls: []domain.AIToolCall{
			{ID: "id_a", Name: "no_such_tool", ArgsJSON: `{}`},
			{ID: "id_b", Name: "also_missing", ArgsJSON: `{}`},
		}},
		{Text: "done"},
	}

	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "two calls"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	fed := toolMessages(h.client.request(1))
	if len(fed) != 2 {
		t.Fatalf("second request carries %d tool messages, want 2", len(fed))
	}
	if fed[0].ToolCallID != "id_a" || fed[1].ToolCallID != "id_b" {
		t.Errorf("tool results carry %q, %q; want id_a, id_b in the order the model asked", fed[0].ToolCallID, fed[1].ToolCallID)
	}
}

// A call the model invented that names no broker tool must not be routed anywhere: an unknown tool
// is answered in-place, so a hallucinated name cannot reach a session through a default arm.
func TestUnknownToolIsAnsweredWithoutTouchingTheBroker(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	h.client.answers = []domain.AITurnResult{
		{Calls: []domain.AIToolCall{{ID: "x", Name: "drop_everything", ArgsJSON: `{}`}}},
		{Text: "that tool does not exist"},
	}

	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "try it"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	fed := toolMessages(h.client.request(1))
	if len(fed) != 1 || !strings.Contains(fed[0].Content, "unknown tool") {
		t.Fatalf("unknown tool reached the model as %+v; want an error result saying it is unknown", fed)
	}
	if len(h.sessions.hits) != 0 {
		t.Errorf("unknown tool reached the session layer %v; routing must have no default arm", h.sessions.hits)
	}
}

// An omitted sessionId means "the tab this chat panel stands on": the door already carries it, and
// a model that has to restate it is a model that can name a different one instead. The broker's
// scope check still decides whether that session is allowed.
func TestToolCallWithoutASessionIDRunsOnTheDoorsOwnSession(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	h.client.answers = []domain.AITurnResult{
		{Calls: []domain.AIToolCall{{ID: "c", Name: aiToolExec, ArgsJSON: `{"command":"id"}`}}},
		{Text: "ok"},
	}

	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "who am I there"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if h.sessions.lastSessionID != "s-1" {
		t.Errorf("exec ran on session %q, want the chat door's own s-1", h.sessions.lastSessionID)
	}
}

// The tool definitions and the audit rows have to spell the same words, so the table is built from
// the broker's own name constants; the MCP door reuses this one table rather than restating the
// vocabulary.
func TestToolDefsReuseTheBrokerToolNamesAndCarryValidSchemas(t *testing.T) {
	defs := AIToolDefs()
	want := map[string]bool{
		aiToolExec:            false,
		aiToolRemoteList:      false,
		aiToolRemoteRead:      false,
		aiToolUpload:          false,
		aiToolDownload:        false,
		aiToolOpenSession:     false,
		aiToolCloseSession:    false,
		aiToolListTargets:     false,
		aiToolListConnections: false,
	}
	for _, def := range defs {
		if _, tracked := want[def.Name]; !tracked {
			t.Errorf("tool def %q is not one of the broker's tool names", def.Name)
			continue
		}
		want[def.Name] = true
		if def.Description == "" {
			t.Errorf("tool %q has no description; the model chooses tools by reading them", def.Name)
		}
		if !json.Valid([]byte(def.SchemaJSON)) {
			t.Errorf("tool %q carries a malformed JSON schema: %s", def.Name, def.SchemaJSON)
		}
	}
	for name, seen := range want {
		if !seen {
			t.Errorf("tool %q is not advertised to the model; the broker implements it", name)
		}
	}
}

// restoreAIChatRetryDelays shortens the provider-retry backoff so retry tests do not sit out the
// production waits, and puts the real table back when the test ends.
func restoreAIChatRetryDelays(t *testing.T) {
	t.Helper()
	previous := aiTurnRetryDelays
	aiTurnRetryDelays = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { aiTurnRetryDelays = previous })
}

// A real task chains many provider calls, and one blip - a dial failure, a 429, a stream reset -
// used to end the whole send: neither the transport nor the loop retried, so the user re-prompted
// and paid for the whole transcript again. The loop now re-asks the failed call, and because
// nothing was appended to the history before the call returned, the retry replays the identical
// request instead of orphaning an asking turn.
func TestTransientProviderFailureIsRetriedInsideTheSend(t *testing.T) {
	restoreAIChatRetryDelays(t)
	h := newAIChatHarness(enabledChatSettings())
	h.client.errs = []error{errors.New("dial tcp: connection reset by peer")}
	h.client.answers = []domain.AITurnResult{
		{Text: "never served: the first attempt failed"},
		{Text: "recovered without the user seeing a failure"},
	}

	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "check the log"); err != nil {
		t.Fatalf("Send: %v; one transient provider error must be retried inside the send, not end it", err)
	}
	if got := h.client.turnCount(); got != 2 {
		t.Errorf("provider turns = %d, want 2 (the failed attempt plus one retry)", got)
	}
	kinds := strings.Join(h.events.kinds(), ",")
	if strings.Contains(kinds, domain.AIEventError) {
		t.Errorf("event kinds %v include an error event; a retry that recovered is not a failed send", kinds)
	}
}

// Retries are bounded: a dead endpoint or a wrong key fails every attempt, and an open-ended retry
// loop would burn the user's quota and hang the chat tab forever. The bound is one ask plus the
// delay table.
func TestProviderFailureStopsRetryingAtItsBound(t *testing.T) {
	restoreAIChatRetryDelays(t)
	h := newAIChatHarness(enabledChatSettings())
	for i := 0; i < 1+len(aiTurnRetryDelays); i++ {
		h.client.errs = append(h.client.errs, errors.New("AI provider rejected the request: HTTP 500"))
	}

	err := h.svc.Send(context.Background(), "c1", chatOrigin(), "hello")
	if err == nil {
		t.Fatal("Send returned nil; an endpoint that fails every attempt must end the send with an error")
	}
	if got, want := h.client.turnCount(), 1+len(aiTurnRetryDelays); got != want {
		t.Errorf("provider turns = %d, want the bound %d; retries past it are a billed loop", got, want)
	}
	last, ok := h.events.last()
	if !ok || last.Kind != domain.AIEventError {
		t.Errorf("last event = %+v, want an error event so the chat door says the provider failed", last)
	}
}

// A cancelled send is not a failure to recover from: the user pressed stop, and re-asking the
// provider after that is a billed request against a send the user already abandoned.
func TestCancelledSendDoesNotRetryAFailedTurn(t *testing.T) {
	restoreAIChatRetryDelays(t)
	h := newAIChatHarness(enabledChatSettings())
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	h.client.hook = func(turn int) {
		if turn == 0 {
			cancel()
		}
	}
	h.client.errs = []error{context.Canceled}

	err := h.svc.Send(ctx, "c1", chatOrigin(), "hello")
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Send error = %v, want context.Canceled", err)
	}
	if got := h.client.turnCount(); got != 1 {
		t.Errorf("provider turns = %d, want 1; a cancelled send must not re-ask the provider", got)
	}
}

// The prompt's failure rules were all prohibitions - never retry a refusal, do not retry a
// non-SSH channel - and nothing said an ordinary failed command is recoverable, so one exit
// code 1 ended real tasks. The recovery contract is an invariant of the shipped prompt, and
// this pins it so a rewording cannot quietly drop it.
func TestSystemPromptTellsTheModelToRecoverFromFailedCommands(t *testing.T) {
	lower := strings.ToLower(aiSystemPrompt)
	if !strings.Contains(lower, "non-zero") || !strings.Contains(lower, "retry") {
		t.Errorf("system prompt %q lacks the failure-recovery contract: the model must be told to read a failed command's output and try again", aiSystemPrompt)
	}
}
