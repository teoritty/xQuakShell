package usecase

import (
	"strings"
	"time"

	"xquakshell/internal/domain"
)

// aiDraftMinGap is how often one model call's live row may update. Provider tokens arrive far
// faster than a panel repaints, and every event crosses a fire-and-forget bridge: an event per
// token lets the UI's queue outrun its rendering. 200 ms keeps the row visibly alive while
// cutting events per call by roughly an order of magnitude.
const aiDraftMinGap = 200 * time.Millisecond

// aiThinkingDetailLimit bounds what one thinking event carries. The transport already caps the
// whole reply at a MiB, but a provider's reasoning summary runs to its own cap, and a thinking
// row of that size has no rendered form worth putting on the wire. The answer draft is not
// capped: the finished answer event already carries the full text, and the live row must not
// cut a sentence the model went on to finish.
const aiThinkingDetailLimit = 24000

// streamSink turns one model call's streaming callbacks into events. It must be created per
// call: the live thinking and draft rows describe what this call has done, and an accumulator
// carried over from a previous call paints the old reasoning back over the new row.
//
// The callbacks run one at a time on the goroutine driving Turn - dialect adapters invoke them
// as they read their own stream - and flush only runs after Turn returns, so no locking is
// needed.
type streamSink struct {
	chatID string
	emit   func(domain.AIEvent)
	now    func() time.Time

	think strings.Builder
	draft strings.Builder

	// sent* is the Detail last emitted for that kind. An unchanged accumulator emits nothing,
	// and flush compares against it, which is what guarantees the last chunk - possibly the
	// only thing throttle held back - still reaches the renderer.
	sentThinking string
	sentAnswer   string
	// next* is the earliest time the next coalesced event for that kind may go out.
	nextThinking time.Time
	nextAnswer   time.Time
}

// newStreamSink binds one call's accumulators to the service's event sink. now is injectable
// so the throttle is testable at a frozen clock instead of waiting out real windows (§5.6).
func newStreamSink(chatID string, emit func(domain.AIEvent), now func() time.Time) *streamSink {
	return &streamSink{chatID: chatID, emit: emit, now: now}
}

// thinking folds one reasoning fragment into the call's thinking row.
func (s *streamSink) thinking(text string) {
	if text == "" {
		return
	}
	s.think.WriteString(text)
	s.publish(domain.AIEventThinking, s.think.String(), &s.sentThinking, &s.nextThinking)
}

// delta folds one answer fragment into the call's draft row.
func (s *streamSink) delta(text string) {
	if text == "" {
		return
	}
	s.draft.WriteString(text)
	s.publish(domain.AIEventAnswerDraft, s.draft.String(), &s.sentAnswer, &s.nextAnswer)
}

// publish emits the whole text accumulated so far, never the fragment: the bridge is
// fire-and-forget, so a replace-based renderer converges to the right text however many events
// it misses (domain.AIEventThinking). Fragments inside the throttle window are coalesced, and
// flush at the end of the call delivers what coalescing held back.
func (s *streamSink) publish(kind, text string, sent *string, next *time.Time) {
	now := s.now()
	if *sent != "" && now.Before(*next) {
		return
	}
	*sent = text
	*next = now.Add(aiDraftMinGap)
	s.emit(domain.AIEvent{ChatID: s.chatID, Kind: kind, Detail: detailForKind(kind, text)})
}

// flush delivers accumulated text that throttling held back. It runs after every Turn return,
// including the error path, so a cancelled or failed call still shows the reasoning it managed
// to stream instead of losing it between the last visible event and the terminal one.
func (s *streamSink) flush() {
	if t := s.think.String(); t != "" && t != s.sentThinking {
		s.emit(domain.AIEvent{ChatID: s.chatID, Kind: domain.AIEventThinking, Detail: capThinkingDetail(t)})
	}
	if t := s.draft.String(); t != "" && t != s.sentAnswer {
		s.emit(domain.AIEvent{ChatID: s.chatID, Kind: domain.AIEventAnswerDraft, Detail: t})
	}
}

// detailForKind caps thinking only: an answer row has to render the whole text the model wrote,
// while a provider's summary of its reasoning can run past anything a chat line displays.
func detailForKind(kind, text string) string {
	if kind != domain.AIEventThinking {
		return text
	}
	return capThinkingDetail(text)
}

func capThinkingDetail(text string) string {
	return cutRunes(text, aiThinkingDetailLimit)
}

// cutRunes truncates on a rune boundary so a cut cannot split a UTF-8 sequence and hand the
// renderer a replacement character where a multibyte character was.
func cutRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}
