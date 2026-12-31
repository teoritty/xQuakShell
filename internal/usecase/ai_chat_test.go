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
	if !errors.Is(err, ErrAITurnLimit) {
		t.Errorf("Send error = %v, want ErrAITurnLimit", err)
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

// recoveryNudgeIn returns the recovery instruction a recorded request carries, or "" when it
// carries none. The prefix is the contract between aiRecoveryNudge and the loop: an instruction
// that stops with those words stops nudging the model without anything failing loudly.
func recoveryNudgeIn(req domain.AITurnRequest) string {
	for _, m := range req.Messages {
		if m.Role == "user" && strings.HasPrefix(m.Content, "The previous tool calls failed:") {
			return m.Content
		}
	}
	return ""
}

// A model narrating beside its tool calls is telling the user what it is about to check. The
// panel can only show that if the loop streams it: storing the prose in the asking turn without
// an event left the user watching bare tool rows, unable to tell a diagnosed failure from a
// mistake. The narration event has to land before the tool row it introduces.
func TestSendStreamsModelNarrationBeforeItsToolCall(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	h.sessions.execResult = domain.AIExecResult{Output: "web  Up\n", ExitCode: 0}
	h.client.answers = []domain.AITurnResult{
		{Text: "I will check the active containers", Calls: []domain.AIToolCall{{ID: "id_n", Name: aiToolExec, ArgsJSON: `{"command":"docker ps"}`}}},
		{Text: "the containers are up"},
	}

	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "check the containers"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	wantKinds := []string{domain.AIEventStart, domain.AIEventAnswer, domain.AIEventToolStart, domain.AIEventToolDone, domain.AIEventAnswer, domain.AIEventDone}
	if got := strings.Join(h.events.kinds(), ","); got != strings.Join(wantKinds, ",") {
		t.Errorf("event kinds = %v, want the narration answer before the tool rows", got)
	}
	if d := h.events.events[1].Detail; d != "I will check the active containers" {
		t.Errorf("first answer event = %q, want the model's narration verbatim", d)
	}
}

// One failed command used to be answerable by a resignation: the loop fed the failure back, but
// nothing demanded the model work with it. After a failing batch the next request carries an
// explicit recovery instruction naming the failure, so the give-up the user complained about has
// to be answered by a corrected attempt or by an explanation that names what failed.
func TestFailingCommandPutsARecoveryInstructionOnTheNextRequest(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings()) // the harness exec exits 3 - a failed command
	h.client.answers = []domain.AITurnResult{
		{Calls: []domain.AIToolCall{{ID: "id_f", Name: aiToolExec, ArgsJSON: `{"command":"docker logs x"}`}}},
		{Text: "that container does not exist, checking the running ones first", Calls: []domain.AIToolCall{{ID: "id_f2", Name: aiToolExec, ArgsJSON: `{"command":"docker ps"}`}}},
		{Text: "the log came from web"},
	}

	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "read the container log"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if recoveryNudgeIn(h.client.request(0)) != "" {
		t.Errorf("the first request carries a recovery instruction; nothing has failed yet")
	}
	nudge := recoveryNudgeIn(h.client.request(1))
	if !strings.Contains(nudge, "exited 3") || !strings.Contains(nudge, aiToolExec) {
		t.Errorf("second request nudge = %q; want it to name the failed tool and its exit code", nudge)
	}
	// The recovery instruction is plumbing, not conversation: a restored transcript must hold
	// only what the user, the model and the tools said.
	for _, m := range h.svc.History("c1") {
		if strings.Contains(m.Content, "The previous tool calls failed") {
			t.Errorf("history carries the recovery instruction as %+v; the panel would show it as the user's own words", m)
		}
	}
	// The model's post-failure commentary reaches the panel between the two tool rows.
	wantKinds := []string{domain.AIEventStart, domain.AIEventToolStart, domain.AIEventToolDone, domain.AIEventAnswer, domain.AIEventToolStart, domain.AIEventToolDone, domain.AIEventAnswer, domain.AIEventDone}
	if got := strings.Join(h.events.kinds(), ","); got != strings.Join(wantKinds, ",") {
		t.Errorf("event kinds = %v, want the failure commentary between the tool rows", got)
	}
}

