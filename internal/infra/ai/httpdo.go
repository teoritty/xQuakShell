package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"xquakshell/internal/domain"
	"xquakshell/internal/pkg/httpsafe"
)

const (
	// requestTimeout bounds the phases of a connection whose cost is a hung socket: dial, TLS
	// handshake, and the wait for response headers. It deliberately does not bound the response
	// body - a streamed answer is a body that stays open for as long as the model keeps talking,
	// and a whole-request clock would cut the longest legitimate turn. The stream is bounded by
	// the caller's per-turn context and by the byte caps below.
	requestTimeout = 30 * time.Second

	// maxResponseBytes bounds how much of one answer the process will hold: a whole MiB of prose is
	// already far past what any model emits in a turn, so anything longer is a broken or hostile
	// endpoint rather than a long reply.
	maxResponseBytes = 1 << 20

	// maxSSELineBytes bounds a single event-stream line. One oversized line is enough to exhaust
	// memory, so the per-line cap is what makes streaming as safe as the capped whole-body read.
	maxSSELineBytes = 1 << 20

	// emptyArgs is what a call with no arguments carries on the port. Both dialects can legitimately
	// send a call with an empty argument object, and the broker parses ArgsJSON as JSON, so an empty
	// string would read as a parse failure rather than as "no arguments".
	emptyArgs = "{}"
)

// ErrProviderStatus is the sentinel behind every non-200 answer. Callers that only need to know
// that the provider refused can match this; callers that must tell a rejected credential from a
// rate limit match ErrStatus.
var ErrProviderStatus = errors.New("AI provider rejected the request")

// ErrResponseTooLarge reports a provider that sent more than this package will hold.
var ErrResponseTooLarge = errors.New("AI provider response exceeded the size limit")

// ErrStatus carries the HTTP status the provider answered with. It matches ErrProviderStatus so
// both questions have an answer, and it is the only thing said about a refused request: the status
// line is safe to surface, the response body is not.
type ErrStatus int

func (e ErrStatus) Error() string {
	return fmt.Sprintf("%s: HTTP %d", ErrProviderStatus.Error(), int(e))
}

func (e ErrStatus) Is(target error) bool { return target == ErrProviderStatus }

// transport is the HTTP machinery shared by both dialects.
type transport struct {
	httpClient *http.Client
}

func newTransport() *transport {
	dialer := &net.Dialer{Timeout: requestTimeout, KeepAlive: 30 * time.Second}
	return &transport{httpClient: &http.Client{
		// No http.Client.Timeout: that clock runs over the response body as well, which for a
		// streaming chat turn is the whole generation. The deadlines below bound only the
		// phases where silence means a dead connection.
		Transport: &http.Transport{
			DialContext:           dialer.DialContext,
			TLSHandshakeTimeout:   requestTimeout,
			ResponseHeaderTimeout: requestTimeout,
			ExpectContinueTimeout: 5 * time.Second,
			IdleConnTimeout:       90 * time.Second,
			ForceAttemptHTTP2:     true,
		},
		// The base URL is user-supplied and the key rides in a header to it. A redirect that
		// leaves TLS would hand that key to the new host in clear text, so the AI transport
		// applies the same rule the forge clients do instead of trusting http.DefaultCheckRedirect.
		CheckRedirect: httpsafe.RefuseTransportDowngrade,
	}}
}

// newRequest marshals payload and binds ctx to the call, so cancelling a turn cancels the request
// in flight rather than abandoning a connection the provider keeps generating against.
func (t *transport) newRequest(ctx context.Context, endpoint string, payload any, header http.Header) (*http.Request, error) {
	if !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
		return nil, fmt.Errorf("AI endpoint %q is not an http(s) URL", endpoint)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode AI request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build AI request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for name, values := range header {
		req.Header[name] = values
	}
	return req, nil
}

// maxErrorEnvelopeBytes bounds the one classified read of a 400 body. Error envelopes are
// small; the cap exists so a hostile endpoint cannot make the classification read expensive.
const maxErrorEnvelopeBytes = 1 << 16

