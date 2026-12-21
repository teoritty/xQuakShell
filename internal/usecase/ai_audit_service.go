package usecase

import (
	"context"
	"log/slog"
	"strings"

	"xquakshell/internal/domain"
)

// The configuration changes the AI feature makes, named by the words the audit view filters on.
// They live in the package that owns the write rather than at the call site because a row whose
// name drifted from the action the user took is evidence that no longer describes the act it
// records.
const (
	AIEventSettingsSave  = "ai.settings.save"
	AIEventKeySet        = "ai.key.set"
	AIEventPairingRotate = "ai.pairing.rotate"
)

// AIAuditRecorder writes AI configuration changes into the log the human actions go to, so an
// investigation reads "the user allowed the agent to open new connections" next to what the
// agent then did with it.
//
// It records the policy that was chosen and the fact that an endpoint credential was replaced or
// removed - never the credential. The key is vault material, and whoever reads the log to find
// out when the policy changed has no use for it.
//
// These rows go in AuditCategorySystem rather than AuditCategoryAI: that category is documented
// as one decision of the operations broker, and filtering it has to keep returning broker
// verdicts, not the configuration changes that altered what the verdicts would be.
type AIAuditRecorder struct {
	repo domain.AuditLogRepository
}

// NewAIAuditRecorder returns a recorder writing to repo. A nil repo drops the rows, for the same
// reason as every other recorder here: a build whose audit database failed to open must still be
// able to change its own settings, and refusing the change would turn a degraded log into a
// feature that stopped working.
func NewAIAuditRecorder(repo domain.AuditLogRepository) *AIAuditRecorder {
	return &AIAuditRecorder{repo: repo}
}

// RecordSettingsSave appends one row about an AI policy write. A refused attempt is recorded too:
// the write that asked for re-authentication and did not get it is the row an incident review
// wants, and a log that only holds successes cannot show that the guard fired.
func (r *AIAuditRecorder) RecordSettingsSave(ctx context.Context, ai domain.AISettings, refused bool) {
	if r == nil || r.repo == nil {
		return
	}
	if err := r.repo.Append(ctx, domain.AuditEntry{
		Category: domain.AuditCategorySystem,
		Input:    aiSettingsAuditLine(ai, refused),
	}); err != nil {
		slog.Warn("AI settings audit write failed", "err", err)
	}
}

// RecordKeySet appends one row about the endpoint credential changing. What is written is that it
// changed and in which direction; the bytes themselves never reach this call's output.
func (r *AIAuditRecorder) RecordKeySet(ctx context.Context, cleared bool) {
	if r == nil || r.repo == nil {
		return
	}
	action := "replaced"
	if cleared {
		action = "cleared"
	}
	if err := r.repo.Append(ctx, domain.AuditEntry{
		Category: domain.AuditCategorySystem,
		Input:    AIEventKeySet + " action=" + action,
	}); err != nil {
		slog.Warn("AI key audit write failed", "err", err)
	}
}

// RecordPairingRotate appends one row about the local-harness pairing secret changing. Like the
// endpoint key row it records the event and never the bytes: the audit view is exactly the place
// from which a viewer could copy back the value that was just invalidated, and a rotation log row
// that carries the old token would undo the rotation it reports.
func (r *AIAuditRecorder) RecordPairingRotate(ctx context.Context) {
	if r == nil || r.repo == nil {
		return
	}
	if err := r.repo.Append(ctx, domain.AuditEntry{
		Category: domain.AuditCategorySystem,
		Input:    AIEventPairingRotate + " action=rotated",
	}); err != nil {
		slog.Warn("AI pairing audit write failed", "err", err)
	}
}

// aiSettingsAuditLine names the knobs that decide what an agent may do without being asked.
//
// The endpoint URL is deliberately absent: a URL is allowed to carry credentials in its userinfo
// part, and no question about a policy change is answered by the host an endpoint lives on when
// the dialect and model already identify the configuration. The enum values arrive from the
// bridge, so they go through the same sanitizer every externally-authored audit value does.
func aiSettingsAuditLine(ai domain.AISettings, refused bool) string {
	result := "applied"
	if refused {
		result = "refused"
	}
	parts := []string{AIEventSettingsSave,
		" enabled=" + aiBool(ai.Enabled),
		" dialect=" + safeAuditValue(ai.Dialect),
		" mode=" + safeAuditValue(ai.ConfirmationMode),
		" scope=" + safeAuditValue(ai.ChatScope),
		" new-connections=" + aiBool(ai.AllowNewConnections),
		" mcp-root=" + aiBool(ai.MCPRootEnabled),
		" model=" + safeAuditValue(ai.Model),
		" result=" + result,
	}
	return strings.Join(parts, "")
}

func aiBool(v bool) string {
	if v {
		return "true"
	}
	return "false"
}
