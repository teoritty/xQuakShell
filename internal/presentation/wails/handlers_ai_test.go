package wails

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"xquakshell/internal/domain"
	"xquakshell/internal/usecase"
)

// aiBrokenVault cannot answer at all. Its error text is deliberately full of implementation
// noise: the handler's job is that none of it reaches the frontend, so a test that only checked
// "an error came back" would pass for the pass-through implementation that leaks it.
type aiBrokenVault struct {
	domain.VaultRepository
	getErr error
}

func (v aiBrokenVault) GetData() (*domain.VaultData, error) { return nil, v.getErr }

// aiOpenVault is an in-memory vault standing in for an unlocked one. Only the two reads and
// writes the AI feature touches are implemented; the embedded interface makes every other call
// a nil-pointer panic, which is the right failure for a test that wandered somewhere else.
type aiOpenVault struct {
	domain.VaultRepository
	data domain.VaultData
}

func (v *aiOpenVault) GetData() (*domain.VaultData, error) { return &v.data, nil }

func (v *aiOpenVault) UpdateData(_ context.Context, mutate func(*domain.VaultData) error) error {
	return mutate(&v.data)
}

// VerifyMasterPassword always fails, so a change that asks for re-authentication is refused the
// same way a wrong password refuses it in the real vault.
func (v *aiOpenVault) VerifyMasterPassword(context.Context, string) error {
	return errors.New("master password does not open the vault")
}

func (v *aiOpenVault) IsUnlocked() bool { return true }

// aiCapturedAudit keeps the rows a handler wrote so a test can read what the audit log would
// show, which is the only place to check that key material stayed out of it.
type aiCapturedAudit struct {
	domain.AuditLogRepository
	mu   sync.Mutex
	rows []domain.AuditEntry
}

func (r *aiCapturedAudit) Append(_ context.Context, entry domain.AuditEntry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows = append(r.rows, entry)
	return nil
}

func (r *aiCapturedAudit) appended() []domain.AuditEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]domain.AuditEntry(nil), r.rows...)
}

// aiStubClient answers one turn with what the test asked for. entered closes when the model call
// starts and release is what lets a blocked call finish, which is how the busy-chat test gets a
// send that is provably still in flight.
type aiStubClient struct {
	result  domain.AITurnResult
	entered chan struct{}
	release chan struct{}
}

func (c *aiStubClient) Turn(ctx context.Context, _ domain.AITurnRequest) (domain.AITurnResult, error) {
	if c.entered != nil {
		close(c.entered)
	}
	if c.release != nil {
		select {
		case <-c.release:
		case <-ctx.Done():
			return domain.AITurnResult{}, ctx.Err()
		}
	}
	return c.result, nil
}

// aiNoClient fails any call: tests that must never reach a provider fail loudly if they do.
func aiNoClient(string) (domain.AIClient, error) {
	return nil, errors.New("no AI client expected by this test")
}

// aiVaultWithAI is a vault whose AI section is on and whose key is a planted value, so any
// payload that quotes configuration is caught by the credential assertions below.
const aiPlantedKey = "sk-live-planted-endpoint-key"

func aiVaultWithAI() *aiOpenVault {
	return &aiOpenVault{data: domain.VaultData{
		AIKey: []byte(aiPlantedKey),
		Settings: &domain.AppSettings{AI: domain.AISettings{
			Enabled: true, Dialect: domain.AIDialectOpenAI, Model: "answer-model",
			ConfirmationMode: domain.AIConfirmBypass,
		}},
	}}
}

// aiHarness is the AppAPI the AI handlers need, wired to the real use-case services over
// in-memory ports. The fake sits at the vault and audit ports rather than at the service
// boundary: the refusals under test are produced by the broker's own gate, and a fake chat
// service would assert the handler against a copy of itself.
type aiHarness struct {
	api    *AppAPI
	vault  *aiOpenVault
	audit  *aiCapturedAudit
	mu     sync.Mutex
	events []emitEvent
}

type emitEvent struct {
	name string
	data any
}