// send performs the request and returns a body only when the provider answered with something
// this package can parse. Any 2xx counts, because the OpenAI-compatible endpoints this dialect is
// aimed at are as often a third-party gateway as api.openai.com. A refused request's body reaches
// the caller not at all: some gateways echo the request in the error, and this request carries
// the credential. The single exception is sendClassified's bounded 400 read, whose bytes are
// parsed for two field names and discarded - nothing that read returns can carry them.
func (t *transport) send(req *http.Request) (*http.Response, error) {
	resp, _, err := t.sendClassified(req, false, false)
	return resp, err
}

// sendClassified is the turn entry point: same rules as send, plus one bounded read of a 400
// body to learn which request knob the provider refused - sentThinking and raisedCap say which
// knobs this request actually carried, so an absent knob is never blamed. The returned name is
// all the body contributes; the body itself never travels further than this call.
func (t *transport) sendClassified(req *http.Request, sentThinking, raisedCap bool) (*http.Response, string, error) {
	// The taint analysis sees the bounded 400 classification read below and
	// paints this function's dataflow with network bytes, but nothing that
	// read produced can reach a URL: the endpoint is one of two fixed paths
	// joined to the operator-configured base URL, the scheme is checked in
	// newRequest, and a redirect leaving TLS is refused outright. Pointing
	// one's own desktop client at one's own gateway is a product feature,
	// not a privilege boundary.
	resp, err := t.httpClient.Do(req) // #nosec G704
	if err != nil {
		return nil, "", fmt.Errorf("AI request failed: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		names := ""
		if resp.StatusCode == http.StatusBadRequest {
			if body, rerr := readCapped(resp.Body, maxErrorEnvelopeBytes); rerr == nil {
				names = rejectedFeature(body, sentThinking, raisedCap)
			}
		}
		return nil, names, ErrStatus(resp.StatusCode)
	}
	return resp, "", nil
}

// rejectedFeature reports which of the knobs the caller sent a 400 error envelope names -
// "thinking", "max_tokens", or "" when it blames something the caller does not control. Only the
// envelope's type and message fields are read, and the message's text is matched and dropped,
// never returned: an error envelope from a gateway can quote the request, and the request holds
// the key.
func rejectedFeature(body []byte, sentThinking, raisedCap bool) string {
	var envelope struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return ""
	}
	if !strings.Contains(envelope.Error.Type, "invalid_request") {
		return ""
	}
	switch {
	case sentThinking && strings.Contains(envelope.Error.Message, "thinking"):
		return "thinking"
	case raisedCap && strings.Contains(envelope.Error.Message, "max_tokens"):
		return "max_tokens"
	}
	return ""
}

// readCapped reads limit+1 bytes so an endpoint that keeps sending is detected instead of read to
// exhaustion; the extra byte is the only thing a size violation is allowed to cost.
func readCapped(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read AI response: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: body larger than %d bytes", ErrResponseTooLarge, limit)
	}
	return data, nil
}

var (
	sseDataPrefix = []byte("data:")
	sseDoneMarker = []byte("[DONE]")
)

// scanSSE walks one Server-Sent Events body and hands every data payload to onData. The `event:`
// lines are skipped on purpose: both dialects name the event inside its own payload, so parsing
// the payload once is enough and reading the name twice only adds a way for the two to disagree.
//
// ctx is checked before every line so a cancellation is noticed at once instead of when the provider
// happens to send its next event or close the stream: OnDelta is the caller's own sink, and
// handing it another delta after the caller cancelled is use-after-cancel in whatever is drawing the
// answer. The check after the loop covers the narrow window where the stream reaches EOF while the
// cancellation is already in flight, which would otherwise report a cancelled turn as a finished one.
func scanSSE(ctx context.Context, body io.Reader, onData func([]byte) error) error {
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 8*1024), maxSSELineBytes)
	for sc.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := bytes.TrimSpace(sc.Bytes())
		if !bytes.HasPrefix(line, sseDataPrefix) {
			continue
		}
		payload := bytes.TrimSpace(line[len(sseDataPrefix):])
		if bytes.Equal(payload, sseDoneMarker) {
			return nil
		}
		if len(payload) == 0 {
			continue
		}
		if err := onData(payload); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return fmt.Errorf("%w: event line larger than %d bytes", ErrResponseTooLarge, maxSSELineBytes)
		}
		return err
	}
	return nil
}

