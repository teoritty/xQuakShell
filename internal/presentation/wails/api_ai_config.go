package wails

import (
	"log/slog"

	"xquakshell/internal/usecase"
)

// The seam the composition root uses to build the AI feature on top of the services this package
// already owns. The getters expose one collaborator each, mirroring Sessions and SettingsService,
// so the broker can be handed what it needs without being handed AppAPI itself - and the AI
// services arrive through SetAIServices rather than another parameter list on NewAppAPI, because
// they can only be assembled once that constructor has returned.

// Transfers exposes the transfer service for composition-root wiring. The AI file tools are wired
// through this same service rather than a second SFTP path so that the concurrency limits, the
// cancel registry and the progress events stay the ones the user can already see and stop.
func (a *AppAPI) Transfers() *usecase.TransferService {
	return a.transferSvc
}

// Vault exposes the saved-connection reads the AI broker needs to turn a connection id into the
// host it would dial. The port the broker declares is that one read, so the save, delete and
// reorder half of this service stays out of an agent's reach.
func (a *AppAPI) Vault() *usecase.VaultService {
	return a.vaultSvc
}

// Audit exposes the audit service for composition-root wiring, mirroring Sessions. The operations
// broker reaches it through its one-method port, never through the rest of this service.
func (a *AppAPI) Audit() *usecase.AuditService {
	return a.auditSvc
}

// SetAIServices wires the chat loop, the open confirmation prompts and the configuration audit
// writer. They arrive together because they are one object graph - the broker the chat loop calls
// is what raises the prompts these handlers answer - and wiring half of it would leave a handler
// delegating to a nil service.
func (a *AppAPI) SetAIServices(chat *usecase.AIChatService, confirm *usecase.AIConfirmPrompts, audit *usecase.AIAuditRecorder) {
	a.aiChat = chat
	a.aiConfirm = confirm
	a.aiAudit = audit
}

// SetAIBridge wires the local-harness pairing controller. It is a port rather than a concrete
// type because the implementation lives in the composition root: the listener is an infra
// socket and the endpoint file is the root's own disk promise, while this package only asks for
// the pairing view, the rotation and the start/stop following the saved settings.
func (a *AppAPI) SetAIBridge(bridge usecase.AIBridgeController) {
	a.aiBridge = bridge
}

// SyncAIBridge re-reads the AI section and starts or stops the harness listener to match. A
// failure is logged and not surfaced: the setting itself was saved successfully, and the
// settings dialog cannot do anything about a port that refused to bind.
func (a *AppAPI) SyncAIBridge() {
	if a.aiBridge == nil {
		return
	}
	if err := a.aiBridge.SyncFromSettings(); err != nil {
		slog.Warn("AI harness listener failed to follow the saved settings", "err", err)
	}
}