func newAIHarness(t *testing.T, vault *aiOpenVault, newClient func(string) (domain.AIClient, error)) *aiHarness {
	return newAIHarnessStore(t, vault, newClient, nil)
}

// newAIHarnessStore is the same harness with the optional chat-history store wired, so the
// history RPCs run against a real store instead of against a service with no way to answer them.
func newAIHarnessStore(t *testing.T, vault *aiOpenVault, newClient func(string) (domain.AIClient, error), store domain.AIChatHistoryStore) *aiHarness {
	t.Helper()
	settings := usecase.NewSettingsService(vault, nil, nil)
	confirm := &usecase.AIConfirmPrompts{}
	auditRepo := &aiCapturedAudit{}
	api := &AppAPI{
		settingsSvc: settings,
		aiConfirm:   confirm,
		aiAudit:     usecase.NewAIAuditRecorder(auditRepo),
	}
	broker := usecase.NewAIBroker(usecase.AIBrokerConfig{
		Settings:  settings,
		Confirm:   confirm,
		ConfirmUI: api.AIConfirmUI(),
	})
	api.aiChat = usecase.NewAIChatService(usecase.AIChatServiceConfig{
		Broker:    broker,
		Settings:  settings,
		NewClient: newClient,
		Emit:      api.EmitAIChat,
		History:   store,
	})
	h := &aiHarness{api: api, vault: vault, audit: auditRepo}
	h.captureEvents()
	return h
}

// captureEvents installs the event sink. The sink is offered every event before the main window
// sees it, so what is recorded here is exactly the payload the frontend would be handed, with no
// running webview and no Wails lifecycle context.
func (h *aiHarness) captureEvents() {
	h.api.SetEventSink(func(name string, data any) bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.events = append(h.events, emitEvent{name: name, data: data})
		return false
	})
}

func (h *aiHarness) ofName(name string) []any {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []any
	for _, e := range h.events {
		if e.name == name {
			out = append(out, e.data)
		}
	}
	return out
}

// aiLongBase64Run is what a smuggled binary blob looks like in an event: the panel renders every
// trace as text, so anything that has to be decoded first is not a rendered trace.
//
// It is measured over the human-facing fields only, not over the whole payload. A request id is
// an opaque hex token by design, and hex is a subset of the base64 alphabet - screening the ids
// too would flag the dialog's own address, which is the one field the answer has to name.
var aiLongBase64Run = regexp.MustCompile(`[A-Za-z0-9+/]{32,}={0,2}`)

// aiCredentialFree fails an event payload that carries the endpoint key or a field that could
// carry it, and fails any of its rendered text parts that is really an encoded blob.
func aiCredentialFree(t *testing.T, what string, payload any, renderedText ...string) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal %s: %v", what, err)
	}
	text := string(raw)
	if strings.Contains(text, aiPlantedKey) {
		t.Errorf("%s quotes the endpoint key: %s", what, text)
	}
	if strings.Contains(strings.ToLower(text), "apikey") {
		t.Errorf("%s has a field that could carry the endpoint key: %s", what, text)
	}
	for _, part := range renderedText {
		if aiLongBase64Run.MatchString(part) {
			t.Errorf("%s carries an encoded blob the panel cannot render: %q", what, part)
		}
	}
}

// aiBrokenVaultText is what a vault that failed to open reports. None of it is something the user
// can act on, and a chat failure reaches the frontend twice - as the error this RPC returns and as
// the detail of an error event - so both paths have to be mapped.
const aiBrokenVaultText = "read vault snapshot: age open failed at offset 4096"

func TestAISendMessageRefusesAVaultThatCannotBeReadWithoutInternals(t *testing.T) {
	leaky := newAIHarnessWithBrokenVault(t, errors.New(aiBrokenVaultText))
	err := leaky.api.AISendMessage("chat-1", "", "list my files", "")
	if err == nil {
		t.Fatal("an unreadable vault must refuse an AI send")
	}
	for _, internal := range []string{"age open failed", "vault snapshot", "offset"} {
		if strings.Contains(err.Error(), internal) {
			t.Errorf("the refusal leaks %q: %q", internal, err.Error())
		}
	}

	line := aiChatErrorLine(leaky)
	if line == "" {
		t.Fatal("a failed send has to say so in the chat as well as in its return value")
	}
	if strings.Contains(line, aiBrokenVaultText) {
		t.Errorf("the chat line quotes the vault's failure: %q", line)
	}
	if line != err.Error() {
		t.Errorf("the chat line and the call's error disagree about what failed: %q vs %q", line, err.Error())
	}
}

