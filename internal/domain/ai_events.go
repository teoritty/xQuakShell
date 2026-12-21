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