// Recovery is bounded: an endpoint or a task where every command fails must not be prodded
// forever, and past the cap the model's final sentence is served rather than retried.
func TestRecoveryNudgesAreBoundedPerSend(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	h.client.answers = []domain.AITurnResult{
		{Calls: []domain.AIToolCall{{ID: "id_1", Name: aiToolExec, ArgsJSON: `{"command":"one"}`}}},
		{Calls: []domain.AIToolCall{{ID: "id_2", Name: aiToolExec, ArgsJSON: `{"command":"two"}`}}},
		{Calls: []domain.AIToolCall{{ID: "id_3", Name: aiToolExec, ArgsJSON: `{"command":"three"}`}}},
		{Text: "I could not make this command work: it exits 3 every time"},
	}

	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "make it work"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if recoveryNudgeIn(h.client.request(1)) == "" || recoveryNudgeIn(h.client.request(2)) == "" {
		t.Errorf("requests after the first two failing batches carry no nudge; the first %d failures must each ask once", aiMaxRecoveryNudges)
	}
	if recoveryNudgeIn(h.client.request(3)) != "" {
		t.Errorf("request past the nudge bound still carries one; %d ignored instructions are the stop", aiMaxRecoveryNudges)
	}
	// The stream ends answer + done: the bounded give-up is served as prose, not as an error.
	kinds := h.events.kinds()
	if len(kinds) < 2 || kinds[len(kinds)-2] != domain.AIEventAnswer || kinds[len(kinds)-1] != domain.AIEventDone {
		t.Fatalf("event tail = %v, want answer then done; a bounded recovery stop is prose, not a failed send", kinds)
	}
	if d := h.events.events[len(kinds)-2].Detail; !strings.Contains(d, "could not make this command work") {
		t.Errorf("final answer = %q, want the model's bounded give-up served verbatim", d)
	}
}

// aiToolFailure is the whole failure taxonomy: exit code without an error field is the exec
// tool's shape (a failing command whose output the model must read, not hide), the two user
// refusals are the user's decision and must never trigger a retry instruction, and a policy
// refusal is a fixable failure - a corrected path or switch is what recovery is for.
func TestAiToolFailureNamesRecoverableFailuresOnly(t *testing.T) {
	execCall := domain.AIToolCall{ID: "1", Name: aiToolExec}
	uploadCall := domain.AIToolCall{ID: "2", Name: aiToolUpload}

	if got := aiToolFailure(execCall, `{"exitCode":1,"output":"Error: No such container: x"}`); !strings.Contains(got, "exited 1") || !strings.Contains(got, "No such container") {
		t.Errorf("a non-zero exit classified as %q; want the exit code and output quoted for the recovery nudge", got)
	}
	if got := aiToolFailure(execCall, `{"exitCode":0,"output":"web  Up"}`); got != "" {
		t.Errorf("a successful command classified as %q; only a non-zero exit is a failure", got)
	}
	if got := aiToolFailure(uploadCall, `{"error":"`+domain.ErrAIConfirmDenied.Error()+`"}`); got != "" {
		t.Errorf("a user refusal classified as %q; a refusal is the user's decision, never a failure to recover from", got)
	}
	if got := aiToolFailure(uploadCall, `{"error":"`+domain.ErrAIConfirmTimeout.Error()+`"}`); got != "" {
		t.Errorf("a confirmation timeout classified as %q; nobody was there is not a failure to retry", got)
	}
	if got := aiToolFailure(uploadCall, `{"error":"path is outside the directory"}`); !strings.Contains(got, "outside the directory") {
		t.Errorf("a policy refusal classified as %q; a corrected call can fix it, so it must reach the nudge", got)
	}
	if got := aiToolFailure(execCall, `not json at all`); got != "" {
		t.Errorf("a non-JSON result classified as %q; an unparseable result is not a named failure", got)
	}

	// The excerpt flattens multiline output to one bullet: the nudge lists failures by line, and
	// a raw command output would tear the list apart.
	long := aiRecoveryExcerpt("line one\nline two\n" + strings.Repeat("x", 400))
	if strings.Contains(long, "\n") || len([]rune(long)) > aiRecoveryExcerptLimit+1 {
		t.Errorf("excerpt = %q, want one flattened line bounded by the excerpt limit", long)
	}
}