func newAIHarnessWithBrokenVault(t *testing.T, getErr error) *aiHarness {
	t.Helper()
	vault := aiBrokenVault{getErr: getErr}
	settings := usecase.NewSettingsService(vault, nil, nil)
	confirm := &usecase.AIConfirmPrompts{}
	api := &AppAPI{settingsSvc: settings, aiConfirm: confirm}
	api.aiChat = usecase.NewAIChatService(usecase.AIChatServiceConfig{
		Broker:    usecase.NewAIBroker(usecase.AIBrokerConfig{Settings: settings, Confirm: confirm, ConfirmUI: api.AIConfirmUI()}),
		Settings:  settings,
		NewClient: aiNoClient,
		Emit:      api.EmitAIChat,
	})
	h := &aiHarness{api: api}
	h.captureEvents()
	return h
}

// aiChatErrorLine returns the detail of the last error event the chat panel was handed, which is
// the half of a failure that travels as an event rather than as a return value.
func aiChatErrorLine(h *aiHarness) string {
	line := ""
	for _, payload := range h.ofName(EventAIChat) {
		if ev := payload.(AIChatEventDTO); ev.Kind == domain.AIEventError {
			line = ev.Detail
		}
	}
	return line
}

func TestAISendMessageRefusesALockedVaultAndPointsAtTheUnlock(t *testing.T) {
	h := newAIHarnessWithBrokenVault(t, domain.ErrVaultLocked)
	err := h.api.AISendMessage("chat-1", "", "list my files", "")
	if err == nil {
		t.Fatal("a locked vault must refuse an AI send")
	}
	if !strings.Contains(err.Error(), "AI operations unavailable") || !strings.Contains(err.Error(), "unlock") {
		t.Errorf("the refusal must point at the unlock, got %q", err.Error())
	}
	if line := aiChatErrorLine(h); line != err.Error() {
		t.Errorf("the chat says %q while the call says %q about the same send", line, err.Error())
	}
}

// A policy that is on but has no credential fails underneath a wrapper the use case adds for the
// log. The chat line has to still name the missing key: a wrapped cause the door cannot see
// through would leave the panel saying only that something failed, which sends the user to the
// wrong setting.
func TestAISendMessageWithoutAnAPIKeySaysSoInBothChannels(t *testing.T) {
	vault := aiVaultWithAI()
	vault.data.AIKey = nil
	h := newAIHarness(t, vault, aiNoClient)

	err := h.api.AISendMessage("chat-3", "", "hello", "")
	if err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("a configured AI with no key must report the missing key, got %v", err)
	}
	if line := aiChatErrorLine(h); line != err.Error() {
		t.Errorf("the chat says %q while the call says %q about the same send", line, err.Error())
	}
}

func TestAISendMessageRefusesAnEmptyMessageBeforeAnyProviderCall(t *testing.T) {
	h := newAIHarness(t, aiVaultWithAI(), aiNoClient)
	if err := h.api.AISendMessage("chat-1", "", "   ", ""); err == nil {
		t.Error("an empty message must be refused")
	}
	if err := h.api.AISendMessage("", "", "hello", ""); err == nil {
		t.Error("a send without a chat id must be refused")
	}
}

