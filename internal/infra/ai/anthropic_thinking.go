package ai

import (
	"encoding/json"
	"fmt"
	"strings"

	"xquakshell/internal/domain"
)

// This file carries the Anthropic side of thinking: the accumulator that reassembles thinking
// blocks from streamed events, and the delta dispatch that feeds it. It lives apart from the
// dialect core because the request/response plumbing there changes for reasons unrelated to
// thinking, and this half exists only to make reasoning visible and replayable.

// thinkingPartial accumulates one thinking block between content_block_start and its stop. The
// API assembles the final content block from exactly these pieces, so rebuilding it from them on
// stop produces the same object the non-streaming response would have carried.
type thinkingPartial struct {
	typ       string
	text      strings.Builder
	signature string
	raw       json.RawMessage
}

// thinkingBlocks reassembles the thinking blocks a stream spread across events, keyed by block
// index and kept in arrival order so replay matches the order the model produced them in.
type thinkingBlocks struct {
	order []int
	byIdx map[int]*thinkingPartial
}

func newThinkingBlocks() *thinkingBlocks {
	return &thinkingBlocks{byIdx: make(map[int]*thinkingPartial)}
}

func (t *thinkingBlocks) start(index int, typ string, raw json.RawMessage) {
	if _, ok := t.byIdx[index]; ok {
		return
	}
	t.byIdx[index] = &thinkingPartial{typ: typ, raw: raw}
	t.order = append(t.order, index)
}

func (t *thinkingBlocks) note(index int, text, signature string) {
	p, ok := t.byIdx[index]
	if !ok {
		return
	}
	if text != "" {
		p.text.WriteString(text)
	}
	if signature != "" {
		p.signature = signature
	}
}

// size reports the bytes accumulated across all blocks, so a runaway reasoner hits the same
// budget as a runaway answer even though its text lives in this accumulator rather than the
// streamState one the budget normally counts.
func (t *thinkingBlocks) size() int {
	total := 0
	for _, p := range t.byIdx {
		total += p.text.Len()
	}
	return total
}

// blocks renders every started block, finalizing the raw object for the ones the stream assembled
// from deltas. A stream cut off before a block's stop event still yields what arrived: replaying a
// truncated thinking block fails the provider's signature check rather than corrupting anything,
// and the same truncation already fails the turn through the cancelled context.
func (t *thinkingBlocks) blocks() ([]domain.AIThinkingBlock, error) {
	if len(t.order) == 0 {
		return nil, nil
	}
	out := make([]domain.AIThinkingBlock, 0, len(t.order))
	for _, index := range t.order {
		p := t.byIdx[index]
		raw := p.raw
		if len(raw) == 0 {
			encoded, err := json.Marshal(antBlock{Type: p.typ, Thinking: p.text.String(), Signature: p.signature})
			if err != nil {
				return nil, fmt.Errorf("encode thinking block: %w", err)
			}
			raw = encoded
		}
		out = append(out, domain.AIThinkingBlock{
			Type:      p.typ,
			Text:      p.text.String(),
			Signature: p.signature,
			Raw:       raw,
		})
	}
	return out, nil
}

// absorbDelta dispatches one content_block_delta to the accumulator that owns its kind.
func absorbDelta(state *streamState, thinking *thinkingBlocks, event antEvent, onDelta, onThinking func(string)) {
	switch event.Delta.Type {
	case "text_delta":
		if event.Delta.Text != "" {
			state.text.WriteString(event.Delta.Text)
			if onDelta != nil {
				onDelta(event.Delta.Text)
			}
		}
	case "thinking_delta":
		thinking.note(event.Index, event.Delta.Thinking, "")
		if event.Delta.Thinking != "" && onThinking != nil {
			onThinking(event.Delta.Thinking)
		}
	case "signature_delta":
		thinking.note(event.Index, "", event.Delta.Signature)
	case "input_json_delta":
		state.calls.appendArgs(event.Index, event.Delta.PartialJSON)
	}
}
