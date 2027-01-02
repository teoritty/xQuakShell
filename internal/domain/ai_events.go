package domain

// AIEvent is one visible step of an agent loop, streamed while a chat send runs so the user
// watches tools being decided and executed instead of waiting on one long silent call. The kinds
// form a closed set, named by the constants below: a door rendering these cannot invent a step the
// loop does not produce, and the loop cannot rename a step out from under the renderer.
//
// Detail carries a short human-readable trace - tool arguments, a bounded result summary, a
// refusal reason - and never anything credential-shaped. Message is set only on events that add a
// turn to the conversation, so a renderer that shows the transcript needs no second source.
const (
	AIEventStart     = "start"
	AIEventToolStart = "toolStart"
	AIEventToolDone  = "toolDone"
	AIEventAnswer    = "answer"
	AIEventDone      = "done"
	AIEventError     = "error"
	// AIEventThinking and AIEventAnswerDraft stream work in progress for one
	// model call. Their Detail carries the full text accumulated so far, not
	// a fragment: EventsEmit is fire-and-forget, so a delta-based renderer
	// would corrupt its row on a dropped event, while a replace-based one
	// converges to the right text however many events it missed. The final
	// answer event finalizes a draft; neither of these adds a turn.
	AIEventThinking    = "thinking"
	AIEventAnswerDraft = "answerDraft"
	// AIEventTruncated marks an answer that ended on the provider's output
	// limit. It is deliberately not an error: the turn completed as far as it
	// could, and the renderer's job is to say the text is cut, not that it
	// failed.
	AIEventTruncated = "truncated"
)

// AIEvent names the chat it belongs to because several chat doors can be open at once; an event
// without its chat id would land in whichever panel happened to be listening.
type AIEvent struct {
	ChatID  string
	Kind    string
	Tool    string
	Detail  string
	Message *AIMessage
}