func TestAISendMessageRefusesASecondMessageOnOneChat(t *testing.T) {
	client := &aiStubClient{entered: make(chan struct{}), release: make(chan struct{})}
	h := newAIHarness(t, aiVaultWithAI(), func(string) (domain.AIClient, error) { return client, nil })

	first := make(chan error, 1)
	go func() { first <- h.api.AISendMessage("chat-1", "", "first message", "") }()

	select {
	case <-client.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the model call never started, so the chat was never busy")
	}

	second := h.api.AISendMessage("chat-1", "", "second message", "")
	if second == nil {
		t.Error("a second send on a busy chat must be refused")
	} else if !strings.Contains(second.Error(), "still working") {
		t.Errorf("a busy chat needs its own message, not the generic failure: %q", second.Error())
	}

	h.api.AICancelChat("chat-1")
	close(client.release)
	select {
	case err := <-first:
		if err != nil && !strings.Contains(err.Error(), "cancelled") {
			t.Errorf("a cancelled send reports the cancellation, got %q", err.Error())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the cancelled send never returned")
	}
}

func TestAICancelChatRefusesAnEmptyChatID(t *testing.T) {
	h := newAIHarness(t, aiVaultWithAI(), aiNoClient)
	if err := h.api.AICancelChat(""); err == nil {
		t.Error("cancel needs a chat id to name the send it stops")
	}
}

// ask raises a real confirmation for ownerSession and reports its request id once the dialog has
// been shown, mirroring how the broker blocks on the user's answer.
func (h *aiHarness) ask(t *testing.T, ownerSession string) (string, <-chan bool) {
	t.Helper()
	answered := make(chan bool, 1)
	go func() {
		allow, err := h.api.aiConfirm.Ask(context.Background(), usecase.AIConfirmQuestion{
			Origin: domain.AIDoorChat, Tool: "exec", ArgsText: "rm -rf /", SessionID: ownerSession,
		}, h.api.AIConfirmUI())
		answered <- err == nil && allow
	}()
	deadline := time.After(5 * time.Second)
	for {
		for _, payload := range h.ofName(EventAIConfirmRequired) {
			dto, ok := payload.(AIConfirmQuestionDTO)
			if ok && dto.SessionID == ownerSession {
				return dto.RequestID, answered
			}
		}
		select {
		case <-deadline:
			t.Fatal("the confirmation dialog was never shown")
			return "", nil
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// Every AI handler has to answer on its own when the feature was never wired - composeAI can be
// skipped by a build, and a handler that dereferences the nil service instead takes the window down
// with it.
func TestAIHandlersRefuseWhenTheFeatureIsNotWired(t *testing.T) {
	api := &AppAPI{}
	calls := []struct {
		what string
		err  error
	}{
		{"AISendMessage", api.AISendMessage("chat-1", "session-1", "hello", "")},
		{"AICancelChat", api.AICancelChat("chat-1")},
		{"AIResolveConfirm", api.AIResolveConfirm("session-1", "ai-request", true)},
		{"SaveAISettings", api.SaveAISettings(AISettingsDTO{Enabled: true}, "")},
		{"SetAIKey", api.SetAIKey("a key")},
	}
	for _, call := range calls {
		if call.err == nil {
			t.Errorf("%s reported success with no services wired", call.what)
			continue
		}
		// A user-safe sentence, not a nil-dereference trace: unwiring is a build state the user
		// cannot debug, and the log is where the reason belongs.
		if strings.Contains(call.err.Error(), "nil pointer") || strings.Contains(call.err.Error(), "panic") {
			t.Errorf("%s leaked an internal failure: %q", call.what, call.err.Error())
		}
	}
	if history := api.AIChatHistory("chat-1"); len(history) != 0 {
		t.Errorf("an unwired chat has no transcript, got %d messages", len(history))
	}
}

func TestAIResolveConfirmRefusesARequestThatIsNotOpen(t *testing.T) {
	h := newAIHarness(t, aiVaultWithAI(), aiNoClient)
	err := h.api.AIResolveConfirm("session-1", "ai-not-a-pending-request", true)
	if err == nil {
		t.Fatal("an answer for nothing must be refused")
	}
	if !strings.Contains(err.Error(), "no AI confirmation is waiting") {
		t.Errorf("expected the no-pending-confirmation message, got %q", err.Error())
	}
}

func TestAIResolveConfirmRefusesAnotherSessionsAnswer(t *testing.T) {
	h := newAIHarness(t, aiVaultWithAI(), aiNoClient)
	requestID, answered := h.ask(t, "session-owner")

	if err := h.api.AIResolveConfirm("session-other", requestID, true); err == nil {
		t.Error("a session that was never asked must not be able to answer")
	}
	if err := h.api.AIResolveConfirm("session-owner", requestID, true); err != nil {
		t.Fatalf("the asked session could not answer its own prompt: %v", err)
	}
	select {
	case allow := <-answered:
		if !allow {
			t.Error("the broker call waiting on the prompt never got the approval")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting broker call never resumed")
	}
}

func TestAIConfirmEventsNameThePromptTheyBelongTo(t *testing.T) {
	h := newAIHarness(t, aiVaultWithAI(), aiNoClient)
	requestID, answered := h.ask(t, "session-owner")
	if err := h.api.AIResolveConfirm("session-owner", requestID, false); err != nil {
		t.Fatalf("refusing the prompt failed: %v", err)
	}
	select {
	case allow := <-answered:
		if allow {
			t.Error("a refusal reached the broker as approval")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting broker call never resumed")
	}

	shown := h.ofName(EventAIConfirmRequired)
	if len(shown) != 1 {
		t.Fatalf("expected one dialog event, got %d", len(shown))
	}
	dto, ok := shown[0].(AIConfirmQuestionDTO)
	if !ok {
		t.Fatalf("the dialog payload is %T, want AIConfirmQuestionDTO", shown[0])
	}
	if dto.RequestID != requestID || dto.Tool != "exec" || dto.ArgsText != "rm -rf /" {
		t.Errorf("the dialog cannot be answered through its own event: %+v", dto)
	}
	aiCredentialFree(t, "the confirmation event", shown[0], dto.ArgsText, dto.Tool, dto.TargetLabel)

	closed := h.ofName(EventAIConfirmClosed)
	if len(closed) != 1 {
		t.Fatalf("every shown dialog has to be withdrawn, got %d closed events", len(closed))
	}
}

func TestAIChatEventsStreamToTheFrontendWithoutCredentialMaterial(t *testing.T) {
	client := &aiStubClient{result: domain.AITurnResult{Text: "nothing to report"}}
	h := newAIHarness(t, aiVaultWithAI(), func(string) (domain.AIClient, error) { return client, nil })

	if err := h.api.AISendMessage("chat-7", "session-7", "what is there?", ""); err != nil {
		t.Fatalf("the send failed: %v", err)
	}

	events := h.ofName(EventAIChat)
	if len(events) < 3 {
		t.Fatalf("expected start, answer and done events, got %d", len(events))
	}
	kinds := map[string]bool{}
	for _, ev := range events {
		dto, ok := ev.(AIChatEventDTO)
		if !ok {
			t.Fatalf("the chat payload is %T, want AIChatEventDTO", ev)
		}
		if dto.ChatID != "chat-7" {
			t.Errorf("an event arrived without the chat it belongs to: %+v", dto)
		}
		kinds[dto.Kind] = true
		rendered := []string{dto.Detail, dto.Tool}
		if dto.Message != nil {
			rendered = append(rendered, dto.Message.Content)
		}
		aiCredentialFree(t, "the chat event", ev, rendered...)
	}
	for _, want := range []string{domain.AIEventStart, domain.AIEventAnswer, domain.AIEventDone} {
		if !kinds[want] {
			t.Errorf("no %s event reached the chat panel", want)
		}
	}
}

func TestAIChatHistoryReturnsTheTranscriptAsDTOs(t *testing.T) {
	client := &aiStubClient{result: domain.AITurnResult{Text: "nothing to report"}}
	h := newAIHarness(t, aiVaultWithAI(), func(string) (domain.AIClient, error) { return client, nil })
	if err := h.api.AISendMessage("chat-8", "", "what is there?", ""); err != nil {
		t.Fatalf("the send failed: %v", err)
	}

	history := h.api.AIChatHistory("chat-8")
	if len(history) != 2 {
		t.Fatalf("transcript = %d messages, want the user turn and the answer: %+v", len(history), history)
	}
	if history[0].Role != "user" || history[0].Content != "what is there?" {
		t.Errorf("the user turn came back wrong: %+v", history[0])
	}
	if history[1].Role != "assistant" || history[1].Content != "nothing to report" {
		t.Errorf("the answer came back wrong: %+v", history[1])
	}
	history[0].Content = "mutated by the caller"
	if again := h.api.AIChatHistory("chat-8"); again[0].Content != "what is there?" {
		t.Error("the caller mutated the service's own transcript")
	}
	if len(h.api.AIChatHistory("chat-unknown")) != 0 {
		t.Error("an unknown chat has no transcript")
	}
}

func TestAISettingsDTOCarriesNoFieldThatCouldHoldTheKey(t *testing.T) {
	raw, err := json.Marshal(AISettingsDTO{Enabled: true, Dialect: "openai", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(raw)), "key") {
		t.Errorf("AISettingsDTO grew a field that could carry the endpoint key: %s", raw)
	}
}

func TestSaveAISettingsWritesOneAuditRowAboutThePolicy(t *testing.T) {
	vault := aiVaultWithAI()
	h := newAIHarness(t, vault, aiNoClient)

	if err := h.api.SaveAISettings(AISettingsDTO{
		Enabled: true, Dialect: domain.AIDialectOpenAI, Model: "answer-model",
		ConfirmationMode: domain.AIConfirmStrict, ChatScope: domain.AIChatScopeCurrent,
	}, ""); err != nil {
		t.Fatalf("tightening the AI policy must not need the master password: %v", err)
	}

	rows := h.audit.appended()
	if len(rows) != 1 {
		t.Fatalf("audit rows = %d, want the one ai.settings.save row: %+v", len(rows), rows)
	}
	if !strings.Contains(rows[0].Input, "ai.settings.save") {
		t.Errorf("the row does not name the operation: %q", rows[0].Input)
	}
	if !strings.Contains(rows[0].Input, domain.AIConfirmStrict) {
		t.Errorf("the row does not record the mode that was chosen: %q", rows[0].Input)
	}
	if vault.data.Settings.AI.Enabled == false {
		t.Error("the settings were not persisted")
	}
}

func TestSaveAISettingsThatLoosensThePolicyRefusesWithoutTheMasterPassword(t *testing.T) {
	vault := aiVaultWithAI()
	vault.data.Settings.AI.ConfirmationMode = domain.AIConfirmStrict
	h := newAIHarness(t, vault, aiNoClient)

	err := h.api.SaveAISettings(AISettingsDTO{
		Enabled: true, Dialect: domain.AIDialectOpenAI, Model: "answer-model",
		ConfirmationMode: domain.AIConfirmBypass, ChatScope: domain.AIChatScopeCurrent,
	}, "wrong password")
	if err == nil {
		t.Fatal("loosening the confirmation policy without re-authentication must be refused")
	}
	if !strings.Contains(err.Error(), "master password") {
		t.Errorf("the refusal must name what the user has to supply, got %q", err.Error())
	}
	if vault.data.Settings.AI.ConfirmationMode != domain.AIConfirmStrict {
		t.Error("a refused policy change still wrote the looser mode")
	}
}

func TestSetAIKeyRecordsTheChangeAndNeverTheKeyItself(t *testing.T) {
	vault := aiVaultWithAI()
	vault.data.AIKey = nil
	h := newAIHarness(t, vault, aiNoClient)

	const planted = "sk-super-secret-endpoint-value"
	if err := h.api.SetAIKey(planted); err != nil {
		t.Fatalf("SetAIKey failed: %v", err)
	}
	if string(vault.data.AIKey) != planted {
		t.Errorf("the key was not stored where it belongs, got %q", vault.data.AIKey)
	}

	rows := h.audit.appended()
	if len(rows) != 1 {
		t.Fatalf("audit rows = %d, want one ai.key.set row: %+v", len(rows), rows)
	}
	if !strings.Contains(rows[0].Input, "ai.key.set") {
		t.Errorf("the row does not name the operation: %q", rows[0].Input)
	}
	if strings.Contains(rows[0].Input, planted) {
		t.Errorf("the audit row quotes the endpoint key: %q", rows[0].Input)
	}
}

func TestSetAIKeyClearingIsRecordedAsAClear(t *testing.T) {
	vault := aiVaultWithAI()
	h := newAIHarness(t, vault, aiNoClient)
	if err := h.api.SetAIKey(""); err != nil {
		t.Fatalf("clearing the key failed: %v", err)
	}
	if len(vault.data.AIKey) != 0 {
		t.Error("an empty key must delete the stored credential")
	}
	rows := h.audit.appended()
	if len(rows) != 1 || !strings.Contains(rows[0].Input, "cleared") {
		t.Errorf("the audit row must say the credential was cleared: %+v", rows)
	}
}

// aiStubBridge stands in for the composition root's pairing controller, recording how often the
// handlers reach it. The controller itself is a wiring object over sockets and files; what this
// package owes a test is that the handlers route pairing calls to it, keep the audit row free of
// the token, and resync the listener after the section that gates it was saved.
type aiStubBridge struct {
	rotations int
	syncs     int
	token     string
}

func (b *aiStubBridge) Pairing() usecase.AIMCPPairingInfo {
	return usecase.AIMCPPairingInfo{EndpointFile: "/vault/ai/mcp-endpoint.json", Token: b.token, Snippet: `{"mcpServers":{}}`}
}

func (b *aiStubBridge) RotateToken() error {
	b.rotations++
	b.token = "rotated-pairing-secret"
	return nil
}

func (b *aiStubBridge) SyncFromSettings() error {
	b.syncs++
	return nil
}

func (b *aiStubBridge) Stop() {}

func TestAIRotatePairingTokenIsAuditedWithoutTheToken(t *testing.T) {
	h := newAIHarness(t, aiVaultWithAI(), aiNoClient)
	bridge := &aiStubBridge{token: "original-pairing-secret"}
	h.api.aiBridge = bridge

	if err := h.api.AIRotatePairingToken(); err != nil {
		t.Fatalf("rotate failed: %v", err)
	}
	if bridge.rotations != 1 {
		t.Errorf("rotations = %d, want the handler to reach the controller exactly once", bridge.rotations)
	}
	rows := h.audit.appended()
	if len(rows) != 1 || !strings.Contains(rows[0].Input, "ai.pairing.rotate") {
		t.Fatalf("the rotation must leave exactly one audit row: %+v", rows)
	}
	for _, row := range rows {
		if strings.Contains(row.Input, "rotated-pairing-secret") || strings.Contains(row.Input, "original-pairing-secret") {
			t.Errorf("the audit row quotes a pairing token: %q", row.Input)
		}
	}
}

func TestAIRotatePairingTokenAndAIGetPairingRefuseWithoutAWiredBridge(t *testing.T) {
	h := newAIHarness(t, aiVaultWithAI(), aiNoClient)
	if err := h.api.AIRotatePairingToken(); !errors.Is(err, errAIUnavailable) {
		t.Errorf("rotate with no bridge = %v, want the unavailable sentence", err)
	}
	if _, err := h.api.AIGetPairing(); !errors.Is(err, errAIUnavailable) {
		t.Errorf("get pairing with no bridge = %v, want the unavailable sentence", err)
	}
}

// The pairing view is read from the settings and the controller, not from what the dialog last
// sent: a stale dialog must not be able to make the block claim pairing is live when the saved
// section says it is off.
func TestAIGetPairingReflectsTheSavedSection(t *testing.T) {
	h := newAIHarness(t, aiVaultWithAI(), aiNoClient)
	bridge := &aiStubBridge{token: "a-pairing-token"}
	h.api.aiBridge = bridge

	dto, err := h.api.AIGetPairing()
	if err != nil {
		t.Fatalf("get pairing failed: %v", err)
	}
	if dto.McpRootEnabled {
		t.Error("mcpRootEnabled must mirror the stored setting, which is off here")
	}
	if dto.Token != "a-pairing-token" || dto.EndpointFile == "" || dto.Snippet == "" {
		t.Errorf("pairing view = %+v, want the controller's endpoint data passed through", dto)
	}

	vault := aiVaultWithAI()
	vault.data.Settings.AI.MCPRootEnabled = true
	h2 := newAIHarness(t, vault, aiNoClient)
	h2.api.aiBridge = bridge
	dto, err = h2.api.AIGetPairing()
	if err != nil {
		t.Fatal(err)
	}
	if !dto.McpRootEnabled {
		t.Error("mcpRootEnabled must follow the stored setting once it is on")
	}
}

// Saving the AI section is the moment the listener must follow it - not the dialog, not the
// controller guessing from a different code path.
func TestSaveAISettingsResyncsThePairingListener(t *testing.T) {
	h := newAIHarness(t, aiVaultWithAI(), aiNoClient)
	bridge := &aiStubBridge{}
	h.api.aiBridge = bridge

	saved := AISettingsDTO{
		Enabled: true, Dialect: domain.AIDialectOpenAI, Model: "answer-model",
		ConfirmationMode: domain.AIConfirmBypass,
	}
	if err := h.api.SaveAISettings(saved, ""); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	if bridge.syncs != 1 {
		t.Errorf("bridge syncs = %d, want one after a successful AI settings save", bridge.syncs)
	}
}

// aiPanicClient stands in for an adapter that dies on the wire. A provider payload that takes
// the call's goroutine down is the realistic case, and what the handler owes the panel in that
// case is both endings of a failed send: a settled RPC and a closing event. Wails' own panic
// recovery completes neither (it answers the frontend with an empty callback the webview runtime
// throws on before finishing the pending promise), so a panicked send would leave the panel
// showing a turn that already died - busy forever, Stop unable to clear it.
type aiPanicClient struct{}

func (aiPanicClient) Turn(_ context.Context, _ domain.AITurnRequest) (domain.AITurnResult, error) {
	panic("provider adapter exploded")
}

func TestAISendMessageTurnsAProviderPanicIntoASettledFailure(t *testing.T) {
	h := newAIHarness(t, aiVaultWithAI(), func(string) (domain.AIClient, error) { return aiPanicClient{}, nil })

	err := h.api.AISendMessage("chat-panic", "", "hello", "")
	if !errors.Is(err, errAIOperation) {
		t.Errorf("AISendMessage error = %v, want the generic failure sentence after a panic", err)
	}
	if line := aiChatErrorLine(h); line == "" {
		t.Error("no error event reached the panel; its turn would run forever")
	}

	// The dead send must release its slot: a second message may fail again, but it must not
	// be refused as one the user caused with "this chat is still working".
	if err2 := h.api.AISendMessage("chat-panic", "", "again", ""); errors.Is(err2, usecase.ErrAIChatBusy) {
		t.Errorf("chat still busy after the panic: %v", err2)
	}
}

// aiToolLoopClient keeps asking for a tool that the service answers without touching any
// broker port, so the send runs to the turn limit without needing a session.
type aiToolLoopClient struct{}

func (aiToolLoopClient) Turn(_ context.Context, _ domain.AITurnRequest) (domain.AITurnResult, error) {
	return domain.AITurnResult{
		Text:  "one more step",
		Calls: []domain.AIToolCall{{ID: "call-1", Name: "no-such-tool", ArgsJSON: "{}"}},
	}, nil
}

// The cap is a stop the user can argue with ("continue"), not a crash. A generic "the AI
// operation failed" over a turn limit reads as a broken application and sends the user to
// restart it, which is exactly the wrong next action.
func TestTurnLimitReachesThePanelAsItsOwnSentence(t *testing.T) {
	h := newAIHarness(t, aiVaultWithAI(), func(string) (domain.AIClient, error) { return aiToolLoopClient{}, nil })

	err := h.api.AISendMessage("chat-limit", "", "loop forever", "")
	if err == nil || err.Error() != errAITurnLimitUI.Error() {
		t.Errorf("AISendMessage error = %v, want the turn-limit sentence", err)
	}
	if line := aiChatErrorLine(h); line != errAITurnLimitUI.Error() {
		t.Errorf("error event detail = %q, want the same turn-limit sentence the RPC returns", line)
	}
}