// callFragment is one tool call as a streaming response delivers it: the identity in the first
// fragment for that index, the arguments split over the fragments after it.
type callFragment struct {
	id   string
	name string
	args strings.Builder
}

// callFragments reassembles the tool calls a streaming response spreads across chunks, keyed by the
// index the provider assigns them. Arrival order is kept so the broker runs the calls in the order
// the model asked for rather than in map order.
type callFragments struct {
	order []int
	byIdx map[int]*callFragment
}

func newCallFragments() *callFragments {
	return &callFragments{byIdx: make(map[int]*callFragment)}
}

// note records what a fragment says about the call at index. Both dialects send the id and name
// exactly once, so an empty one here means "nothing new", not "clear it".
func (f *callFragments) note(index int, id, name string) {
	fr, ok := f.byIdx[index]
	if !ok {
		fr = &callFragment{}
		f.byIdx[index] = fr
		f.order = append(f.order, index)
	}
	if id != "" {
		fr.id = id
	}
	if name != "" {
		fr.name = name
	}
}

func (f *callFragments) appendArgs(index int, raw string) {
	if raw == "" {
		return
	}
	f.note(index, "", "")
	f.byIdx[index].args.WriteString(raw)
}

func (f *callFragments) argsLen() int {
	total := 0
	for _, fr := range f.byIdx {
		total += fr.args.Len()
	}
	return total
}

// calls returns the reassembled calls. A fragment with neither an id nor a name cannot be executed
// by anything, so it is dropped rather than handed up as a call the broker would fail on.
func (f *callFragments) calls() []domain.AIToolCall {
	if len(f.order) == 0 {
		return nil
	}
	out := make([]domain.AIToolCall, 0, len(f.order))
	for _, index := range f.order {
		fr := f.byIdx[index]
		if fr.id == "" && fr.name == "" {
			continue
		}
		out = append(out, domain.AIToolCall{
			ID:       fr.id,
			Name:     fr.name,
			ArgsJSON: argsOrEmpty(fr.args.String()),
		})
	}
	return out
}

// argsOrEmpty normalises the two ways a provider can say "this call takes no arguments": an empty
// string in the OpenAI dialect, an absent input object in the Anthropic one.
func argsOrEmpty(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return emptyArgs
	}
	return raw
}

// streamState is what a dialect accumulates while it reads its event stream.
type streamState struct {
	text strings.Builder
	// thinking accumulates displayable reasoning (an OpenAI-compatible
	// reasoning_content or an Anthropic thinking summary) apart from text:
	// folding it into Text would hand the model's own answer a paragraph it
	// never wrote, and the transcript renders the two as different rows.
	thinking  strings.Builder
	truncated bool
	calls     *callFragments
}

func newStreamState() *streamState {
	return &streamState{calls: newCallFragments()}
}

// checkSize applies the same budget to a stream that readCapped applies to a single body, checked
// after every event so a stream that never ends still stops. Reasoning counts toward the budget:
// it is output the provider wrote, and a runaway reasoner must hit the cap exactly like a runaway
// answer.
func (s *streamState) checkSize() error {
	if s.text.Len()+s.thinking.Len()+s.calls.argsLen() > maxResponseBytes {
		return fmt.Errorf("%w: streamed reply larger than %d bytes", ErrResponseTooLarge, maxResponseBytes)
	}
	return nil
}

func (s *streamState) result() domain.AITurnResult {
	res := domain.AITurnResult{Text: s.text.String(), Calls: s.calls.calls(), Truncated: s.truncated}
	if s.thinking.Len() > 0 {
		res.Thinking = []domain.AIThinkingBlock{{Type: "thinking", Text: s.thinking.String()}}
	}
	return res
}

// joinEndpoint appends a dialect's path to the base URL from settings. Trailing slashes are what
// everyone types into a settings field, and a doubled slash reaches the provider as a 404 that is
// painful to diagnose.
func joinEndpoint(baseURL, path string) string {
	return strings.TrimRight(baseURL, "/") + path
}
