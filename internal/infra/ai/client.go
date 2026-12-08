// Package ai speaks the wire dialects of the model providers behind the domain.AIClient port.
//
// Everything provider-specific stays here: which header carries the credential, where the system
// prompt goes, how a tool call is framed and reassembled. The agent loop above this package only
// ever sees domain.AITurnRequest and domain.AITurnResult, so adding a third provider is another
// adapter rather than a change in the layers that must stay provider-neutral.
//
// Two rules hold across every file here. The credential is write-only: it travels in a request
// header and appears in no error, log or returned value, because provider error bodies quote parts
// of the request on some gateways and this request is the one holding the key. And every read is
// bounded, so an endpoint that ignores its size makes the turn fail instead of exhausting the
// process.
package ai

import (
	"fmt"

	"xquakshell/internal/domain"
)

// New returns the adapter for one wire dialect. The dialect strings are the same ones the settings
// store carries, so an unset or garbled value is a caller bug rather than something to paper over
// here — but the error names both allowed values, because that is the message a user sees when a
// settings field ends up holding a provider nobody implemented.
func New(dialect string) (domain.AIClient, error) {
	switch dialect {
	case domain.AIDialectOpenAI:
		return newOpenAIChat(), nil
	case domain.AIDialectAnthropic:
		return newAnthropicClient(), nil
	default:
		return nil, fmt.Errorf("unknown AI dialect %q: want %q or %q",
			dialect, domain.AIDialectOpenAI, domain.AIDialectAnthropic)
	}
}
