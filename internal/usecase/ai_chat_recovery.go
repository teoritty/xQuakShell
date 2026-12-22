package usecase

import (
	"encoding/json"
	"fmt"
	"strings"

	"xquakshell/internal/domain"
)

// aiMaxRecoveryNudges caps how many failing tool batches one send answers with a forced retry
// instruction instead of the model's give-up prose. The loop already feeds every failure back to
// the model (runExec keeps the exit code and output for exactly that) and the system prompt asks
// for recovery - but a prompt is advice, and models kept answering a failed command with a
// resignation. The nudge is the mechanical half of the contract: the request that follows a
// failing batch carries the instruction outright. It is bounded per send because past two ignored
// instructions another re-ask is a billed call that changes nothing.
const aiMaxRecoveryNudges = 2

// aiToolFailure names the failure one tool result reports, or "" when the call succeeded. Two
// shapes count: the {"error": ...} payload every dispatch failure carries, and a command that ran
// and exited non-zero - the exec tool answers a failed command with its exit code and output
// rather than an error, because retrying blind is worse than reading the output. The two user
// refusals are excluded by contract: a refusal is the user's decision, relayed and never worked
// around. A policy refusal (a path outside the root, a disabled switch) is not excluded - those
// failures are exactly the ones a corrected call can fix.
func aiToolFailure(call domain.AIToolCall, result string) string {
	var payload struct {
		Error    string `json:"error"`
		ExitCode *int   `json:"exitCode"`
		Output   string `json:"output"`
	}
	if err := json.Unmarshal([]byte(result), &payload); err != nil {
		return ""
	}
	if payload.Error != "" {
		if aiToolRefused(payload.Error) {
			return ""
		}
		return fmt.Sprintf("%s: %s", call.Name, aiRecoveryExcerpt(payload.Error))
	}
	if payload.ExitCode != nil && *payload.ExitCode != 0 {
		return fmt.Sprintf("%s exited %d: %s", call.Name, *payload.ExitCode, aiRecoveryExcerpt(payload.Output))
	}
	return ""
}

// aiToolRefused recognises the two refusals the broker emits verbatim; the frontend's
// classifyToolResult in frontend/src/lib/ai/chatState.ts mirrors the same pair, and a sentence
// added here needs adding there too or the panel colours a refusal as a failure.
func aiToolRefused(errText string) bool {
	return strings.Contains(errText, domain.ErrAIConfirmDenied.Error()) ||
		strings.Contains(errText, domain.ErrAIConfirmTimeout.Error())
}

// aiRecoveryNudge is the instruction a failing batch rides into the next request with. It is not
// saved to the transcript: the conversation the user can restore holds only what they, the model
// and the tools said, and this line is plumbing. Riding on the request the model was going to
// answer anyway is also why recovery costs no extra provider call.
func aiRecoveryNudge(failures []string) string {
	return "The previous tool calls failed:\n- " + strings.Join(failures, "\n- ") +
		"\nDo not end the task here. Read the outputs, work out what went wrong, and run a corrected command." +
		" If you are sure nothing further can be done, say exactly what failed and what you tried."
}

// aiRecoveryExcerptLimit bounds one failure's quote inside the nudge; the full result is already
// in the replayed tool message, the nudge only has to point at it.
const aiRecoveryExcerptLimit = 160

// aiRecoveryExcerpt flattens a command output to one line: the nudge lists failures as bullets,
// and a multi-line output embedded raw would tear the list apart.
func aiRecoveryExcerpt(text string) string {
	oneLine := strings.Join(strings.Fields(text), " ")
	runes := []rune(oneLine)
	if len(runes) <= aiRecoveryExcerptLimit {
		return oneLine
	}
	return string(runes[:aiRecoveryExcerptLimit]) + "…"
}
