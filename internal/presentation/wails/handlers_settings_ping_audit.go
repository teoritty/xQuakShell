package wails

import (
	"fmt"

	"xquakshell/internal/domain"
	"xquakshell/internal/usecase"
)

// --- Settings ---

// GetSettings returns the current application settings.
func (a *AppAPI) GetSettings() (AppSettingsDTO, error) {
	s, err := a.settingsSvc.GetSettings()
	if err != nil {
		return AppSettingsDTO{}, err
	}
	dto := AppSettingsToDTO(s)
	// The AI endpoint key is the one setting the dialog may learn about but never receive, so the
	// hint is computed here, from the vault, and the bytes stay inside this process. A vault this
	// call cannot read reports "no key", which is the safe direction: the field shows empty rather
	// than asserting a credential nobody has confirmed is there.
	if a.vaultRepo != nil && a.vaultRepo.IsUnlocked() {
		if data, err := a.vaultRepo.GetData(); err == nil {
			dto.AIKeySet, dto.AIKeyHint = AIKeyHint(data.AIKey)
		}
	}
	return dto, nil
}

// SaveSettings persists application settings to the vault and applies them.
// LocaleBroadcaster is the slice of the locale use case this layer needs: tell the plugins. Named
// here so a handler cannot reach the rest of it.
type LocaleBroadcaster interface {
	SetLocale(code string)
}

func (a *AppAPI) SaveSettings(dto AppSettingsDTO) error {
	settings := DTOToAppSettings(dto)
	if err := a.settingsSvc.SaveSettings(a.reqCtx(), settings); err != nil {
		return err
	}
	if a.auditSvc != nil {
		_ = a.auditSvc.EnforceRetention(a.reqCtx())
	}
	if a.pingMgr != nil {
		a.pingMgr.Stop()
		a.restartPing(settings.Ping)
	}
	if a.logLevel != nil {
		a.logLevel.SetLevel(settings.Debug.LogLevel)
	}
	a.SyncDebugLogWindow(settings.Debug.LogWindowEnabled)
	// Plugins that asked to know are told the language, after the save rather than before: the
	// stored setting is what a plugin restarting a moment later will be initialized with, and
	// announcing a language the vault does not yet hold would leave those two disagreeing.
	if a.localeBroadcast != nil {
		a.localeBroadcast.SetLocale(settings.Language)
	}
	return nil
}

// SetLocaleBroadcaster wires the plugin-facing half of the language setting. Passing nil leaves
// plugins uninformed, which is what a build with no plugin runtime wants.
func (a *AppAPI) SetLocaleBroadcaster(b LocaleBroadcaster) {
	if a == nil {
		return
	}
	a.localeBroadcast = b
}

// --- Ping ---

// GetPingResults returns the current ping results for all connections.
func (a *AppAPI) GetPingResults() []PingResultDTO {
	if a.pingMgr == nil {
		return nil
	}
	raw := a.pingMgr.GetResults()
	result := make([]PingResultDTO, 0, len(raw))
	for _, r := range raw {
		result = append(result, PingResultDTO{
			ConnectionID: r.ConnectionID,
			Reachable:    r.Reachable,
			LatencyMs:    r.LatencyMs,
		})
	}
	return result
}

// PingConnection pings a single connection immediately.
func (a *AppAPI) PingConnection(connID string) {
	if a.pingMgr != nil {
		a.pingMgr.PingByConnectionID(a.reqCtx(), connID)
	}
}

// RefreshPings starts an immediate full ping cycle for every connection. The
// results never travel through this call's return: they arrive as the usual
// PingUpdated events, so the handler only starts the cycle.
func (a *AppAPI) RefreshPings() {
	if a.pingMgr != nil {
		a.pingMgr.RefreshAll(a.reqCtx())
	}
}

// restartPing applies ping settings and starts the manager with the callback that publishes
// results to the frontend. Both the unlock path and a settings save need exactly this, and having
// it twice is what let the two drift apart in the first place.
func (a *AppAPI) restartPing(settings domain.PingSettings) {
	if a.pingMgr == nil {
		return
	}
	a.pingMgr.UpdateSettings(settings)
	a.pingMgr.Start(func(results []usecase.PingResult) {
		if a.ctx == nil {
			return
		}
		dtos := make([]PingResultDTO, 0, len(results))
		for _, r := range results {
			dtos = append(dtos, PingResultDTO{ConnectionID: r.ConnectionID, Reachable: r.Reachable, LatencyMs: r.LatencyMs})
		}
		a.emit(EventPingUpdated, dtos)
	}, func(running bool) {
		if a.ctx == nil {
			return
		}
		a.emit(EventPingCycleUpdated, PingCycleStateDTO{Running: running})
	})
}

// --- Audit Log ---

// SearchAuditLog performs full-text search on audit entries.
func (a *AppAPI) SearchAuditLog(query, sessionID, connectionID, category string, limit, offset int) ([]AuditEntryDTO, error) {
	if a.auditSvc == nil {
		return nil, fmt.Errorf("audit log not available")
	}
	filter := domain.AuditSearchFilter{
		Category:     category,
		SessionID:    sessionID,
		ConnectionID: connectionID,
		Limit:        limit,
		Offset:       offset,
	}
	entries, err := a.auditSvc.Search(a.reqCtx(), query, filter)
	if err != nil {
		return nil, err
	}
	return AuditEntriesToDTO(entries), nil
}

// DeleteAuditEntry removes a single audit log entry by ID.
func (a *AppAPI) DeleteAuditEntry(id int64) error {
	if a.auditSvc == nil {
		return fmt.Errorf("audit log not available")
	}
	return a.auditSvc.DeleteByID(a.reqCtx(), id)
}

// ClearAuditLog removes audit log entries of the given category. An empty
// category clears all entries.
func (a *AppAPI) ClearAuditLog(category string) error {
	if a.auditSvc == nil {
		return fmt.Errorf("audit log not available")
	}
	return a.auditSvc.ClearAll(a.reqCtx(), category)
}

// AuditSessionStateDTO exposes session-only audit options to the UI.
type AuditSessionStateDTO struct {
	LogSecretsEnabled bool `json:"logSecretsEnabled"`
}

// GetAuditSessionState returns live session audit flags (not persisted in vault).
func (a *AppAPI) GetAuditSessionState() AuditSessionStateDTO {
	if a.auditSvc == nil {
		return AuditSessionStateDTO{}
	}
	return AuditSessionStateDTO{LogSecretsEnabled: a.auditSvc.SessionLogSecretsEnabled()}
}

// EnableAuditSecretLogging enables plaintext secret logging for this session only.
func (a *AppAPI) EnableAuditSecretLogging(confirmed bool) error {
	if !confirmed {
		return fmt.Errorf("confirmation required")
	}
	if a.auditSvc == nil {
		return fmt.Errorf("audit log not available")
	}
	a.auditSvc.EnableSessionSecretLogging()
	return nil
}

// DisableAuditSecretLogging turns off session secret logging.
func (a *AppAPI) DisableAuditSecretLogging() {
	if a.auditSvc != nil {
		a.auditSvc.DisableSessionSecretLogging()
	}
}