// The commentary rule is what turns bare tool rows into a narrated run; the loop streams whatever
// prose arrives beside a call, but a model left without the rule answers with calls only. Pinning
// the sentence keeps a rewording from quietly dropping the feature.
func TestSystemPromptCarriesTheNarrationContract(t *testing.T) {
	lower := strings.ToLower(aiSystemPrompt)
	if !strings.Contains(lower, "one short sentence") || !strings.Contains(lower, "what failed and what you will try next") {
		t.Errorf("system prompt %q lacks the commentary contract: the model must be told to narrate each step and each failure", aiSystemPrompt)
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

// The adapter degrades once per call; the service remembers, so the gateway's refusal
// round-trip is paid once per endpoint for the life of the app. Keying on dialect+base URL+model
// matters because all three decide whether the knob fits: the same gateway under a different
// model must get the thinking request again.
func TestServiceRemembersDegradedEndpoint(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	h.client.answers = []domain.AITurnResult{{Text: "ok", Degraded: "thinking"}}
	creds := domain.AICreds{
		Dialect: domain.AIDialectAnthropic,
		BaseURL: "https://gateway.example/v1",
		APIKey:  "sk-test",
		Model:   "m1",
	}

	if _, err := h.svc.askModel(context.Background(), creds, h.client, "chat1", ""); err != nil {
		t.Fatalf("first askModel: %v", err)
	}
	if h.client.request(0).DisableThinking {
		t.Error("first request already disabled thinking, want the full shape until the endpoint refuses it")
	}
	if _, err := h.svc.askModel(context.Background(), creds, h.client, "chat1", ""); err != nil {
		t.Fatalf("second askModel: %v", err)
	}
	if !h.client.request(1).DisableThinking {
		t.Error("second request still asked for thinking, want it disabled after the endpoint degraded")
	}

	other := creds
	other.Model = "m2"
	if _, err := h.svc.askModel(context.Background(), other, h.client, "chat1", ""); err != nil {
		t.Fatalf("askModel with another model: %v", err)
	}
	if h.client.request(2).DisableThinking {
		t.Error("another model on the same base URL lost thinking, want the memo scoped to the key that degraded")
	}
}

// A gateway that accepts thinking but refuses the raised cap must stop paying for
// it on every later call: the memo maps to DisableRaisedCap, not DisableThinking,
// because the thinking itself works there.
func TestServiceRemembersRaisedCapDegradation(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	h.client.answers = []domain.AITurnResult{{Text: "ok", Degraded: "max_tokens"}}
	creds := domain.AICreds{
		Dialect: domain.AIDialectAnthropic,
		BaseURL: "https://gateway.example/v1",
		APIKey:  "sk-test",
		Model:   "m1",
	}

	if _, err := h.svc.askModel(context.Background(), creds, h.client, "chat1", ""); err != nil {
		t.Fatalf("first askModel: %v", err)
	}
	if h.client.request(0).DisableThinking || h.client.request(0).DisableRaisedCap {
		t.Error("first request already degraded, want the full shape until the endpoint refuses the cap")
	}
	if _, err := h.svc.askModel(context.Background(), creds, h.client, "chat1", ""); err != nil {
		t.Fatalf("second askModel: %v", err)
	}
	second := h.client.request(1)
	if !second.DisableRaisedCap {
		t.Error("second request still raised the refused cap, want the memo applied to the cap")
	}
	if second.DisableThinking {
		t.Error("second request lost thinking entirely, want only the raised cap dropped")
	}
}

// eventDetails collects the Detail of every event of one kind, in emission order.
func eventDetails(sink *aiChatEventSink, kind string) []string {
	sink.mu.Lock()
	defer sink.mu.Unlock()
	var out []string
	for _, e := range sink.events {
		if e.Kind == kind {
			out = append(out, e.Detail)
		}
	}
	return out
}

// indexOfKind returns the first index at or after from whose kind matches, or -1.
func indexOfKind(kinds []string, kind string, from int) int {
	for i := from; i < len(kinds); i++ {
		if kinds[i] == kind {
			return i
		}
	}
	return -1
}

// Draft events carry the full text accumulated so far, never a fragment: EventsEmit is
// fire-and-forget, so a delta-based renderer corrupts its row on a dropped event while a
// replace-based one converges however many events it missed (domain.AIEventThinking). Reading
// the emitted Details is what fails this test if the semantics regress to fragments.
func TestThinkingAndDraftEventsCarryFullTextSoFar(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	h.client.answers = []domain.AITurnResult{{Text: "ab"}}
	h.client.hook = func(turn int) {
		req := h.client.request(turn)
		if req.OnThinking != nil {
			req.OnThinking("x")
			req.OnThinking("y")
		}
		if req.OnDelta != nil {
			req.OnDelta("a")
			req.OnDelta("b")
		}
	}

	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "hello"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got := strings.Join(eventDetails(h.events, domain.AIEventThinking), "|"); got != "x|xy" {
		t.Errorf("thinking details = %q, want \"x|xy\": the first fragment opens the row and the end-of-call flush delivers the whole text, so no fragment is ever lost", got)
	}
	if got := strings.Join(eventDetails(h.events, domain.AIEventAnswerDraft), "|"); got != "a|ab" {
		t.Errorf("answerDraft details = %q, want \"a|ab\"", got)
	}
}

// The draft must be visible before the answer that finalizes it, and that answer before the
// tool rows that follow the same call - the frontend reducer (frontend/src/lib/ai/chatState.ts)
// pairs them by emission order. The accumulator also belongs to one model call: a second call's
// thinking row must not carry the first call's reasoning back onto the screen.
func TestDraftsFinalizeBeforeToolStart(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	h.sessions.execResult = domain.AIExecResult{Output: "web  Up\n", ExitCode: 0}
	h.client.answers = []domain.AITurnResult{
		{Text: "I will check the containers", Calls: []domain.AIToolCall{{ID: "id_n", Name: aiToolExec, ArgsJSON: `{"command":"docker ps"}`}}},
		{Text: "the containers are up"},
	}
	h.client.hook = func(turn int) {
		req := h.client.request(turn)
		if req.OnThinking == nil {
			return
		}
		if turn == 0 {
			req.OnThinking("checking what is running")
			if req.OnDelta != nil {
				req.OnDelta("I will ")
				req.OnDelta("check the containers")
			}
		} else {
			req.OnThinking("that is all")
		}
	}

	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "check the containers"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	kinds := h.events.kinds()
	pos := -1
	for _, kind := range []string{domain.AIEventThinking, domain.AIEventAnswerDraft, domain.AIEventAnswer, domain.AIEventToolStart} {
		i := indexOfKind(kinds, kind, pos+1)
		if i < 0 {
			t.Fatalf("event kinds = %v, want %q emitted after the kinds before it", kinds, kind)
		}
		pos = i
	}
	if kinds[len(kinds)-1] != domain.AIEventDone {
		t.Errorf("event stream = %v, want it to end with %q", kinds, domain.AIEventDone)
	}
	if got := eventDetails(h.events, domain.AIEventThinking); len(got) == 0 || got[len(got)-1] != "that is all" {
		t.Errorf("thinking details = %q, want the second call's row to carry only its own text: the accumulator belongs to one model call", got)
	}
}

// A cut-off answer has to say so: a silently shortened reply reads as a model that chose to
// stop. The event sits between the answer and done so the renderer can attach the notice to
// the row it cuts, and it is not an error - the turn completed as far as the provider's output
// limit allowed.
func TestTruncatedFlagEmitsTruncatedEventBeforeDone(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	h.client.answers = []domain.AITurnResult{{Text: "the log shows a timeout in the middle of the", Truncated: true}}

	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "read the log"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	wantKinds := []string{domain.AIEventStart, domain.AIEventAnswer, domain.AIEventTruncated, domain.AIEventDone}
	if got := strings.Join(h.events.kinds(), ","); got != strings.Join(wantKinds, ",") {
		t.Errorf("event kinds = %v, want %v: a cut answer says so before the stream closes", got, wantKinds)
	}
}

// Most models reason nothing on most turns, and a thinking row for a turn that reasoned
// nothing is the stub this change exists to remove.
func TestNoThinkingEventsWhenModelSendsNone(t *testing.T) {
	h := newAIChatHarness(enabledChatSettings())
	h.client.answers = []domain.AITurnResult{{Text: "plain answer"}}

	if err := h.svc.Send(context.Background(), "c1", chatOrigin(), "hello"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got := eventDetails(h.events, domain.AIEventThinking); len(got) != 0 {
		t.Errorf("thinking events = %q, want none: the model streamed no reasoning", got)
	}
	if got := eventDetails(h.events, domain.AIEventAnswerDraft); len(got) != 0 {
		t.Errorf("answerDraft events = %q, want none: the model streamed no partial text", got)
	}
}

// aiChatStalledThinkingClient streams a partial thinking row, announces it arrived, and then
// parks until its context dies - the provider-side shape of pressing stop while a model call
// is still reasoning. The callbacks are the point as much as the park: whether partial
// thinking is kept, dropped, or left streaming past the terminal event is only decided in
// this shape.
type aiChatStalledThinkingClient struct {
	entered chan struct{}
	once    sync.Once
}

func (c *aiChatStalledThinkingClient) Turn(ctx context.Context, req domain.AITurnRequest) (domain.AITurnResult, error) {
	if req.OnThinking != nil {
		req.OnThinking("weighing two ")
		req.OnThinking("approaches")
	}
	c.once.Do(func() { close(c.entered) })
	<-ctx.Done()
	return domain.AITurnResult{}, ctx.Err()
}

// A thinking row mid-stream is also the state in which the user presses stop. The stream must
// still end with done - the panel unlocks the chat on a terminal event - and the reasoning
// that made it out may show, but it must not leave the stream unterminated.
func TestCancelMidThinkingStillEndsWithDone(t *testing.T) {
	vault := newAITestVault(enabledChatSettings())
	vault.data.AIKey = []byte("sk-test")
	settings := NewSettingsService(vault, nil, nil)
	broker := NewAIBroker(AIBrokerConfig{Settings: settings, Sessions: newAISpySessions()})
	stalled := &aiChatStalledThinkingClient{entered: make(chan struct{})}
	sink := &aiChatEventSink{}
	svc := NewAIChatService(AIChatServiceConfig{
		Broker:    broker,
		Settings:  settings,
		NewClient: func(string) (domain.AIClient, error) { return stalled, nil },
		Emit:      sink.emit,
	})

	sendErr := make(chan error, 1)
	go func() { sendErr <- svc.Send(context.Background(), "c1", chatOrigin(), "hello") }()

	<-stalled.entered
	svc.Cancel("c1")
	if err := <-sendErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("Send returned %v, want context.Canceled", err)
	}
	if got := eventDetails(sink, domain.AIEventThinking); len(got) == 0 {
		t.Errorf("no thinking events arrived, want the streamed fragments to have produced at least one")
	}
	kinds := sink.kinds()
	if kinds[len(kinds)-1] != domain.AIEventDone {
		t.Errorf("event stream = %v, want it to end with %q even after a cancelled thinking stream", kinds, domain.AIEventDone)
	}
}

// The throttle keeps the live row visibly alive without putting one event per token on the
// bridge. A frozen clock makes the coalescing itself observable: a test that waited out real
// 200 ms windows would be a race with someone else's machine (§5.6).
func TestDraftEventsCoalesceInsideTheThrottleWindow(t *testing.T) {
	var got []domain.AIEvent
	fake := time.Unix(0, 0)
	sink := newStreamSink("c1", func(e domain.AIEvent) { got = append(got, e) }, func() time.Time { return fake })

	sink.delta("a")
	if len(got) != 1 || got[0].Detail != "a" {
		t.Fatalf("after the first fragment got %+v, want one answerDraft carrying \"a\": the row must open immediately, not after the first window", got)
	}
	fake = fake.Add(5 * time.Millisecond)
	sink.delta("b")
	if len(got) != 1 {
		t.Errorf("events after a fragment inside the throttle window = %+v, want still one: the row is replace-based, so the next event can carry \"ab\" instead of this fragment", got)
	}
	fake = fake.Add(aiDraftMinGap)
	sink.delta("c")
	if len(got) != 2 || got[1].Detail != "abc" {
		t.Errorf("events after the window closed = %+v, want a second answerDraft carrying \"abc\"", got)
	}
	sink.flush()
	if len(got) != 2 {
		t.Errorf("events after a flush with nothing held back = %+v, want no duplicate of text already delivered", got)
	}
}
